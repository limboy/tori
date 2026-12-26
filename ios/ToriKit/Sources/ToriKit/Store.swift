import CryptoKit
import Foundation
import UniformTypeIdentifiers

public enum AttachmentKind: String, Codable, Sendable {
    case image, file, text
}

public struct Attachment: Identifiable, Hashable, Sendable {
    public let id: String
    public let kind: AttachmentKind
    public let name: String
    public let mime: String
    public let size: Int64
    /// The local file, for images and files.
    public let url: URL?
    /// The content of pasted text.
    public let text: String
    public let width: Int
    public let height: Int

    public var isVideo: Bool { mime.hasPrefix("video/") }
}

public struct Post: Identifiable, Hashable, Sendable {
    public let id: String
    /// An article's title; empty for a plain post.
    public var title: String
    /// The agent that wrote it, or empty for the user's own posts.
    public var author: String
    public var body: String
    public var createdAt: Int64
    public var favorite: Bool
    /// Pinned posts and articles stay at the top of a timeline.
    public var pinned: Bool = false
    /// The post it replies to: empty for none, "deleted" for one purged.
    public var replyTo: String
    public var deleted: Bool
    public var tags: [String] = []
    public var attachments: [Attachment] = []
    public var replies: Int = 0
    var refs: [Post] = []
    public var links: [Post] = []

    public var isArticle: Bool { !title.isEmpty }
    public var date: Date { Date(timeIntervalSince1970: TimeInterval(createdAt) / 1000) }
    /// The post it replies to, unless that was deleted.
    public var ref: Post? { refs.first }
    public var isReply: Bool { !replyTo.isEmpty }
}

public enum Library: String, CaseIterable, Identifiable, Sendable {
    case activities, posts, articles, favorites, tasks, untagged, trash
    public var id: String { rawValue }
}

public enum FeedSource: Hashable, Sendable {
    case library(Library)
    case tag(String)
}

public struct Counts: Equatable, Sendable {
    public var all = 0, activities = 0, posts = 0, articles = 0, favorites = 0, tasks = 0, untagged = 0, trash = 0

    public init() {}

    init(all: Int, activities: Int, posts: Int, articles: Int, favorites: Int, tasks: Int, untagged: Int, trash: Int) {
        (self.all, self.activities, self.posts, self.articles, self.favorites, self.tasks, self.untagged, self.trash) =
            (all, activities, posts, articles, favorites, tasks, untagged, trash)
    }

    public subscript(_ library: Library) -> Int {
        switch library {
        case .activities: activities
        case .posts: posts
        case .articles: articles
        case .favorites: favorites
        case .tasks: tasks
        case .untagged: untagged
        case .trash: trash
        }
    }
}

public struct FeedPage: Sendable {
    public var posts: [Post]
    public var hasMore: Bool
}

/// A file or text the composer attaches, before it is posted.
public struct NewAttachment: Identifiable, Sendable {
    public let id = UUID()
    public var name: String
    public var mime: String
    public var data: Data
    public var isText = false

    public init(name: String, mime: String, data: Data) {
        self.name = name
        self.mime = mime
        self.data = data
    }

    public static func text(_ text: String, name: String = "Pasted text") -> NewAttachment {
        var a = NewAttachment(name: name, mime: "text/plain", data: Data(text.utf8))
        a.isText = true
        return a
    }

    var kind: AttachmentKind { isText ? .text : mime.hasPrefix("image/") ? .image : .file }

    /// How it looks before it's saved, with its content in a file at `url`.
    public func unsaved(at url: URL) -> Attachment {
        Attachment(id: id.uuidString, kind: kind, name: name, mime: mime, size: Int64(data.count),
                   url: url, text: "", width: 0, height: 0)
    }
}

public enum Limits {
    public static let body = 10_000
    public static let articleBody = 100_000
    public static let title = 200
    public static let upload = 50 << 20
}

func digest(_ data: Data) -> String {
    SHA256.hash(data: data).map { String(format: "%02x", $0) }.joined()
}

/// Tori's library on this device: a SQLite file and an attachments folder in
/// the same layout the Mac app uses, so the sync engine reads the same rows.
public final class Store: @unchecked Sendable {
    public static let didChange = Notification.Name("ToriStoreDidChange")
    static let deletedRef = "deleted"
    static let trashDays: Int64 = 30

    let db: Database
    let lock = NSRecursiveLock()
    public let directory: URL
    public let files: URL
    public private(set) var deviceID = ""

    public init(directory: URL) throws {
        self.directory = directory
        files = directory.appendingPathComponent("files", isDirectory: true)
        try FileManager.default.createDirectory(at: files, withIntermediateDirectories: true)
        db = try Database(path: directory.appendingPathComponent("tori.db").path)
        try migrate()
    }

    /// The library in the app's Application Support folder.
    public static func standard() throws -> Store {
        let base = try FileManager.default.url(for: .applicationSupportDirectory, in: .userDomainMask, appropriateFor: nil, create: true)
        return try Store(directory: base.appendingPathComponent("Library", isDirectory: true))
    }

    func locked<T>(_ body: () throws -> T) rethrows -> T {
        lock.lock()
        defer { lock.unlock() }
        return try body()
    }

    func write<T>(_ body: () throws -> T) throws -> T {
        try locked { try db.transaction(body) }
    }

    func changed() {
        NotificationCenter.default.post(name: Store.didChange, object: self)
    }

