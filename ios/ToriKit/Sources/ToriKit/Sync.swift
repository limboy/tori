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
    func fetchTags(account: String, token: Data) async throws -> CloudPage
    func saveTag(account: String, record: CloudRecord) async throws -> Data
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

    public func fetchTags(account: String, token: Data) async throws -> CloudPage {
        guard let page = try await client.fetchTags(account: account, token: token) else {
            return CloudPage(expired: true)
        }
        return CloudPage(records: page.entries.map { CloudRecord(name: $0.name, payload: $0.payload, assets: [], system: $0.system) },
                         token: page.token, more: page.more)
    }

    public func saveTag(account: String, record: CloudRecord) async throws -> Data {
        try await client.saveTag(account: account, name: record.name, payload: record.payload, system: record.system)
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
                try store.db.run("UPDATE tags SET sync_state=1")
                try store.writeMeta("tagsMigrated", true)
            } else if previous != account {
                throw ToriError("This library is linked to a different iCloud account. Switch back to resume sync.")
            } else {
                let migrated = try store.readMeta("tagsMigrated", as: Bool.self) ?? false
                if !migrated {
                    try store.db.run("UPDATE tags SET sync_state=1")
                    let ids = try store.db.query("""
                    SELECT DISTINCT pt.post_id FROM post_tags pt JOIN posts p ON p.id = pt.post_id
                    WHERE pt.deleted_at IS NULL AND p.purged_at IS NULL
                    """) { $0.string(0) }
                    let now = ToriClock.nowMs()
                    for id in ids {
                        let hlc = try ToriClock.next(store.db, device: store.deviceID, now: now)
                        try store.db.run("UPDATE posts SET hlc=?, sync_state=1 WHERE id=?", hlc, id)
                    }
                    try store.writeMeta("tagsMigrated", true)
                }
            }
            return try store.readMeta("token", as: Data.self) ?? Data()
        }
        try enable?()
        try await pullTags()
        var afterTag = ""
        while let id = try await pushTag(after: afterTag) { afterTag = id }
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

    static func tagWins(_ aID: String, over bID: String) -> Bool {
        let aStarter = aID.hasPrefix("t_starter_")
        let bStarter = bID.hasPrefix("t_starter_")
        if aStarter != bStarter { return aStarter }
        return aID < bID
    }

    func pullTags() async throws {
        let initialToken = try store.locked { try store.readMeta("tagsToken", as: Data.self) } ?? Data()
        var token = initialToken
        var restarted = false
        var collected: [CloudRecord] = []
        var indexByName: [String: Int] = [:]
        while true {
            let page = try await cloud.fetchTags(account: account, token: token)
            if page.expired && !token.isEmpty && !restarted {
                restarted = true
                token = Data()
                collected = []
                indexByName.removeAll()
                continue
            }
            guard !page.token.isEmpty else { throw ToriError("Missing CloudKit change token.") }
            for rec in page.records {
                if let idx = indexByName[rec.name] {
                    collected[idx] = rec
                } else {
                    indexByName[rec.name] = collected.count
                    collected.append(rec)
                }
            }
            token = page.token
            if !page.more { break }
        }
        if collected.isEmpty && token == initialToken { return }
        try applyTags(collected, token: token)
    }

    private func remapTagPosts(from fromID: String, to toID: String, now: Int64) throws {
        let postIDs = try store.db.query("SELECT post_id FROM post_tags WHERE tag_id=? AND deleted_at IS NULL", fromID) { $0.string(0) }
        for postID in postIDs {
            let postHLC = try ToriClock.next(store.db, device: store.deviceID, now: now)
            try store.db.run("""
            INSERT INTO post_tags(post_id,tag_id,updated_at,hlc,sync_state) VALUES(?,?,?,?,1)
            ON CONFLICT(post_id,tag_id) DO UPDATE SET deleted_at=NULL,updated_at=excluded.updated_at,hlc=excluded.hlc,sync_state=1
            """, postID, toID, now, postHLC)
            try store.db.run("UPDATE post_tags SET deleted_at=?,updated_at=?,hlc=?,sync_state=1 WHERE post_id=? AND tag_id=? AND deleted_at IS NULL",
                             now, now, postHLC, postID, fromID)
            try store.db.run("UPDATE posts SET hlc=?,sync_state=1 WHERE id=?", postHLC, postID)
        }
    }

    func applyTags(_ records: [CloudRecord], token: Data) throws {
        var didChange = false
        let s = store
        try s.write {
            var tombstones: [CloudTag] = []
            var alives: [CloudTag] = []
            for rec in records {
                let remote = try CloudTag.decode(rec)
                let base = try s.readMeta("tag." + remote.id, as: CloudTagBase.self) ?? CloudTagBase()
                if base.HLC == remote.hlc { continue }
                _ = try ToriClock.observe(s.db, device: s.deviceID, remote: remote.hlc)
                try s.writeMeta("tag." + remote.id, CloudTagBase(System: rec.system, HLC: remote.hlc))
                let local = try s.readCloudTag(remote.id)
                if let local, local.hlc == remote.hlc {
                    try s.db.run("UPDATE tags SET sync_state=0 WHERE id=? AND hlc=?", local.id, local.hlc)
                    continue
                }
                // Delete is terminal for a tag ID.
                if let local, local.deletedAt != nil && remote.deletedAt == nil {
                    let hlc = try ToriClock.next(s.db, device: s.deviceID)
                    try s.db.run("UPDATE tags SET hlc=?,sync_state=1 WHERE id=?", hlc, local.id)
                    didChange = true
                    continue
                }
                if remote.deletedAt != nil {
                    tombstones.append(remote)
                } else if let local, local.dirty && local.hlc > remote.hlc {
                    let hlc = try ToriClock.next(s.db, device: s.deviceID)
                    try s.db.run("UPDATE tags SET hlc=?,sync_state=1 WHERE id=?", hlc, local.id)
                    didChange = true
                } else {
                    alives.append(remote)
                }
            }
            for var t in tombstones {
                t.dirty = false
                try s.putCloudTag(t)
                didChange = true
            }
            // Park changing active names temporarily so rename chains and swaps never hit UNIQUE errors.
            for t in alives {
                if let cur = try s.db.one("SELECT name FROM tags WHERE id=? AND deleted_at IS NULL", t.id, map: { $0.string(0) }),
                   cur != t.name {
                    try s.db.run("UPDATE tags SET name=? WHERE id=?", "/\u{01}" + t.id, t.id)
                }
            }
            for var remote in alives {
                if let otherID = try s.db.one("SELECT id FROM tags WHERE id!=? AND deleted_at IS NULL AND name=? COLLATE NOCASE", remote.id, remote.name, map: { $0.string(0) }) {
                    let now = ToriClock.nowMs()
                    let hlc = try ToriClock.next(s.db, device: s.deviceID, now: now)
                    if SyncRun.tagWins(remote.id, over: otherID) {
                        try s.db.run("UPDATE tags SET deleted_at=?,updated_at=?,hlc=?,sync_state=1 WHERE id=?", now, now, hlc, otherID)
                        remote.dirty = false
                        try s.putCloudTag(remote)
                        try remapTagPosts(from: otherID, to: remote.id, now: now)
                    } else {
                        try remapTagPosts(from: remote.id, to: otherID, now: now)
                        remote.deletedAt = now
                        remote.updatedAt = now
                        remote.hlc = hlc
                        remote.dirty = true
                        try s.putCloudTag(remote)
                    }
                } else {
                    remote.dirty = false
                    try s.putCloudTag(remote)
                }
                didChange = true
            }
            try s.writeMeta("tagsToken", token)
        }
        if didChange { changed = true }
    }

    func pushTag(after: String) async throws -> String? {
        let s = store
        let found: (CloudTag, CloudTagBase)? = try s.write {
            guard let id = try s.db.one("SELECT id FROM tags WHERE sync_state!=0 AND id>? ORDER BY id LIMIT 1", after, map: { $0.string(0) }),
                  var t = try s.readCloudTag(id) else { return nil }
            if t.hlc.isEmpty {
                t.hlc = try ToriClock.next(s.db, device: s.deviceID)
                try s.db.run("UPDATE tags SET hlc=? WHERE id=?", t.hlc, id)
            }
            return (t, try s.readMeta("tag." + id, as: CloudTagBase.self) ?? CloudTagBase())
        }
        guard let (t, base) = found else { return nil }
        let record = try t.record(base: base)
        try Task.checkCancellation()
        let system = try await cloud.saveTag(account: account, record: record)
        guard !system.isEmpty else { throw ToriError("Missing CloudKit save metadata.") }
        try s.write {
            try s.writeMeta("tag." + t.id, CloudTagBase(System: system, HLC: t.hlc))
            try s.db.run("UPDATE tags SET sync_state=0 WHERE id=? AND hlc=?", t.id, t.hlc)
        }
        return t.id
    }

    private func hasMissingTags(in posts: [CloudPost]) throws -> Bool {
        try store.locked {
            var seen: Set<String> = []
            for p in posts where p.purgedAt == nil {
                guard let tags = p.tags else { continue }
                for tid in tags where seen.insert(tid).inserted {
                    if try store.db.one("SELECT 1 FROM tags WHERE id=?", tid, map: { _ in 1 }) == nil {
                        return true
                    }
                }
            }
            return false
        }
    }

    static func mergeTags3Way(base: [String], local: [String], incoming: [String], baseSynced: Bool, localDirty: Bool) -> [String] {
        if !baseSynced { return sortedUniqueStrings(local + incoming) }
        if !localDirty { return sortedUniqueStrings(incoming) }
        let baseSet = Set(base)
        let localSet = Set(local)
        var out = Set(incoming)
        for id in local where !baseSet.contains(id) { out.insert(id) }
        for id in base where !localSet.contains(id) { out.remove(id) }
        return out.sorted()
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
        let decoded = try page.records.map { try CloudPost.decode($0) }
        if try hasMissingTags(in: decoded) {
            try await pullTags()
        }
        for (i, post) in decoded.enumerated() {
            try apply(post, system: page.records[i].system)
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
                var incoming = remote.base(system)
                if remote.purgedAt == nil && remote.tags == nil {
                    incoming.TagsSynced = base.TagsSynced
                    incoming.Tags = base.Tags
                }
                try s.writeMeta(remote.id, incoming)
                if local.hlc == remote.hlc {
                    try markUploaded(local)
                    return false
                }
                // Purges are terminal. Otherwise merge favorite, pinned, trash and tags
                // apart from content, against the last acknowledged snapshot.
                var keepLocal = local.purgedAt != nil
                var tagsDiffer = false
                var mergedTags: [String] = []
                if remote.purgedAt == nil && remote.tags != nil {
                    mergedTags = SyncRun.mergeTags3Way(base: base.Tags, local: local.tags ?? [], incoming: incoming.Tags,
                                                       baseSynced: base.TagsSynced, localDirty: local.dirty && local.purgedAt == nil)
                    tagsDiffer = mergedTags != incoming.Tags
                }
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
                if keepLocal || remote.favorite != incoming.Favorite || remote.pinned != incoming.Pinned || (remote.deletedAt != nil) != incoming.Trashed || tagsDiffer {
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
                    if local.purgedAt == nil && remote.purgedAt == nil && remote.tags != nil {
                        try s.setTags(postID: local.id, tags: mergedTags, now: ToriClock.nowMs(), hlc: remote.hlc)
                    }
                } else {
                    if remote.purgedAt == nil && remote.tags != nil {
                        remote.tags = mergedTags
                    }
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
            try store.db.run("UPDATE post_tags SET sync_state=0 WHERE post_id=?", p.id)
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
