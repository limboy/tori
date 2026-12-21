import XCTest
@testable import ToriKit

/// An in-memory private zone with CloudKit's conditional writes: a save must
/// name the current revision, and fetches return changes since a token.
final class FakeCloud: CloudTransport {
    struct Stored { var payload: Data; var assets: [Data]; var revision: Int }
    var records: [String: Stored] = [:]
    var log: [String] = []
    var tagRecords: [String: Stored] = [:]
    var tagLog: [String] = []
    var accountName = "user-1"
    var pageSize = 2
    var saves = 0
    var tagSaves = 0
    /// The Mac's profile record and how many times it was saved.
    var profile: (payload: Data, assets: [Data])?
    var profileRevision = 0

    func account() async throws -> String { accountName }

    func fetchProfile(account: String, token: Data, directory: URL) async throws -> CloudPage {
        let seen = token.isEmpty ? 0 : Int(String(decoding: token, as: UTF8.self))!
        let next = Data(String(profileRevision).utf8)
        guard let profile, seen < profileRevision else { return CloudPage(token: next) }
        let urls = try profile.assets.map { data -> URL in
            let url = directory.appendingPathComponent(UUID().uuidString)
            try data.write(to: url)
            return url
        }
        return CloudPage(records: [CloudRecord(name: "profile", payload: profile.payload, assets: urls, system: Data())], token: next)
    }

    func fetch(account: String, token: Data, directory: URL) async throws -> CloudPage {
        let start = token.isEmpty ? 0 : Int(String(decoding: token, as: UTF8.self))!
        var end = start
        var names: [String] = []
        while end < log.count && names.count < pageSize {
            if !names.contains(log[end]) { names.append(log[end]) }
            end += 1
        }
        let out = try names.map { name -> CloudRecord in
            let r = records[name]!
            let urls = try r.assets.map { data -> URL in
                let url = directory.appendingPathComponent(UUID().uuidString)
                try data.write(to: url)
                return url
            }
            return CloudRecord(name: name, payload: r.payload, assets: urls, system: Data(String(r.revision).utf8))
        }
        return CloudPage(records: out, token: Data(String(end).utf8), more: end < log.count)
    }

    func save(account: String, record: CloudRecord) async throws -> Data {
        let revision = record.system.isEmpty ? 0 : Int(String(decoding: record.system, as: UTF8.self))!
        if (records[record.name]?.revision ?? 0) != revision {
            throw ToriError("server record changed")
        }
        saves += 1
        let next = revision + 1
        records[record.name] = Stored(payload: record.payload, assets: try record.assets.map { try Data(contentsOf: $0) }, revision: next)
        log.append(record.name)
        return Data(String(next).utf8)
    }

    func fetchTags(account: String, token: Data) async throws -> CloudPage {
        let start = token.isEmpty ? 0 : Int(String(decoding: token, as: UTF8.self))!
        var end = start
        var names: [String] = []
        while end < tagLog.count && names.count < pageSize {
            if !names.contains(tagLog[end]) { names.append(tagLog[end]) }
            end += 1
        }
        let out = names.map { name -> CloudRecord in
            let r = tagRecords[name]!
            return CloudRecord(name: name, payload: r.payload, assets: [], system: Data(String(r.revision).utf8))
        }
        return CloudPage(records: out, token: Data(String(end).utf8), more: end < tagLog.count)
    }

    func saveTag(account: String, record: CloudRecord) async throws -> Data {
        let revision = record.system.isEmpty ? 0 : Int(String(decoding: record.system, as: UTF8.self))!
        if (tagRecords[record.name]?.revision ?? 0) != revision {
            throw ToriError("server tag changed")
        }
        tagSaves += 1
        let next = revision + 1
        tagRecords[record.name] = Stored(payload: record.payload, assets: [], revision: next)
        tagLog.append(record.name)
        return Data(String(next).utf8)
    }
}