    private func migrate() throws {
        try db.exec("""
        CREATE TABLE IF NOT EXISTS sync_meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
        CREATE TABLE IF NOT EXISTS tags (
            id TEXT PRIMARY KEY, name TEXT NOT NULL, icon TEXT NOT NULL, color TEXT NOT NULL,
            position TEXT NOT NULL, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL,
            deleted_at INTEGER, hlc TEXT NOT NULL DEFAULT '', sync_state INTEGER NOT NULL DEFAULT 1);
        CREATE UNIQUE INDEX IF NOT EXISTS tags_name ON tags(name COLLATE NOCASE) WHERE deleted_at IS NULL;
        CREATE INDEX IF NOT EXISTS tags_dirty ON tags(sync_state) WHERE sync_state != 0;
        CREATE TABLE IF NOT EXISTS posts (
            id TEXT PRIMARY KEY, body TEXT NOT NULL, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL,
            deleted_at INTEGER, purged_at INTEGER, reply_to TEXT,
            favorite INTEGER NOT NULL DEFAULT 0 CHECK (favorite IN (0, 1)),
            pinned INTEGER NOT NULL DEFAULT 0 CHECK (pinned IN (0, 1)),
            title TEXT NOT NULL DEFAULT '', author TEXT NOT NULL DEFAULT '',
            hlc TEXT NOT NULL DEFAULT '', sync_state INTEGER NOT NULL DEFAULT 1);
        CREATE INDEX IF NOT EXISTS posts_created ON posts(created_at, id);
        CREATE INDEX IF NOT EXISTS posts_reply_to ON posts(reply_to) WHERE reply_to IS NOT NULL;
        CREATE INDEX IF NOT EXISTS posts_dirty ON posts(sync_state) WHERE sync_state != 0;
        CREATE TABLE IF NOT EXISTS post_tags (
            post_id TEXT NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
            tag_id TEXT NOT NULL REFERENCES tags(id) ON DELETE CASCADE,
            updated_at INTEGER NOT NULL, deleted_at INTEGER,
            hlc TEXT NOT NULL DEFAULT '', sync_state INTEGER NOT NULL DEFAULT 1,
            PRIMARY KEY (post_id, tag_id));
        CREATE INDEX IF NOT EXISTS post_tags_tag ON post_tags(tag_id) WHERE deleted_at IS NULL;
        CREATE INDEX IF NOT EXISTS post_tags_dirty ON post_tags(sync_state) WHERE sync_state != 0;
        CREATE TABLE IF NOT EXISTS attachments (
            id TEXT PRIMARY KEY, post_id TEXT REFERENCES posts(id) ON DELETE CASCADE,
            kind TEXT NOT NULL, name TEXT NOT NULL, mime TEXT NOT NULL, size INTEGER NOT NULL,
            file TEXT NOT NULL DEFAULT '', sha256 TEXT NOT NULL DEFAULT '', text TEXT NOT NULL DEFAULT '',
            width INTEGER NOT NULL DEFAULT 0, height INTEGER NOT NULL DEFAULT 0, position INTEGER NOT NULL DEFAULT 0,
            blob_state TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL,
            deleted_at INTEGER, hlc TEXT NOT NULL DEFAULT '', sync_state INTEGER NOT NULL DEFAULT 1);
        CREATE INDEX IF NOT EXISTS attachments_post ON attachments(post_id) WHERE deleted_at IS NULL;
        """)
        // Libraries made by earlier versions may lack newer columns.
        let columns = try db.query("PRAGMA table_info(posts)") { $0.string(1) }
        for (name, definition) in [
            ("author", "TEXT NOT NULL DEFAULT ''"),
            ("pinned", "INTEGER NOT NULL DEFAULT 0 CHECK (pinned IN (0, 1))"),
        ] where !columns.contains(name) {
            try db.run("ALTER TABLE posts ADD COLUMN \(name) \(definition)")
        }
        if let id = try db.one("SELECT value FROM sync_meta WHERE key='device_id'", map: { $0.string(0) }) {
            deviceID = id
        } else {
            deviceID = ToriClock.newDeviceID()
            try db.run("INSERT INTO sync_meta(key,value) VALUES('device_id',?)", deviceID)
        }
        let seeded = try db.one("SELECT value FROM sync_meta WHERE key='starter_tags_seeded'", map: { $0.string(0) }) != nil
        if !seeded {
            let count = try db.one("SELECT COUNT(*) FROM tags", map: { $0.int(0) }) ?? 0
            if count == 0 {
                let now = ToriClock.nowMs()
                for t in Tags.starterTags {
                    try db.run("""
                    INSERT INTO tags (id, name, icon, color, position, created_at, updated_at, hlc, sync_state)
                    VALUES (?, ?, ?, ?, ?, ?, 0, ?, 1)
                    """, t.id, t.input.name, t.input.icon, t.input.color, t.position, now, Tags.starterHLC)
                }
            }
            try db.run("INSERT OR IGNORE INTO sync_meta(key,value) VALUES('starter_tags_seeded','1')")
        }
    }

    // MARK: Reading

    static let inTrash = "p.deleted_at IS NOT NULL AND p.purged_at IS NULL"
    static let mayHaveTasks = "p.body LIKE '%[ ]%'"
    static let postCols = "p.id, p.title, p.body, p.created_at, COALESCE(p.reply_to, ''), p.favorite, p.pinned, p.author, p.deleted_at IS NOT NULL"

    static func nestedUnder(_ col: String, _ parent: String) -> String {
        "\(col) COLLATE NOCASE >= (\(parent) || '/') AND \(col) COLLATE NOCASE < (\(parent) || '0')"
    }

    static let tagSubtree = """
    SELECT r.id FROM tags r WHERE r.id = ? AND r.deleted_at IS NULL
    UNION ALL SELECT tt.id FROM tags tt JOIN tags r ON r.id = ? AND r.deleted_at IS NULL
    WHERE tt.deleted_at IS NULL AND \(nestedUnder("tt.name", "r.name"))
    """

