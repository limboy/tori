import Foundation

/// A tag record stored in the ToriTags zone, matching cloudTag in cloud_records.go.
struct CloudTag: Codable, Equatable {
    var version = 1
    var id: String
    var hlc = ""
    var name = ""
    var icon = ""
    var color = ""
    var position = ""
    var createdAt: Int64 = 0
    var updatedAt: Int64 = 0
    var deletedAt: Int64?
    /// Has local changes not yet uploaded. Never in the payload.
    var dirty = false

    enum CodingKeys: String, CodingKey {
        case version, id, hlc, name, icon, color, position, createdAt, updatedAt, deletedAt
    }

    init(id: String) { self.id = id }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        version = try c.decodeIfPresent(Int.self, forKey: .version) ?? 0
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        hlc = try c.decodeIfPresent(String.self, forKey: .hlc) ?? ""
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        icon = try c.decodeIfPresent(String.self, forKey: .icon) ?? ""
        color = try c.decodeIfPresent(String.self, forKey: .color) ?? ""
        position = try c.decodeIfPresent(String.self, forKey: .position) ?? ""
        createdAt = try c.decodeIfPresent(Int64.self, forKey: .createdAt) ?? 0
        updatedAt = try c.decodeIfPresent(Int64.self, forKey: .updatedAt) ?? 0
        deletedAt = try c.decodeIfPresent(Int64.self, forKey: .deletedAt)
    }

    func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(version, forKey: .version)
        try c.encode(id, forKey: .id)
        try c.encode(hlc, forKey: .hlc)
        try c.encode(name, forKey: .name)
        try c.encode(icon, forKey: .icon)
        try c.encode(color, forKey: .color)
        try c.encode(position, forKey: .position)
        try c.encode(createdAt, forKey: .createdAt)
        try c.encode(updatedAt, forKey: .updatedAt)
        try c.encodeIfPresent(deletedAt, forKey: .deletedAt)
    }

    func validate() throws {
        let invalid = ToriError("Invalid or unsupported CloudKit tag. Check for an app update.")
        guard version == 1, ToriClock.validTagID(id), let h = ToriClock.parseHLC(hlc), h.device.count == 16,
              h.device.allSatisfy(\.isHexDigit), ToriClock.formatHLC(h.ms, h.counter, h.device) == hlc else {
            throw invalid
        }
        if deletedAt != nil { return }
        guard !name.isEmpty, !name.unicodeScalars.contains("\0"), name.unicodeScalars.count <= 250,
              !icon.isEmpty, icon.unicodeScalars.count <= TagLimits.maxIconScalars,
              Tags.isValidColor(color), TagPosition.valid(position) else {
            throw ToriError("Invalid CloudKit tag fields.")
        }
    }

    func record(base: CloudTagBase) throws -> CloudRecord {
        try validate()
        return CloudRecord(name: id, payload: try CloudPost.encoder.encode(self), assets: [], system: base.System)
    }

    static func decode(_ r: CloudRecord) throws -> CloudTag {
        let t = try JSONDecoder().decode(CloudTag.self, from: r.payload)
        guard t.id == r.name, r.assets.isEmpty, !r.system.isEmpty else {
            throw ToriError("Incomplete CloudKit tag record.")
        }
        try t.validate()
        return t
    }
}

struct CloudTagBase: Codable, Equatable {
    var System = Data()
    var HLC = ""

    init(System: Data = Data(), HLC: String = "") {
        self.System = System
        self.HLC = HLC
    }
}

func sortedUniqueStrings(_ list: [String]) -> [String] {
    var out: [String] = []
    for item in list.sorted() where out.last != item {
        out.append(item)
    }
    return out
}