final class SyncTests: XCTestCase {
    func sync(_ store: Store, _ cloud: FakeCloud, enable: Bool = false) async throws {
        try await SyncRun(store: store, cloud: cloud).sync(enable: enable ? {} : nil)
    }

    func testTwoDevices() async throws {
        let cloud = FakeCloud()
        let phone = try temporaryStore()
        let mac = try temporaryStore()
        let photo = NewAttachment(name: "a.png", mime: "image/png", data: Data(repeating: 7, count: 2048))
        let first = try phone.create(body: "from the phone", attachments: [photo, .text("notes")])
        for i in 0..<3 { try phone.create(body: "post \(i)") }
        try await sync(phone, cloud, enable: true)
        try await sync(mac, cloud, enable: true)

        XCTAssertEqual(try mac.counts().activities, 4)
        let copy = try XCTUnwrap(try mac.post(first))
        XCTAssertEqual(copy.body, "from the phone")
        XCTAssertEqual(copy.attachments.map(\.kind), [.image, .text])
        XCTAssertEqual(try Data(contentsOf: XCTUnwrap(copy.attachments[0].url)), photo.data)
        XCTAssertEqual(copy.attachments[1].text, "notes")

        // Nothing is left to upload, and a second pass sends nothing.
        let saves = cloud.saves
        try await sync(mac, cloud)
        try await sync(phone, cloud)
        XCTAssertEqual(cloud.saves, saves)

        // Favorite, pin and trash changes from either device all apply.
        try mac.setFavorite(first, true)
        try phone.setPinned(first, true)
        try await sync(mac, cloud)
        try phone.delete(first)
        try await sync(phone, cloud)
        try await sync(mac, cloud)
        for store in [phone, mac] {
            let post = try XCTUnwrap(try store.post(first))
            XCTAssertTrue(post.favorite)
            XCTAssertTrue(post.pinned)
            XCTAssertTrue(post.deleted)
        }
    }

    func testConflictingEditsKeepBoth() async throws {
        let cloud = FakeCloud()
        let phone = try temporaryStore()
        let mac = try temporaryStore()
        let id = try phone.create(body: "original")
        try await sync(phone, cloud, enable: true)
        try await sync(mac, cloud, enable: true)

        try phone.update(id, title: "", body: "phone edit", keep: [])
        try mac.update(id, title: "", body: "mac edit", keep: [])
        try await sync(mac, cloud)
        try await sync(phone, cloud)
        try await sync(mac, cloud)

        for store in [phone, mac] {
            let bodies = try store.list(.activities).posts.map(\.body).sorted()
            XCTAssertEqual(bodies, ["mac edit", "phone edit"])
            XCTAssertEqual(try store.post(id)?.body, "mac edit")
        }
    }

    func testPurgeWins() async throws {
        let cloud = FakeCloud()
        let phone = try temporaryStore()
        let mac = try temporaryStore()
        let id = try phone.create(body: "short lived")
        try await sync(phone, cloud, enable: true)
        try await sync(mac, cloud, enable: true)
        try mac.delete(id)
        try mac.deleteForever(id)
        try phone.setFavorite(id, true)
        try await sync(mac, cloud)
        try await sync(phone, cloud)
        try await sync(mac, cloud)
        XCTAssertNil(try phone.post(id))
        XCTAssertNil(try mac.post(id))
    }

    func testAccountChecks() async throws {
        let cloud = FakeCloud()
        let store = try temporaryStore()
        do {
            try await sync(store, cloud)
            XCTFail("an unlinked library synced")
        } catch {}
        try await sync(store, cloud, enable: true)
        cloud.accountName = "someone-else"
        do {
            try await sync(store, cloud)
            XCTFail("synced with another account")
        } catch {
            XCTAssertTrue(error.localizedDescription.contains("different iCloud account"))
        }
    }