    static func readPost(_ r: Row) -> Post {
        Post(id: r.string(0), title: r.string(1), author: r.string(7), body: r.string(2), createdAt: r.int64(3),
             favorite: r.bool(5), pinned: r.bool(6), replyTo: r.string(4), deleted: r.bool(8))
    }

    public func tags() throws -> [Tag] {
        try locked {
            try db.query("""
            SELECT t.id, t.name, t.icon, t.color,
                (SELECT COUNT(DISTINCT pt.post_id) FROM post_tags pt JOIN posts p ON p.id = pt.post_id
                 WHERE pt.deleted_at IS NULL AND p.deleted_at IS NULL AND p.purged_at IS NULL
                   AND pt.tag_id IN (SELECT t.id UNION ALL SELECT tt.id FROM tags tt WHERE tt.deleted_at IS NULL AND \(Store.nestedUnder("tt.name", "t.name"))))
            FROM tags t WHERE t.deleted_at IS NULL ORDER BY t.position, t.created_at, t.id
            """) { r in
                Tag(id: r.string(0), name: r.string(1), icon: r.string(2), color: r.string(3), count: r.int(4))
            }
        }
    }

    public func counts() throws -> Counts {
        try locked {
            try db.one("""
            SELECT COUNT(*), COUNT(*) FILTER (WHERE reply_to IS NULL),
                COALESCE(SUM(title = '' AND reply_to IS NULL), 0), COALESCE(SUM(title != ''), 0),
                COALESCE(SUM(favorite), 0),
                COALESCE(SUM(CASE WHEN body LIKE '%[ ]%' THEN open_tasks(body) END), 0),
                COALESCE(SUM(NOT EXISTS (SELECT 1 FROM post_tags pt WHERE pt.post_id = posts.id AND pt.deleted_at IS NULL)), 0),
                (SELECT COUNT(*) FROM posts p WHERE \(Store.inTrash))
            FROM posts WHERE deleted_at IS NULL AND purged_at IS NULL
            """) { r in
                Counts(all: r.int(0), activities: r.int(1), posts: r.int(2), articles: r.int(3),
                       favorites: r.int(4), tasks: r.int(5), untagged: r.int(6), trash: r.int(7))
            } ?? Counts()
        }
    }

    /// The words a post must all hold to match a search, in any order. "Words
    /// in quotes" stay together, as on the Mac (search.go).
    public static func searchTerms(_ search: String) -> [String] {
        var terms: [String] = []
        var word = ""
        var quoted = false
        func end() {
            let term = word.trimmingCharacters(in: .whitespacesAndNewlines)
            if !term.isEmpty { terms.append(term) }
            word = ""
        }
        for character in search {
            if "\"“”".contains(character) {
                end()
                quoted.toggle()
            } else if !quoted && character.isWhitespace {
                end()
            } else {
                word.append(character)
            }
        }
        end()
        let whole = search.trimmingCharacters(in: .whitespacesAndNewlines)
        return terms.isEmpty && !whole.isEmpty ? [whole] : terms
    }

    /// The conditions, and their arguments, that keep a library's or tag's posts.
    private static func conditions(_ source: FeedSource, searching: Bool) -> ([String], [Any?]) {
        switch source {
        case .library(.trash):
            return ([Store.inTrash], [])
        case .library(let library):
            var conditions = ["p.deleted_at IS NULL", "p.purged_at IS NULL"]
            switch library {
            // Searching Activities includes comments and replies.
            case .activities where !searching: conditions.append("p.reply_to IS NULL")
            case .posts: conditions += ["p.title = ''", "p.reply_to IS NULL"]
            case .articles: conditions.append("p.title != ''")
            case .favorites: conditions.append("p.favorite = 1")
            case .tasks: conditions.append("\(Store.mayHaveTasks) AND open_tasks(p.body) > 0")
            case .untagged: conditions.append("NOT EXISTS (SELECT 1 FROM post_tags pt WHERE pt.post_id = p.id AND pt.deleted_at IS NULL)")
            default: break
            }
            return (conditions, [])
        case .tag(let tagID):
            return ([
                "p.deleted_at IS NULL",
                "p.purged_at IS NULL",
                "EXISTS (SELECT 1 FROM post_tags pt WHERE pt.post_id = p.id AND pt.deleted_at IS NULL AND pt.tag_id IN (\(Store.tagSubtree)))",
            ], [tagID, tagID])
        }
    }

    /// How many of a library's or tag's posts were written each day, by the
    /// start of the day, for the activity heatmap.
    public func days(_ source: FeedSource, calendar: Calendar = .current) throws -> [Date: Int] {
        let times = try locked {
            let (conditions, args) = Store.conditions(source, searching: false)
            return try db.query("SELECT p.created_at FROM posts p WHERE \(conditions.joined(separator: " AND ")) ORDER BY p.created_at", args: args) { $0.int64(0) }
        }
        var days: [Date: Int] = [:]
        var day: DateRange?
        for ms in times {
            let date = Date(timeIntervalSince1970: TimeInterval(ms) / 1000)
            if day?.contains(date) != true { day = DateRange(.day, around: date, calendar: calendar) }
            if let day { days[day.start, default: 0] += 1 }
        }
        return days
    }

    /// A page of a library's or tag's posts, pinned first and then newest first.
    /// `range` keeps the posts written in it; `before` is the last post of the
    /// previous page.
    public func list(_ library: Library, search: String = "", range: DateRange? = nil, before: Post? = nil, limit: Int = 50) throws -> FeedPage {
        try list(.library(library), search: search, range: range, before: before, limit: limit)
    }