/// One post and its ordered attachments: the payload of a CloudKit record,
/// field for field what the Mac app writes (cloud_records.go).
struct CloudPost: Codable, Equatable {
    var version = 1
    var id: String
    var hlc = ""
    var createdAt: Int64 = 0
    var updatedAt: Int64 = 0
    var deletedAt: Int64?
    var purgedAt: Int64?
    var favorite = false
    var pinned = false
    var replyTo = ""
    var author = ""
    var title = ""
    var body = ""
    /// Nil when omitted (purged record or pre-tag client); empty array means explicitly untagged.
    var tags: [String]?
    var attachments: [CloudFile] = []
    /// Has local changes not yet uploaded. Never in the payload.
    var dirty = false

    enum CodingKeys: String, CodingKey {
        case version, id, hlc, createdAt, updatedAt, deletedAt, purgedAt, favorite, pinned, replyTo, author, title, body, tags, attachments
    }

    init(id: String) { self.id = id }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        version = try c.decodeIfPresent(Int.self, forKey: .version) ?? 0
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        hlc = try c.decodeIfPresent(String.self, forKey: .hlc) ?? ""
        createdAt = try c.decodeIfPresent(Int64.self, forKey: .createdAt) ?? 0
        updatedAt = try c.decodeIfPresent(Int64.self, forKey: .updatedAt) ?? 0
        deletedAt = try c.decodeIfPresent(Int64.self, forKey: .deletedAt)
        purgedAt = try c.decodeIfPresent(Int64.self, forKey: .purgedAt)
        favorite = try c.decodeIfPresent(Bool.self, forKey: .favorite) ?? false
        pinned = try c.decodeIfPresent(Bool.self, forKey: .pinned) ?? false
        replyTo = try c.decodeIfPresent(String.self, forKey: .replyTo) ?? ""
        author = try c.decodeIfPresent(String.self, forKey: .author) ?? ""
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
        body = try c.decodeIfPresent(String.self, forKey: .body) ?? ""
        tags = try c.decodeIfPresent([String].self, forKey: .tags)
        attachments = try c.decodeIfPresent([CloudFile].self, forKey: .attachments) ?? []
    }

    // Go's omitempty: empty strings, nil times and no attachments are left out.
    func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(version, forKey: .version)
        try c.encode(id, forKey: .id)
        try c.encode(hlc, forKey: .hlc)
        try c.encode(createdAt, forKey: .createdAt)
        try c.encode(updatedAt, forKey: .updatedAt)
        try c.encodeIfPresent(deletedAt, forKey: .deletedAt)
        try c.encodeIfPresent(purgedAt, forKey: .purgedAt)
        try c.encode(favorite, forKey: .favorite)
        if pinned { try c.encode(pinned, forKey: .pinned) }
        if !replyTo.isEmpty { try c.encode(replyTo, forKey: .replyTo) }
        if !author.isEmpty { try c.encode(author, forKey: .author) }
        if !title.isEmpty { try c.encode(title, forKey: .title) }
        if !body.isEmpty { try c.encode(body, forKey: .body) }
        if let tags { try c.encode(tags, forKey: .tags) }
        if !attachments.isEmpty { try c.encode(attachments, forKey: .attachments) }
    }

    static func == (a: CloudPost, b: CloudPost) -> Bool {
        let e = JSONEncoder()
        e.outputFormatting = .sortedKeys
        return (try? e.encode(a)) == (try? e.encode(b)) && a.dirty == b.dirty
    }
}

struct CloudFile: Codable, Equatable {
    var id: String
    var kind: AttachmentKind
    var name: String
    var mime: String
    var size: Int64
    var sha256: String
    var width = 0
    var height = 0
    var createdAt: Int64 = 0
    /// The file in the library's folder, for images and files.
    var file = ""
    /// Where to copy the content from when the post is written.
    var source: URL?
    /// The content of a text attachment.
    var text = ""

    enum CodingKeys: String, CodingKey { case id, kind, name, mime, size, sha256, width, height, createdAt }