    /// A payload as the Mac's json.Marshal writes it.
    func testDecodesMacPayload() throws {
        let json = #"{"version":1,"id":"p_01jabcdefghjkmnpqrstvwxyz0","hlc":"001700000000000-0003-0011223344556677","createdAt":1700000000000,"updatedAt":1700000000001,"favorite":true,"pinned":true,"replyTo":"deleted","author":"pi","body":"<b> hi","attachments":[{"id":"a_01jabcdefghjkmnpqrstvwxyz0","kind":"text","name":"Pasted text","mime":"text/plain","size":2,"sha256":"8f434346648f6b96df89dda901c5176b10a6d83961dd3c1ac88b59b2dc327aa4","createdAt":1700000000000}]}"#
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let asset = dir.appendingPathComponent("asset")
        try Data("hi".utf8).write(to: asset)
        let post = try CloudPost.decode(CloudRecord(name: "p_01jabcdefghjkmnpqrstvwxyz0", payload: Data(json.utf8), assets: [asset], system: Data([1])))
        XCTAssertEqual(post.body, "<b> hi")
        XCTAssertTrue(post.pinned)
        XCTAssertEqual(post.author, "pi")
        XCTAssertEqual(post.replyTo, "deleted")
        XCTAssertNil(post.tags)
        XCTAssertEqual(post.attachments.first?.text, "hi")

        // Tagged Mac payload with explicit empty array and non-empty array.
        let emptyTagsJSON = #"{"version":1,"id":"p_01jabcdefghjkmnpqrstvwxyz0","hlc":"001700000000000-0003-0011223344556677","createdAt":1700000000000,"updatedAt":1700000000001,"favorite":false,"body":"untagged","tags":[]}"#
        let untagged = try CloudPost.decode(CloudRecord(name: "p_01jabcdefghjkmnpqrstvwxyz0", payload: Data(emptyTagsJSON.utf8), assets: [], system: Data([1])))
        XCTAssertEqual(untagged.tags, [])
        let taggedJSON = #"{"version":1,"id":"p_01jabcdefghjkmnpqrstvwxyz0","hlc":"001700000000000-0003-0011223344556677","createdAt":1700000000000,"updatedAt":1700000000001,"favorite":false,"body":"tagged","tags":["t_starter_ideas"]}"#
        let tagged = try CloudPost.decode(CloudRecord(name: "p_01jabcdefghjkmnpqrstvwxyz0", payload: Data(taggedJSON.utf8), assets: [], system: Data([1])))
        XCTAssertEqual(tagged.tags, ["t_starter_ideas"])
    }