    public func list(_ source: FeedSource, search: String = "", range: DateRange? = nil, before: Post? = nil, limit: Int = 50) throws -> FeedPage {
        try locked {
            let query = search.trimmingCharacters(in: .whitespacesAndNewlines)
            let pinnedFirst = source != .library(.trash)
            var (conditions, args) = Store.conditions(source, searching: !query.isEmpty)
            if let range {
                conditions.append("p.created_at >= ? AND p.created_at < ?")
                args += [ToriClock.ms(range.start), ToriClock.ms(range.end)]
            }
            for term in Store.searchTerms(query) {
                let esc = term.replacingOccurrences(of: "\\", with: "\\\\")
                    .replacingOccurrences(of: "%", with: "\\%").replacingOccurrences(of: "_", with: "\\_")
                conditions.append(#"(p.body LIKE ? ESCAPE '\' OR p.title LIKE ? ESCAPE '\' OR EXISTS (SELECT 1 FROM attachments a WHERE a.post_id = p.id AND a.deleted_at IS NULL AND a.name LIKE ? ESCAPE '\'))"#)
                args += Array(repeating: "%" + esc + "%", count: 3)
            }
            if let before {
                if pinnedFirst {
                    conditions.append("(p.pinned < ? OR (p.pinned = ? AND (p.created_at < ? OR (p.created_at = ? AND p.id < ?))))")
                    let pin = before.pinned ? 1 : 0
                    args += [pin, pin, before.createdAt, before.createdAt, before.id]
                } else {
                    conditions.append("(p.created_at < ? OR (p.created_at = ? AND p.id < ?))")
                    args += [before.createdAt, before.createdAt, before.id]
                }
            }
            args.append(limit + 1)
            let order = pinnedFirst ? "p.pinned DESC, p.created_at DESC, p.id DESC" : "p.created_at DESC, p.id DESC"
            var posts = try db.query("SELECT \(Store.postCols) FROM posts p WHERE \(conditions.joined(separator: " AND ")) ORDER BY \(order) LIMIT ?", args: args, map: Store.readPost)
            let hasMore = posts.count > limit
            if hasMore { posts.removeLast() }
            try fill(&posts)
            return FeedPage(posts: posts, hasMore: hasMore)
        }
    }

    /// A post's conversation, oldest first: the post that started it and
    /// every reply under it. Keep deleted ancestors so the view can group
    /// surviving replies before hiding deleted comments.
    public func thread(_ id: String) throws -> [Post] {
        try locked {
            let root = try threadRoot(id)
            var posts = try db.query("""
            SELECT \(Store.postCols) FROM posts p WHERE p.purged_at IS NULL AND p.id IN (WITH RECURSIVE t(id) AS (
                SELECT ? UNION SELECT c.id FROM posts c JOIN t ON c.reply_to = t.id WHERE c.purged_at IS NULL) SELECT id FROM t)
            ORDER BY p.created_at, p.id
            """, root, map: Store.readPost)
            try fill(&posts)
            return posts
        }
    }

    public func post(_ id: String) throws -> Post? {
        try locked {
            var posts = try db.query("SELECT \(Store.postCols) FROM posts p WHERE p.id = ? AND p.purged_at IS NULL", id, map: Store.readPost)
            try fill(&posts)
            return posts.first
        }
    }

    /// An attachment of a post that isn't deleted.
    public func attachment(_ id: String) throws -> Attachment? {
        try locked {
            try db.one("SELECT id, kind, name, mime, size, file, text, width, height FROM attachments WHERE id = ? AND deleted_at IS NULL", id) { r in
                Attachment(id: r.string(0), kind: AttachmentKind(rawValue: r.string(1)) ?? .file, name: r.string(2), mime: r.string(3),
                           size: r.int64(4), url: r.string(5).isEmpty ? nil : files.appendingPathComponent(r.string(5)),
                           text: r.string(6), width: r.int(7), height: r.int(8))
            }
        }
    }

    func threadRoot(_ start: String) throws -> String {
        var id = start
        var seen: Set<String> = []
        while !seen.contains(id) {
            seen.insert(id)
            guard let parent = try db.one("SELECT COALESCE(reply_to, '') FROM posts WHERE id = ? AND purged_at IS NULL", id, map: { $0.string(0) }),
                  !parent.isEmpty, parent != Store.deletedRef else { break }
            id = parent
        }
        return id
    }

    /// Loads attachments, reply counts, the posts replied to and those linked.
    func fill(_ posts: inout [Post]) throws {
        try fillOwn(&posts)
        var ids: [String] = []
        for p in posts {
            if !p.replyTo.isEmpty && p.replyTo != Store.deletedRef && !ids.contains(p.replyTo) { ids.append(p.replyTo) }
            for id in Tasks.postLinks(p.body) where id != p.id && !ids.contains(id) { ids.append(id) }
        }
        guard !ids.isEmpty else { return }
        var refs = try db.query("SELECT \(Store.postCols) FROM posts p WHERE p.deleted_at IS NULL AND p.purged_at IS NULL AND p.id IN (\(placeholders(ids.count)))", args: ids, map: Store.readPost)
        try fillOwn(&refs)
        let byID = Dictionary(refs.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })
        for i in posts.indices {
            posts[i].refs = byID[posts[i].replyTo].map { [$0] } ?? []
            posts[i].links = Tasks.postLinks(posts[i].body).filter { $0 != posts[i].id }.compactMap { byID[$0] }
        }
    }