    init(id: String, kind: AttachmentKind, name: String, mime: String, size: Int64, sha256: String) {
        self.id = id
        self.kind = kind
        self.name = name
        self.mime = mime
        self.size = size
        self.sha256 = sha256
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        let rawKind = try c.decodeIfPresent(String.self, forKey: .kind) ?? ""
        guard let kind = AttachmentKind(rawValue: rawKind) else { throw ToriError("invalid CloudKit attachment") }
        self.kind = kind
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        mime = try c.decodeIfPresent(String.self, forKey: .mime) ?? ""
        size = try c.decodeIfPresent(Int64.self, forKey: .size) ?? 0
        sha256 = try c.decodeIfPresent(String.self, forKey: .sha256) ?? ""
        width = try c.decodeIfPresent(Int.self, forKey: .width) ?? 0
        height = try c.decodeIfPresent(Int.self, forKey: .height) ?? 0
        createdAt = try c.decodeIfPresent(Int64.self, forKey: .createdAt) ?? 0
    }

    func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(id, forKey: .id)
        try c.encode(kind, forKey: .kind)
        try c.encode(name, forKey: .name)
        try c.encode(mime, forKey: .mime)
        try c.encode(size, forKey: .size)
        try c.encode(sha256, forKey: .sha256)
        if width != 0 { try c.encode(width, forKey: .width) }
        if height != 0 { try c.encode(height, forKey: .height) }
        try c.encode(createdAt, forKey: .createdAt)
    }
}

/// The last acknowledged server version of a post: system fields for
/// conditional writes and digests for three-way merges.
struct CloudBase: Codable, Equatable {
    var System = Data()
    var HLC = ""
    var Content = ""
    var Favorite = false
    var Pinned = false
    var Trashed = false
    var TagsSynced = false
    var Tags: [String] = []

    enum CodingKeys: String, CodingKey {
        case System, HLC, Content, Favorite, Pinned, Trashed, TagsSynced, Tags
    }

    init(System: Data = Data(), HLC: String = "", Content: String = "", Favorite: Bool = false, Pinned: Bool = false, Trashed: Bool = false, TagsSynced: Bool = false, Tags: [String] = []) {
        self.System = System
        self.HLC = HLC
        self.Content = Content
        self.Favorite = Favorite
        self.Pinned = Pinned
        self.Trashed = Trashed
        self.TagsSynced = TagsSynced
        self.Tags = Tags
    }

    // Metadata saved by earlier versions may lack Pinned, TagsSynced, and Tags.
    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        System = try c.decodeIfPresent(Data.self, forKey: .System) ?? Data()
        HLC = try c.decodeIfPresent(String.self, forKey: .HLC) ?? ""
        Content = try c.decodeIfPresent(String.self, forKey: .Content) ?? ""
        Favorite = try c.decodeIfPresent(Bool.self, forKey: .Favorite) ?? false
        Pinned = try c.decodeIfPresent(Bool.self, forKey: .Pinned) ?? false
        Trashed = try c.decodeIfPresent(Bool.self, forKey: .Trashed) ?? false
        TagsSynced = try c.decodeIfPresent(Bool.self, forKey: .TagsSynced) ?? false
        Tags = try c.decodeIfPresent([String].self, forKey: .Tags) ?? []
    }
}

/// A record as the transport carries it.
public struct CloudRecord: Sendable {
    public var name: String
    public var payload: Data
    public var assets: [URL]
    public var system: Data

    public init(name: String, payload: Data, assets: [URL], system: Data) {
        self.name = name
        self.payload = payload
        self.assets = assets
        self.system = system
    }
}

extension CloudPost {
    static let encoder: JSONEncoder = {
        let e = JSONEncoder()
        e.outputFormatting = [.sortedKeys, .withoutEscapingSlashes]
        return e
    }()