    func testTagSyncLifecycleCollisionChainAndMerge() async throws {
        let cloud = FakeCloud()
        let phone = try temporaryStore()
        let mac = try temporaryStore()

        // Nested create + tag assignment + cascading rename + reorder + delete wins.
        let novels = try phone.createTag(TagInput(name: "Reading/Books/Novels", icon: "📚", color: "#3f9b5c"))
        let p = try phone.create(body: "dune", tags: [novels.id])
        try await sync(phone, cloud, enable: true)
        try await sync(mac, cloud, enable: true)
        var macByName = Dictionary(try mac.tags().map { ($0.name, $0) }, uniquingKeysWith: { a, _ in a })
        XCTAssertEqual(macByName["Reading/Books"]?.count, 1)
        XCTAssertEqual(try mac.post(p)?.tags, [novels.id])

        // Concurrent duplicate-name creation merges deterministically.
        let wp = try phone.createTag(TagInput(name: "Work", icon: "💻", color: "#5f7fa8"))
        let wm = try mac.createTag(TagInput(name: "work", icon: "💼", color: "#3f9b5c"))
        _ = try phone.create(body: "p work", tags: [wp.id])
        _ = try mac.create(body: "m work", tags: [wm.id])
        try await sync(phone, cloud)
        try await sync(mac, cloud)
        try await sync(phone, cloud)
        try await sync(mac, cloud)
        let winner = min(wp.id, wm.id)
        for store in [phone, mac] {
            let matches = try store.tags().filter { Tags.equalName($0.name, "work") }
            XCTAssertEqual(matches.count, 1)
            XCTAssertEqual(matches.first?.id, winner)
            XCTAssertEqual(matches.first?.count, 2)
        }

        // Delete is terminal over concurrent edit.
        try phone.deleteTag(novels.id)
        try mac.updateTag(novels.id, TagInput(name: "Reading/Books/Fiction", icon: "📕", color: "#c4473a"))
        try await sync(mac, cloud)
        try await sync(phone, cloud)
        try await sync(mac, cloud)
        XCTAssertNil(try mac.tags().first(where: { $0.id == novels.id }))
        XCTAssertEqual(try mac.post(p)?.tags, [])

        // Out-of-order rename chain in a single pull.
        let alpha = try phone.createTag(TagInput(name: "Alpha", icon: "💡", color: "#5f7fa8"))
        let beta = try phone.createTag(TagInput(name: "Beta", icon: "📖", color: "#3f9b5c"))
        try await sync(phone, cloud)
        try await sync(mac, cloud)
        try phone.updateTag(beta.id, TagInput(name: "Gamma", icon: "📖", color: "#3f9b5c"))
        try phone.updateTag(alpha.id, TagInput(name: "Beta", icon: "💡", color: "#5f7fa8"))
        try await sync(phone, cloud)
        // Reverse order on server so Alpha->Beta arrives before Beta->Gamma.
        let n = cloud.tagLog.count
        if cloud.tagLog[n - 2] == beta.id && cloud.tagLog[n - 1] == alpha.id {
            cloud.tagLog.swapAt(n - 2, n - 1)
        }
        try await sync(mac, cloud)
        macByName = Dictionary(try mac.tags().map { ($0.name, $0) }, uniquingKeysWith: { a, _ in a })
        XCTAssertEqual(macByName["Beta"]?.id, alpha.id)
        XCTAssertEqual(macByName["Gamma"]?.id, beta.id)
        XCTAssertNil(macByName["Alpha"])

        // 3-way post tag merge without conflict copy.
        let tx = try phone.createTag(TagInput(name: "X"))
        let ty = try phone.createTag(TagInput(name: "Y"))
        let tz = try phone.createTag(TagInput(name: "Z"))
        let shared = try phone.create(body: "shared", tags: [tx.id])
        try await sync(phone, cloud)
        try await sync(mac, cloud)
        try phone.update(shared, title: "", body: "edited", keep: [], tags: [tx.id, ty.id])
        try mac.update(shared, title: "", body: "shared", keep: [], tags: [tz.id])
        try await sync(phone, cloud)
        try await sync(mac, cloud)
        try await sync(phone, cloud)
        for store in [phone, mac] {
            let post = try XCTUnwrap(try store.post(shared))
            XCTAssertEqual(post.body, "edited")
            XCTAssertEqual(Set(post.tags), [ty.id, tz.id])
        }
    }

    func testTagUpgradeMigration() async throws {
        let cloud = FakeCloud()
        let phone = try temporaryStore()
        let mac = try temporaryStore()
        let tag = try phone.createTag(TagInput(name: "Archive", icon: "📦", color: "#55555c"))
        let p = try phone.create(body: "legacy tagged", tags: [tag.id])
        // Simulate pre-tag linked library on phone.
        try phone.write {
            try phone.db.run("DELETE FROM sync_meta WHERE key='cloud.tagsMigrated'")
            try phone.db.run("UPDATE tags SET sync_state=0")
            try phone.db.run("UPDATE posts SET sync_state=0")
            try phone.db.run("UPDATE post_tags SET sync_state=0")
            try phone.writeMeta("account", "user-1")
            var cp = try XCTUnwrap(try phone.readCloudPost(p))
            cp.tags = nil
            try phone.writeMeta(p, cp.base(Data("1".utf8)))
            cloud.records[p] = FakeCloud.Stored(payload: try CloudPost.encoder.encode(cp), assets: [], revision: 1)
            cloud.log.append(p)
        }
        try await sync(mac, cloud, enable: true)
        try await sync(phone, cloud)
        try await sync(mac, cloud)
        XCTAssertEqual(try mac.post(p)?.tags, [tag.id])
        XCTAssertEqual(try mac.tags().first(where: { $0.id == tag.id })?.count, 1)
    }