    private func fillOwn(_ posts: inout [Post]) throws {
        guard !posts.isEmpty else { return }
        let ids = posts.map(\.id)
        var at: [String: Int] = [:]
        for (i, p) in posts.enumerated() { at[p.id] = i }
        let inList = placeholders(ids.count)
        let tagRows = try db.query("""
        SELECT pt.post_id, pt.tag_id FROM post_tags pt JOIN tags t ON t.id = pt.tag_id
        WHERE pt.deleted_at IS NULL AND t.deleted_at IS NULL AND pt.post_id IN (\(inList))
        ORDER BY t.position, t.created_at, t.id
        """, args: ids) { ($0.string(0), $0.string(1)) }
        for (pid, tid) in tagRows { if let i = at[pid] { posts[i].tags.append(tid) } }
        let rows = try db.query("""
        SELECT post_id, id, kind, name, mime, size, file, text, width, height FROM attachments
        WHERE deleted_at IS NULL AND post_id IN (\(inList)) ORDER BY position
        """, args: ids) { r in
            (r.string(0), Attachment(id: r.string(1), kind: AttachmentKind(rawValue: r.string(2)) ?? .file, name: r.string(3),
                                     mime: r.string(4), size: r.int64(5),
                                     url: r.string(6).isEmpty ? nil : files.appendingPathComponent(r.string(6)),
                                     text: r.string(7), width: r.int(8), height: r.int(9)))
        }
        for (pid, a) in rows { if let i = at[pid] { posts[i].attachments.append(a) } }
        let counts = try db.query("""
        SELECT reply_to, COUNT(*) FROM posts WHERE deleted_at IS NULL AND purged_at IS NULL
        AND reply_to IN (\(inList)) GROUP BY reply_to
        """, args: ids) { ($0.string(0), $0.int(1)) }
        for (pid, n) in counts { if let i = at[pid] { posts[i].replies = n } }
    }

    // MARK: Tags

    private static func isUniqueViolation(_ error: Error) -> Bool {
        error.localizedDescription.contains("UNIQUE")
    }

    private func nextTagPos() throws -> String {
        let maxPos = try db.one("SELECT COALESCE(MAX(position), '') FROM tags WHERE deleted_at IS NULL", map: { $0.string(0) }) ?? ""
        return try TagPosition.between(maxPos, "")
    }

    private func ensureParents(name: String, icon: String, color: String, now: Int64, hlc: String) throws -> String {
        let parts = name.split(separator: "/", omittingEmptySubsequences: false).map(String.init)
        guard parts.count > 1 else { return name }
        var prefix = ""
        for part in parts.dropLast() {
            let want = prefix.isEmpty ? part : "\(prefix)/\(part)"
            if let have = try db.one("SELECT name FROM tags WHERE deleted_at IS NULL AND name = ? COLLATE NOCASE", want, map: { $0.string(0) }) {
                prefix = have
            } else {
                let pos = try nextTagPos()
                let id = ToriClock.newID("t", at: now)
                try db.run("""
                INSERT INTO tags (id, name, icon, color, position, created_at, updated_at, hlc, sync_state)
                VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1)
                """, id, want, icon, color, pos, now, now, hlc)
                prefix = want
            }
        }
        return "\(prefix)/\(parts.last!)"
    }

    func setTags(postID: String, tags: [String], now: Int64, hlc: String) throws {
        var desired = Set(tags)
        let current = try db.query("SELECT tag_id FROM post_tags WHERE post_id = ? AND deleted_at IS NULL", postID) { $0.string(0) }
        var removed: [String] = []
        for id in current {
            if !desired.contains(id) {
                removed.append(id)
            }
            desired.remove(id)
        }
        for id in removed {
            try db.run("UPDATE post_tags SET deleted_at = ?, updated_at = ?, hlc = ?, sync_state = 1 WHERE post_id = ? AND tag_id = ?",
                       now, now, hlc, postID, id)
        }
        for id in desired {
            try db.run("""
            INSERT INTO post_tags (post_id, tag_id, updated_at, hlc, sync_state)
            SELECT ?, id, ?, ?, 1 FROM tags WHERE id = ? AND deleted_at IS NULL
            ON CONFLICT(post_id, tag_id) DO UPDATE SET deleted_at = NULL, updated_at = excluded.updated_at, hlc = excluded.hlc, sync_state = 1
            """, postID, now, hlc, id)
        }
    }

    @discardableResult
    public func createTag(_ input: TagInput) throws -> Tag {
        let cleaned = try Tags.clean(input)
        let created: Tag = try write {
            let now = ToriClock.nowMs()
            let hlc = try ToriClock.next(db, device: deviceID, now: now)
            let name = try ensureParents(name: cleaned.name, icon: cleaned.icon, color: cleaned.color, now: now, hlc: hlc)
            let pos = try nextTagPos()
            let id = ToriClock.newID("t", at: now)
            do {
                try db.run("""
                INSERT INTO tags (id, name, icon, color, position, created_at, updated_at, hlc, sync_state)
                VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1)
                """, id, name, cleaned.icon, cleaned.color, pos, now, now, hlc)
            } catch where Store.isUniqueViolation(error) {
                throw ToriError("There is already a tag named “\(name)”.")
            }
            return Tag(id: id, name: name, icon: cleaned.icon, color: cleaned.color)
        }
        changed()
        return created
    }