    func base(_ system: Data) -> CloudBase {
        var p = self
        var b = CloudBase(System: system, HLC: hlc, Content: "", Favorite: favorite, Pinned: pinned, Trashed: deletedAt != nil)
        if let tags {
            b.TagsSynced = true
            b.Tags = sortedUniqueStrings(tags)
        }
        p.hlc = ""
        p.updatedAt = 0
        p.deletedAt = nil
        p.favorite = false
        p.pinned = false
        p.tags = nil
        // Media dimensions are a cache, not an edit to the content.
        for i in p.attachments.indices {
            p.attachments[i].width = 0
            p.attachments[i].height = 0
        }
        b.Content = digest((try? CloudPost.encoder.encode(p)) ?? Data())
        return b
    }

    func validate() throws {
        let invalid = ToriError("Invalid or unsupported CloudKit post. Check for an app update.")
        guard version == 1, ToriClock.validPostID(id), let h = ToriClock.parseHLC(hlc), h.device.count == 16,
              h.device.allSatisfy(\.isHexDigit), ToriClock.formatHLC(h.ms, h.counter, h.device) == hlc,
              replyTo.isEmpty || replyTo == Store.deletedRef || ToriClock.validPostID(replyTo) else { throw invalid }
        if purgedAt != nil {
            guard deletedAt != nil, body.isEmpty, title.isEmpty, attachments.isEmpty, (tags?.isEmpty ?? true) else {
                throw ToriError("invalid purge marker")
            }
            return
        }
        if let tags {
            var seenTags: Set<String> = []
            for tid in tags {
                guard ToriClock.validTagID(tid), seenTags.insert(tid).inserted else {
                    throw ToriError("invalid CloudKit post tag")
                }
            }
        }
        try Store.check(title: title, body: body, attachments: attachments.count)
        var seen: Set<String> = []
        for a in attachments {
            guard a.id.hasPrefix("a_"), ToriClock.validPostID("p_" + a.id.dropFirst(2)), !seen.contains(a.id),
                  a.size >= 0, a.size <= Limits.upload, (a.name as NSString).lastPathComponent == a.name, !a.name.isEmpty else {
                throw ToriError("invalid CloudKit attachment")
            }
            seen.insert(a.id)
        }
    }

    /// The record to upload, its assets staged in a directory.
    func record(files: URL, directory: URL, base: CloudBase) throws -> CloudRecord {
        try validate()
        var assets: [URL] = []
        for a in attachments {
            var data = Data(a.text.utf8)
            if a.kind != .text {
                guard !a.file.isEmpty, (a.file as NSString).lastPathComponent == a.file else { throw ToriError("invalid attachment path") }
                data = try Data(contentsOf: files.appendingPathComponent(a.file))
            }
            guard Int64(data.count) == a.size, digest(data) == a.sha256 else { throw ToriError("Attachment \(a.id) changed on disk.") }
            let url = directory.appendingPathComponent(a.id)
            try data.write(to: url)
            assets.append(url)
        }
        return CloudRecord(name: id, payload: try CloudPost.encoder.encode(self), assets: assets, system: base.System)
    }

    static func decode(_ r: CloudRecord) throws -> CloudPost {
        var p = try JSONDecoder().decode(CloudPost.self, from: r.payload)
        guard p.id == r.name, r.assets.count == p.attachments.count, !r.system.isEmpty else {
            throw ToriError("Incomplete CloudKit record.")
        }
        try p.validate()
        for (i, url) in r.assets.enumerated() {
            let data = try Data(contentsOf: url)
            guard Int64(data.count) == p.attachments[i].size, digest(data) == p.attachments[i].sha256 else {
                throw ToriError("Damaged iCloud attachment \(p.attachments[i].id).")
            }
            if p.attachments[i].kind == .text {
                p.attachments[i].text = String(decoding: data, as: UTF8.self)
            } else {
                p.attachments[i].source = url
            }
        }
        return p
    }
}

extension Store {
    static let metaEncoder = JSONEncoder()