    func testDecodesLegacySyncBase() throws {
        // Sync metadata written before pinned existed has no Pinned key.
        let json = #"{"System":"AQID","HLC":"001700000000000-0003-0011223344556677","Content":"abc","Favorite":true,"Trashed":false}"#
        let base = try JSONDecoder().decode(CloudBase.self, from: Data(json.utf8))
        XCTAssertEqual(base.System, Data([1, 2, 3]))
        XCTAssertEqual(base.HLC, "001700000000000-0003-0011223344556677")
        XCTAssertEqual(base.Content, "abc")
        XCTAssertTrue(base.Favorite)
        XCTAssertFalse(base.Pinned)
        XCTAssertFalse(base.Trashed)
        XCTAssertFalse(base.TagsSynced)
        XCTAssertEqual(base.Tags, [])
    }

    /// Writes a payload from this side for the Go interop check, when asked.
    func testWritesPayloadForGo() throws {
        guard let path = ProcessInfo.processInfo.environment["TORI_INTEROP_OUT"] else { throw XCTSkip("set TORI_INTEROP_OUT") }
        let store = try temporaryStore()
        let tag = try store.createTag(TagInput(name: "Reading/Books", icon: "📚", color: "#3f9b5c"))
        let id = try store.create(body: "swift ✓ <ok> & tori://post/p_x", tags: [tag.id],
                                  attachments: [NewAttachment(name: "a.png", mime: "image/png", data: Data([9, 9])), .text("t")])
        try store.setFavorite(id, true)
        try store.setPinned(id, true)
        let p = try XCTUnwrap(try store.locked { try store.readCloudPost(id) })
        let ct = try XCTUnwrap(try store.locked { try store.readCloudTag(tag.id) })
        let out = URL(fileURLWithPath: path)
        try FileManager.default.createDirectory(at: out, withIntermediateDirectories: true)
        let record = try p.record(files: store.files, directory: out, base: CloudBase())
        try record.payload.write(to: out.appendingPathComponent("payload.json"))
        try ct.record(base: CloudTagBase()).payload.write(to: out.appendingPathComponent("tag.json"))
        try record.assets.map(\.lastPathComponent).joined(separator: "\n").write(to: out.appendingPathComponent("assets.txt"), atomically: true, encoding: .utf8)
    }

    func testProfileFromMac() async throws {
        let store = try temporaryStore()
        let cloud = FakeCloud()
        let payload = #"{"version":1,"username":"Li","avatar":0,"agents":[{"name":"astra","avatar":1},{"name":"plain","avatar":-1}]}"#
        cloud.profile = (Data(payload.utf8), [Data("me".utf8), Data("bot".utf8)])
        cloud.profileRevision = 1
        let run = SyncRun(store: store, cloud: cloud)
        try await run.sync(enable: {})
        let profile = store.profile()
        XCTAssertEqual(profile.username, "Li")
        XCTAssertEqual(profile.avatar, Data("me".utf8))
        XCTAssertEqual(profile.agentAvatars, ["astra": Data("bot".utf8)])
        XCTAssertTrue(run.changed)

        // Unchanged: nothing new to apply.
        let again = SyncRun(store: store, cloud: cloud)
        try await again.sync()
        XCTAssertFalse(again.changed)
        XCTAssertEqual(store.profile().username, "Li")
    }

}