    public func updateTag(_ id: String, _ input: TagInput) throws {
        let cleaned = try Tags.clean(input)
        try write {
            guard let old = try db.one("SELECT name FROM tags WHERE id = ? AND deleted_at IS NULL", id, map: { $0.string(0) }) else {
                throw ToriError("This tag was deleted.")
            }
            if Tags.isNested(cleaned.name, under: old) {
                throw ToriError("A tag can’t go inside itself.")
            }
            let now = ToriClock.nowMs()
            let hlc = try ToriClock.next(db, device: deviceID, now: now)
            let name = try ensureParents(name: cleaned.name, icon: cleaned.icon, color: cleaned.color, now: now, hlc: hlc)
            var nested: [(id: String, name: String)] = []
            if name != old {
                nested = try db.query("SELECT id, name FROM tags WHERE deleted_at IS NULL AND id != ? AND \(Store.nestedUnder("name", "?"))", id, old, old) {
                    ($0.string(0), $0.string(1))
                }
                for child in nested {
                    let suffix = child.name.dropFirst(old.count)
                    let renamed = name + suffix
                    if renamed.split(separator: "/", omittingEmptySubsequences: false).count > TagLimits.maxDepth {
                        throw ToriError("Tags nest \(TagLimits.maxDepth) deep at most.")
                    }
                }
            }
            do {
                try db.run("UPDATE tags SET name = ?, icon = ?, color = ?, updated_at = ?, hlc = ?, sync_state = 1 WHERE id = ?",
                           name, cleaned.icon, cleaned.color, now, hlc, id)
            } catch where Store.isUniqueViolation(error) {
                throw ToriError("There is already a tag named “\(name)”.")
            }
            for child in nested {
                let renamed = name + child.name.dropFirst(old.count)
                do {
                    try db.run("UPDATE tags SET name = ?, updated_at = ?, hlc = ?, sync_state = 1 WHERE id = ?", renamed, now, hlc, child.id)
                } catch where Store.isUniqueViolation(error) {
                    throw ToriError("There is already a tag named “\(renamed)”.")
                }
            }
        }
        changed()
    }

    public func deleteTag(_ id: String) throws {
        try write {
            let now = ToriClock.nowMs()
            let hlc = try ToriClock.next(db, device: deviceID, now: now)
            let ids = try db.query(Store.tagSubtree, id, id) { $0.string(0) }
            for tid in ids {
                try db.run("UPDATE tags SET deleted_at = ?, updated_at = ?, hlc = ?, sync_state = 1 WHERE id = ? AND deleted_at IS NULL",
                           now, now, hlc, tid)
                try db.run("UPDATE post_tags SET deleted_at = ?, updated_at = ?, hlc = ?, sync_state = 1 WHERE tag_id = ? AND deleted_at IS NULL",
                           now, now, hlc, tid)
            }
        }
        changed()
    }

    public func reorderTags(_ ids: [String]) throws {
        var updated = false
        try write {
            let current = try db.query("SELECT id, position FROM tags WHERE deleted_at IS NULL ORDER BY position, created_at, id") {
                ($0.string(0), $0.string(1))
            }
            let updates = try TagPosition.computeReorder(current: current, desiredIDs: ids)
            guard !updates.isEmpty else { return }
            let now = ToriClock.nowMs()
            let hlc = try ToriClock.next(db, device: deviceID, now: now)
            for (id, pos) in updates {
                try db.run("UPDATE tags SET position = ?, updated_at = ?, hlc = ?, sync_state = 1 WHERE id = ? AND deleted_at IS NULL",
                           pos, now, hlc, id)
            }
            updated = true
        }
        if updated { changed() }
    }

    // MARK: Writing

    static func check(title: String, body: String, attachments: Int) throws {
        if title.isEmpty {
            if body.isEmpty && attachments == 0 { throw ToriError("A post needs some text or an attachment.") }
            if body.count > Limits.body { throw ToriError("Posts are \(Limits.body) characters at most.") }
            return
        }
        if title.count > Limits.title { throw ToriError("Titles are \(Limits.title) characters at most.") }
        if body.count > Limits.articleBody { throw ToriError("Articles are \(Limits.articleBody) characters at most.") }
    }

    static func cleanTitle(_ s: String) -> String {
        s.split(whereSeparator: { $0.isWhitespace }).joined(separator: " ")
    }

    /// Writes new attachments' files and returns their rows, before the
    /// transaction that attaches them.
    private func stage(_ items: [NewAttachment], now: Int64) throws -> [(id: String, a: NewAttachment, file: String, hash: String)] {
        var out: [(String, NewAttachment, String, String)] = []
        do {
            for item in items {
                guard item.data.count <= Limits.upload else { throw ToriError("Attachments are \(Limits.upload >> 20) MB at most.") }
                let id = ToriClock.newID("a", at: now)
                if item.isText {
                    out.append((id, item, "", ""))
                    continue
                }
                let ext = (item.name as NSString).pathExtension.lowercased()
                let file = id + (ext.isEmpty ? "" : "." + ext)
                try item.data.write(to: files.appendingPathComponent(file), options: .atomic)
                out.append((id, item, file, digest(item.data)))
            }
        } catch {
            removeFiles(out.map(\.2))
            throw error
        }
        return out
    }

    private func insert(_ staged: [(id: String, a: NewAttachment, file: String, hash: String)], post: String, from position: Int, now: Int64, hlc: String) throws {
        for (offset, s) in staged.enumerated() {
            let name = (s.a.name as NSString).lastPathComponent
            try db.run("""
            INSERT INTO attachments (id, post_id, kind, name, mime, size, file, sha256, text, position, created_at, updated_at, hlc, sync_state)
            VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1)
            """, s.id, post, s.a.kind.rawValue, name.isEmpty ? "file" : name, s.a.mime, s.a.data.count, s.file, s.hash,
                       s.a.isText ? String(decoding: s.a.data, as: UTF8.self) : "", position + offset, now, now, hlc)
        }
    }

    @discardableResult
    public func create(title: String = "", body: String, replyTo: String = "", tags: [String] = [], attachments: [NewAttachment] = []) throws -> String {
        let now = ToriClock.nowMs()
        return try create(id: ToriClock.newID("p", at: now), createdAt: now, title: title, body: body, replyTo: replyTo, tags: tags, attachments: attachments)
    }