    func readMeta<T: Decodable>(_ key: String, as type: T.Type) throws -> T? {
        guard let raw = try db.one("SELECT value FROM sync_meta WHERE key=?", "cloud." + key, map: { $0.string(0) }) else { return nil }
        return try JSONDecoder().decode(T.self, from: Data(raw.utf8))
    }

    func writeMeta<T: Encodable>(_ key: String, _ value: T) throws {
        let data = try Store.metaEncoder.encode(value)
        try db.run("INSERT OR REPLACE INTO sync_meta(key,value) VALUES(?,?)", "cloud." + key, String(decoding: data, as: UTF8.self))
    }

    func readCloudTag(_ id: String) throws -> CloudTag? {
        try db.one("""
        SELECT hlc,name,icon,color,position,created_at,updated_at,deleted_at,sync_state!=0
        FROM tags WHERE id=?
        """, id) { r -> CloudTag in
            var t = CloudTag(id: id)
            t.hlc = r.string(0)
            t.name = r.string(1)
            t.icon = r.string(2)
            t.color = r.string(3)
            t.position = r.string(4)
            t.createdAt = r.int64(5)
            t.updatedAt = r.int64(6)
            t.deletedAt = r.optionalInt64(7)
            t.dirty = r.bool(8)
            return t
        }
    }

    func putCloudTag(_ t: CloudTag) throws {
        try db.run("""
        INSERT INTO tags(id,name,icon,color,position,created_at,updated_at,deleted_at,hlc,sync_state)
        VALUES(?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET
        name=excluded.name,icon=excluded.icon,color=excluded.color,position=excluded.position,
        created_at=excluded.created_at,updated_at=excluded.updated_at,deleted_at=excluded.deleted_at,
        hlc=excluded.hlc,sync_state=excluded.sync_state
        """, t.id, t.name, t.icon, t.color, t.position, t.createdAt, t.updatedAt, t.deletedAt, t.hlc, t.dirty)
        if let deletedAt = t.deletedAt {
            try db.run("UPDATE post_tags SET deleted_at=?,updated_at=?,hlc=?,sync_state=1 WHERE tag_id=? AND deleted_at IS NULL",
                       deletedAt, t.updatedAt, t.hlc, t.id)
        }
    }

    func readCloudPost(_ id: String) throws -> CloudPost? {
        guard var p = try db.one("""
        SELECT hlc,created_at,updated_at,deleted_at,purged_at,favorite,pinned,COALESCE(reply_to,''),author,title,body,sync_state!=0
        FROM posts WHERE id=?
        """, id, map: { r -> CloudPost in
            var p = CloudPost(id: id)
            p.hlc = r.string(0)
            p.createdAt = r.int64(1)
            p.updatedAt = r.int64(2)
            p.deletedAt = r.optionalInt64(3)
            p.purgedAt = r.optionalInt64(4)
            p.favorite = r.bool(5)
            p.pinned = r.bool(6)
            p.replyTo = r.string(7)
            p.author = r.string(8)
            p.title = r.string(9)
            p.body = r.string(10)
            p.dirty = r.bool(11)
            return p
        }) else { return nil }
        p.attachments = try db.query("""
        SELECT id,kind,name,mime,size,sha256,width,height,created_at,file,text
        FROM attachments WHERE post_id=? AND deleted_at IS NULL ORDER BY position,id
        """, id) { r in
            var a = CloudFile(id: r.string(0), kind: AttachmentKind(rawValue: r.string(1)) ?? .file, name: r.string(2),
                              mime: r.string(3), size: r.int64(4), sha256: r.string(5))
            a.width = r.int(6)
            a.height = r.int(7)
            a.createdAt = r.int64(8)
            a.file = r.string(9)
            a.text = r.string(10)
            if a.kind == .text { a.sha256 = digest(Data(a.text.utf8)) }
            return a
        }
        if p.purgedAt == nil {
            p.tags = try db.query("""
            SELECT pt.tag_id FROM post_tags pt JOIN tags t ON t.id = pt.tag_id
            WHERE pt.post_id=? AND pt.deleted_at IS NULL AND t.deleted_at IS NULL ORDER BY pt.tag_id
            """, id) { $0.string(0) }
        }
        return p
    }

