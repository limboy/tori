import Foundation
import ToriCloud

public struct CloudPage: Sendable {
    public var records: [CloudRecord]
    public var token: Data
    public var more: Bool
    /// The change token expired: start again from the beginning.
    public var expired: Bool

    public init(records: [CloudRecord] = [], token: Data = Data(), more: Bool = false, expired: Bool = false) {
        self.records = records
        self.token = token
        self.more = more
        self.expired = expired
    }
}

/// The private CloudKit zone, or a stand-in for tests.
public protocol CloudTransport: AnyObject {
    func account() async throws -> String
    func fetch(account: String, token: Data, directory: URL) async throws -> CloudPage
    func save(account: String, record: CloudRecord) async throws -> Data
    /// The Mac's profile record, when it changed since `token`.
    func fetchProfile(account: String, token: Data, directory: URL) async throws -> CloudPage
}

extension CloudTransport {
    public func fetchProfile(account: String, token: Data, directory: URL) async throws -> CloudPage {
        CloudPage(token: token)
    }
}

/// The Tori zone in the user's private iCloud database, through the same
/// transport the Mac app's native bridge uses.
public final class ICloudTransport: CloudTransport {
    private let client: ToriCloud

    public init(container: String, environment: String) {
        client = ToriCloud(identifier: container, environment: environment)
    }

    public func account() async throws -> String { try await client.account() }

    public func fetch(account: String, token: Data, directory: URL) async throws -> CloudPage {
        guard let page = try await client.fetch(account: account, token: token, directory: directory) else {
            return CloudPage(expired: true)
        }
        return CloudPage(records: page.entries.map { CloudRecord(name: $0.name, payload: $0.payload, assets: $0.assets, system: $0.system) },
                         token: page.token, more: page.more)
    }

    public func save(account: String, record: CloudRecord) async throws -> Data {
        try await client.save(account: account, name: record.name, payload: record.payload, assets: record.assets, system: record.system)
    }

    public func fetchProfile(account: String, token: Data, directory: URL) async throws -> CloudPage {
        guard let page = try await client.fetchProfile(account: account, token: token, directory: directory) else {
            return CloudPage(expired: true)
        }
        return CloudPage(records: page.entries.map { CloudRecord(name: $0.name, payload: $0.payload, assets: $0.assets, system: $0.system) },
                         token: page.token, more: page.more)
    }
}

/// One sync pass: pull every change, then push every local one. A port of
/// the Mac app's cloud_engine.go, so both resolve conflicts the same way.
public final class SyncRun {
    let store: Store
    let cloud: CloudTransport
    var account = ""
    /// Whether any remote change was applied.
    public private(set) var changed = false

    public init(store: Store, cloud: CloudTransport) {
        self.store = store
        self.cloud = cloud
    }

    /// Syncs the library. `enable` links a library that was never linked,
    /// and runs once the account is known to be the right one.
    public func sync(enable: (() throws -> Void)? = nil) async throws {
        let account = try await cloud.account()
        if account.isEmpty { throw ToriError("Sign in to iCloud to sync.") }
        self.account = account
        var token: Data = try store.write {
            let previous = try store.readMeta("account", as: String.self) ?? ""
            if previous.isEmpty {
                guard enable != nil else { throw ToriError("Turn on sync again to link this library.") }
                try store.writeMeta("account", account)
                // Rows from before sync tracking upload too.
                try store.db.run("UPDATE posts SET sync_state=1")
            } else if previous != account {
                throw ToriError("This library is linked to a different iCloud account. Switch back to resume sync.")
            }
            return try store.readMeta("token", as: Data.self) ?? Data()
        }
        try enable?()
        while true {
            let (next, more) = try await pull(token)
            if !more { break }
            token = next
        }
        // Walk the dirty posts once, so continuous edits can't keep a run alive.
        var after = ""
        while let id = try await push(after: after) { after = id }
        // The profile only decorates posts: a failure waits for the next run.
        try? await pullProfile()
    }

    /// Keeps the Mac's profile when it changed since the last fetch.
    func pullProfile() async throws {
        var token = try store.locked { try store.readMeta("profileToken", as: Data.self) } ?? Data()
        while true {
            let dir = try temporaryDirectory("tori-profile")
            defer { try? FileManager.default.removeItem(at: dir) }
            let page = try await cloud.fetchProfile(account: account, token: token, directory: dir)
            if page.expired {
                if token.isEmpty { return }
                token = Data()
                continue
            }
            var profile: Profile?
            for record in page.records where record.name == "profile" {
                profile = try JSONDecoder().decode(CloudProfile.self, from: record.payload).profile(images: record.assets)
            }
            try store.write {
                if let profile { try store.writeMeta("profile", profile) }
                try store.writeMeta("profileToken", page.token)
            }
            if profile != nil { changed = true }
            token = page.token
            if !page.more { return }
        }
    }

    private func temporaryDirectory(_ name: String) throws -> URL {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent(name + "-" + UUID().uuidString, isDirectory: true)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        return dir
    }