    /// Whether the library has, or had, a post with this ID.
    func knows(_ id: String) throws -> Bool {
        try locked { try db.one("SELECT 1 FROM posts WHERE id = ?", id, map: { _ in true }) ?? false }
    }

    func create(id: String, createdAt: Int64, title: String = "", body: String, replyTo: String = "", tags: [String] = [], attachments: [NewAttachment] = []) throws -> String {
        let title = Store.cleanTitle(title)
        let body = body.trimmingCharacters(in: .whitespacesAndNewlines)
        try Store.check(title: title, body: body, attachments: attachments.count)
        if !title.isEmpty && !replyTo.isEmpty { throw ToriError("An article can't be a reply.") }
        let now = ToriClock.nowMs()
        let staged = try stage(attachments, now: now)
        do {
            try write {
                if !replyTo.isEmpty {
                    guard try db.one("SELECT 1 FROM posts WHERE id = ? AND deleted_at IS NULL AND purged_at IS NULL", replyTo, map: { _ in 1 }) != nil else {
                        throw ToriError("That post was deleted.")
                    }
                }
                let hlc = try ToriClock.next(db, device: deviceID, now: now)
                try db.run("INSERT INTO posts (id, title, body, created_at, updated_at, reply_to, author, hlc, sync_state) VALUES (?, ?, ?, ?, ?, ?, '', ?, 1)",
                           id, title, body, createdAt, now, replyTo.isEmpty ? nil : replyTo, hlc)
                try setTags(postID: id, tags: tags, now: now, hlc: hlc)
                try insert(staged, post: id, from: 0, now: now, hlc: hlc)
            }
            changed()
            return id
        } catch {
            removeFiles(staged.map(\.file))
            throw error
        }
    }

    /// Replaces a post's text, keeps the attachments listed in `keep` in
    /// their order and adds new ones after them.
    public func update(_ id: String, title: String, body: String, keep: [String], add: [NewAttachment] = [], tags: [String]? = nil) throws {
        let body = body.trimmingCharacters(in: .whitespacesAndNewlines)
        let now = ToriClock.nowMs()
        let staged = try stage(add, now: now)
        do {
            try write {
                guard let was = try db.one("SELECT title FROM posts WHERE id = ? AND deleted_at IS NULL AND purged_at IS NULL", id, map: { $0.string(0) }) else {
                    throw ToriError("This post was deleted.")
                }
                var newTitle = ""
                if !was.isEmpty {
                    newTitle = Store.cleanTitle(title)
                    if newTitle.isEmpty { throw ToriError("An article needs a title.") }
                }
                let current = try db.query("SELECT id FROM attachments WHERE post_id = ? AND deleted_at IS NULL", id) { $0.string(0) }
                let kept = keep.filter(current.contains)
                try Store.check(title: newTitle, body: body, attachments: kept.count + staged.count)
                let hlc = try ToriClock.next(db, device: deviceID, now: now)
                try db.run("UPDATE posts SET title = ?, body = ?, updated_at = ?, hlc = ?, sync_state = 1 WHERE id = ?", newTitle, body, now, hlc, id)
                if let tags {
                    try setTags(postID: id, tags: tags, now: now, hlc: hlc)
                }
                for a in current where !kept.contains(a) {
                    // As on the Mac, detached files wait for cleanup.
                    try db.run("UPDATE attachments SET post_id = NULL, updated_at = ?, hlc = ?, sync_state = 1 WHERE id = ?", now, hlc, a)
                }
                for (i, a) in kept.enumerated() {
                    try db.run("UPDATE attachments SET position = ?, updated_at = ?, hlc = ? WHERE id = ?", i, now, hlc, a)
                }
                try insert(staged, post: id, from: kept.count, now: now, hlc: hlc)
            }
            changed()
        } catch {
            removeFiles(staged.map(\.file))
            throw error
        }
    }

    public func setTask(_ id: String, line: Int, done: Bool) throws {
        try write {
            guard let body = try db.one("SELECT body FROM posts WHERE id = ? AND deleted_at IS NULL AND purged_at IS NULL", id, map: { $0.string(0) }) else {
                throw ToriError("This post was deleted.")
            }
            guard let next = Tasks.setting(body, line: line, done: done) else { throw ToriError("This post changed; try again.") }
            let now = ToriClock.nowMs()
            let hlc = try ToriClock.next(db, device: deviceID, now: now)
            try db.run("UPDATE posts SET body = ?, updated_at = ?, hlc = ?, sync_state = 1 WHERE id = ?", next, now, hlc, id)
        }
        changed()
    }

    public func setFavorite(_ id: String, _ favorite: Bool) throws {
        try write {
            let now = ToriClock.nowMs()
            let hlc = try ToriClock.next(db, device: deviceID, now: now)
            try db.run("UPDATE posts SET favorite = ?, updated_at = ?, hlc = ?, sync_state = 1 WHERE id = ? AND favorite != ? AND deleted_at IS NULL AND purged_at IS NULL",
                       favorite, now, hlc, id, favorite)
        }
        changed()
    }

    /// Pins a post or article to the top of the timeline, or unpins it.
    public func setPinned(_ id: String, _ pinned: Bool) throws {
        try write {
            if pinned, let replyTo = try db.one("SELECT COALESCE(reply_to, '') FROM posts WHERE id = ? AND deleted_at IS NULL AND purged_at IS NULL", id, map: { $0.string(0) }), !replyTo.isEmpty {
                throw ToriError("Only posts and articles can be pinned.")
            }
            let now = ToriClock.nowMs()
            let hlc = try ToriClock.next(db, device: deviceID, now: now)
            try db.run("UPDATE posts SET pinned = ?, updated_at = ?, hlc = ?, sync_state = 1 WHERE id = ? AND pinned != ? AND deleted_at IS NULL AND purged_at IS NULL",
                       pinned, now, hlc, id, pinned)
        }
        changed()
    }