    /// Writes a complete snapshot. New file names keep a rollback safe even
    /// when an attachment is being replaced.
    func putCloudPost(_ p: CloudPost, created: inout [String]) throws {
        try db.run("""
        INSERT INTO posts(id,hlc,created_at,updated_at,deleted_at,purged_at,favorite,pinned,reply_to,author,title,body,sync_state)
        VALUES(?,?,?,?,?,?,?,?,NULLIF(?,''),?,?,?,?) ON CONFLICT(id) DO UPDATE SET
        hlc=excluded.hlc,created_at=excluded.created_at,updated_at=excluded.updated_at,deleted_at=excluded.deleted_at,
        purged_at=excluded.purged_at,favorite=excluded.favorite,pinned=excluded.pinned,reply_to=excluded.reply_to,author=excluded.author,
        title=excluded.title,body=excluded.body,sync_state=excluded.sync_state
        """, p.id, p.hlc, p.createdAt, p.updatedAt, p.deletedAt, p.purgedAt, p.favorite, p.pinned, p.replyTo, p.author, p.title, p.body, p.dirty)
        if p.purgedAt != nil {
            try setTags(postID: p.id, tags: [], now: p.updatedAt, hlc: p.hlc)
        } else if let tags = p.tags {
            try setTags(postID: p.id, tags: tags, now: p.updatedAt, hlc: p.hlc)
        }
        try db.run("DELETE FROM attachments WHERE post_id=?", p.id)
        for (i, a) in p.attachments.enumerated() {
            var file = ""
            if a.kind != .text {
                guard let source = a.source else { throw ToriError("Missing attachment \(a.id).") }
                let ext = (a.name as NSString).pathExtension.lowercased()
                file = ToriClock.newID("a") + (ext.isEmpty ? "" : "." + ext)
                created.append(file)
                try FileManager.default.copyItem(at: source, to: files.appendingPathComponent(file))
            }
            try db.run("""
            INSERT INTO attachments(id,post_id,kind,name,mime,size,file,sha256,text,width,height,position,created_at,updated_at,hlc,sync_state)
            VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
            """, a.id, p.id, a.kind.rawValue, a.name, a.mime, a.size, file, a.sha256, a.text, a.width, a.height, i,
                       a.createdAt, p.updatedAt, p.hlc, p.dirty)
        }
    }

    /// Keeps both versions of competing content edits: the server's keeps
    /// the ID and replies, the local one becomes a new post.
    func copyConflict(_ local: CloudPost, created: inout [String]) throws {
        let original = local.id
        var p = local
        p.id = ToriClock.newID("p")
        p.createdAt = ToriClock.nowMs()
        p.updatedAt = p.createdAt
        p.deletedAt = nil
        p.hlc = try ToriClock.next(db, device: deviceID, now: p.createdAt)
        for i in p.attachments.indices {
            let id = ToriClock.newID("a")
            p.body = p.body.replacingOccurrences(of: "tori://file/" + p.attachments[i].id, with: "tori://file/" + id)
            p.attachments[i].id = id
            if !p.attachments[i].file.isEmpty {
                p.attachments[i].source = files.appendingPathComponent(p.attachments[i].file)
            }
        }
        p.tags = nil
        try putCloudPost(p, created: &created)
        try db.run("""
        INSERT INTO post_tags(post_id,tag_id,updated_at,hlc,sync_state)
        SELECT ?,tag_id,?,?,1 FROM post_tags WHERE post_id=? AND deleted_at IS NULL
        """, p.id, p.updatedAt, p.hlc, original)
    }
}