    func pull(_ token: Data) async throws -> (Data, Bool) {
        let dir = try temporaryDirectory("tori-fetch")
        defer { try? FileManager.default.removeItem(at: dir) }
        let page = try await cloud.fetch(account: account, token: token, directory: dir)
        if page.expired && !token.isEmpty { return (Data(), true) }
        guard !page.token.isEmpty else { throw ToriError("Missing CloudKit change token.") }
        for record in page.records {
            try apply(try CloudPost.decode(record), system: record.system)
        }
        if !page.more && token == page.token { return (page.token, false) }
        // A crash before this replays the page; each record's revision was
        // committed with its contents.
        try store.write { try store.writeMeta("token", page.token) }
        return (page.token, page.more)
    }

    func apply(_ incomingPost: CloudPost, system: Data) throws {
        var remote = incomingPost
        var created: [String] = []
        var obsolete: [String] = []
        let s = store
        do {
            let applied: Bool = try s.write {
                let base = try s.readMeta(remote.id, as: CloudBase.self) ?? CloudBase()
                if base.HLC == remote.hlc { return false }
                let local = try s.readCloudPost(remote.id) ?? CloudPost(id: remote.id)
                _ = try ToriClock.observe(s.db, device: s.deviceID, remote: remote.hlc)
                let incoming = remote.base(system)
                try s.writeMeta(remote.id, incoming)
                if local.hlc == remote.hlc {
                    try markUploaded(local)
                    return false
                }
                // Purges are terminal. Otherwise merge favorite, pinned and
                // trash apart from content, against the last acknowledged snapshot.
                var keepLocal = local.purgedAt != nil
                if local.dirty && local.purgedAt == nil {
                    let content = local.base(Data()).Content
                    if content != base.Content && content != incoming.Content {
                        if incoming.Content == base.Content && remote.purgedAt == nil {
                            keepLocal = true
                        } else {
                            try s.copyConflict(local, created: &created)
                        }
                    }
                    if remote.purgedAt == nil {
                        if local.favorite != base.Favorite { remote.favorite = local.favorite }
                        if local.pinned != base.Pinned { remote.pinned = local.pinned }
                        if (local.deletedAt != nil) != base.Trashed { remote.deletedAt = local.deletedAt }
                    }
                }
                if keepLocal || remote.favorite != incoming.Favorite || remote.pinned != incoming.Pinned || (remote.deletedAt != nil) != incoming.Trashed {
                    remote.hlc = try ToriClock.next(s.db, device: s.deviceID)
                    remote.dirty = true
                }
                if keepLocal {
                    if local.purgedAt != nil {
                        remote.favorite = false
                        remote.pinned = false
                        remote.deletedAt = local.deletedAt
                    }
                    try s.db.run("UPDATE posts SET hlc=?,favorite=?,pinned=?,deleted_at=?,sync_state=1 WHERE id=?", remote.hlc, remote.favorite, remote.pinned, remote.deletedAt, local.id)
                } else {
                    obsolete += local.attachments.map(\.file).filter { !$0.isEmpty }
                    // An edit can detach an attachment a concurrent version still
                    // uses. Retire only previously published orphans.
                    for a in remote.attachments {
                        let files = try s.db.query("DELETE FROM attachments WHERE id=? AND post_id IS NULL AND hlc!='' RETURNING file", a.id) { $0.string(0) }
                        obsolete += files.filter { !$0.isEmpty }
                    }
                    try s.putCloudPost(remote, created: &created)
                }
                return true
            }
            if applied {
                s.removeFiles(obsolete)
                changed = true
            }
        } catch {
            s.removeFiles(created)
            throw error
        }
    }

    func markUploaded(_ p: CloudPost) throws {
        if try store.db.run("UPDATE posts SET sync_state=0 WHERE id=? AND hlc=?", p.id, p.hlc) != 0 {
            try store.db.run("UPDATE attachments SET sync_state=0,blob_state='' WHERE post_id=?", p.id)
        }
    }

    func push(after: String) async throws -> String? {
        let s = store
        let found: (CloudPost, CloudBase)? = try s.write {
            guard let id = try s.db.one("SELECT id FROM posts WHERE sync_state!=0 AND id>? ORDER BY id LIMIT 1", after, map: { $0.string(0) }),
                  var p = try s.readCloudPost(id) else { return nil }
            if p.hlc.isEmpty {
                p.hlc = try ToriClock.next(s.db, device: s.deviceID)
                try s.db.run("UPDATE posts SET hlc=? WHERE id=?", p.hlc, id)
            }
            return (p, try s.readMeta(id, as: CloudBase.self) ?? CloudBase())
        }
        guard let (p, base) = found else { return nil }
        let dir = try temporaryDirectory("tori-save")
        defer { try? FileManager.default.removeItem(at: dir) }
        let record = try s.locked { try p.record(files: s.files, directory: dir, base: base) }
        try Task.checkCancellation()
        let system = try await cloud.save(account: account, record: record)
        guard !system.isEmpty else { throw ToriError("Missing CloudKit save metadata.") }
        try s.write {
            try s.writeMeta(p.id, p.base(system))
            try markUploaded(p)
        }
        return p.id
    }
}