    /// Moves a post to the trash. Replies stay and show it was deleted.
    public func delete(_ id: String) throws {
        try delete([id])
    }

    /// Move the selection to Trash in one transaction and refresh the library once.
    public func delete(_ ids: Set<String>) throws {
        guard !ids.isEmpty else { return }
        try write {
            let now = ToriClock.nowMs()
            let hlc = try ToriClock.next(db, device: deviceID, now: now)
            for id in ids {
                try db.run("UPDATE posts SET deleted_at = ?, updated_at = ?, hlc = ?, sync_state = 1 WHERE id = ? AND deleted_at IS NULL AND purged_at IS NULL", now, now, hlc, id)
            }
        }
        changed()
    }

    public func restore(_ id: String) throws {
        try restore([id])
    }

    /// Takes posts out of the trash in one transaction.
    public func restore(_ ids: Set<String>) throws {
        guard !ids.isEmpty else { return }
        try write {
            let now = ToriClock.nowMs()
            let hlc = try ToriClock.next(db, device: deviceID, now: now)
            for id in ids {
                try db.run("UPDATE posts SET deleted_at = NULL, updated_at = ?, hlc = ?, sync_state = 1 WHERE id = ? AND deleted_at IS NOT NULL AND purged_at IS NULL", now, hlc, id)
            }
        }
        changed()
    }

    public func deleteForever(_ id: String) throws {
        try locked { try purge("deleted_at IS NOT NULL AND purged_at IS NULL AND id = ?", id) }
        changed()
    }

    public func emptyTrash() throws {
        try locked { try purge("deleted_at IS NOT NULL AND purged_at IS NULL") }
        changed()
    }

    /// Removes posts for good, leaving a purge marker that syncs.
    func purge(_ condition: String, _ args: Any?...) throws {
        var files: [String] = []
        try db.transaction {
            let ids = try db.query("SELECT id FROM posts WHERE purged_at IS NULL AND (\(condition))", args: args) { $0.string(0) }
            guard !ids.isEmpty else { return }
            let now = ToriClock.nowMs()
            let hlc = try ToriClock.next(db, device: deviceID, now: now)
            for chunk in stride(from: 0, to: ids.count, by: 500).map({ Array(ids[$0..<min($0 + 500, ids.count)]) }) {
                let inList = placeholders(chunk.count)
                files += try db.query("SELECT file FROM attachments WHERE file != '' AND deleted_at IS NULL AND post_id IN (\(inList))", args: chunk) { $0.string(0) }
                try db.run("UPDATE posts SET body = '', title = '', favorite = 0, pinned = 0, purged_at = ?, updated_at = ?, hlc = ?, sync_state = 1 WHERE id IN (\(inList))", args: [now, now, hlc] + chunk)
                try db.run("UPDATE post_tags SET deleted_at = ?, updated_at = ?, hlc = ?, sync_state = 1 WHERE deleted_at IS NULL AND post_id IN (\(inList))", args: [now, now, hlc] + chunk)
                try db.run("UPDATE attachments SET post_id = NULL, file = '', text = '', blob_state = '', deleted_at = ?, updated_at = ?, hlc = ?, sync_state = 1 WHERE deleted_at IS NULL AND post_id IN (\(inList))", args: [now, now, hlc] + chunk)
                try db.run("UPDATE posts SET reply_to = ?, updated_at = ?, hlc = ?, sync_state = 1 WHERE purged_at IS NULL AND reply_to IN (\(inList))", args: [Store.deletedRef, now, hlc] + chunk)
            }
        }
        removeFiles(files)
    }

    /// Empties trash older than 30 days and drops detached attachments, as
    /// the Mac app does when it starts.
    public func cleanup() throws {
        let now = ToriClock.nowMs()
        try locked {
            try purge("deleted_at IS NOT NULL AND purged_at IS NULL AND deleted_at < ?", now - Store.trashDays * 86_400_000)
            var files: [String] = []
            try db.transaction {
                let rows = try db.query("SELECT id, file, hlc FROM attachments WHERE post_id IS NULL AND deleted_at IS NULL AND created_at < ?", now - 86_400_000) {
                    ($0.string(0), $0.string(1), $0.string(2))
                }
                for (id, file, hlc) in rows {
                    if !file.isEmpty { files.append(file) }
                    if hlc.isEmpty {
                        try db.run("DELETE FROM attachments WHERE id = ?", id)
                    } else {
                        try db.run("UPDATE attachments SET file = '', text = '', deleted_at = ?, updated_at = ? WHERE id = ?", now, now, id)
                    }
                }
            }
            removeFiles(files)
        }
    }

    func removeFiles(_ names: [String]) {
        for name in names where !name.isEmpty {
            try? FileManager.default.removeItem(at: files.appendingPathComponent(name))
        }
    }

    /// The size on disk of the library's attachments.
    public func attachmentBytes() -> Int64 {
        let names = (try? FileManager.default.contentsOfDirectory(at: files, includingPropertiesForKeys: [.fileSizeKey])) ?? []
        return names.reduce(0) { $0 + Int64((try? $1.resourceValues(forKeys: [.fileSizeKey]).fileSize) ?? 0) }
    }
}

extension NewAttachment {
    /// The MIME type for a file name, as the Mac app guesses it.
    public static func mime(forName name: String) -> String {
        let ext = (name as NSString).pathExtension
        return UTType(filenameExtension: ext)?.preferredMIMEType ?? "application/octet-stream"
    }
}
