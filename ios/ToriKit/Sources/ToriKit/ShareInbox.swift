import Foundation

/// Where the share extension leaves what other apps share, in the folder it
/// has in common with the app, until the app adds it to the library. The
/// library itself stays in the app: iOS ends an app that is suspended while
/// it holds a lock on a database in a shared folder.
public struct ShareInbox: Sendable {
    public static let appGroup = "group.me.limboy.tori"
    /// The Darwin notification that tells an open app something was shared.
    public static let notification = "me.limboy.tori.shared"

    struct Item: Codable {
        var body: String
        var createdAt: Int64
        var files: [File]

        struct File: Codable {
            var name: String
            var file: String
        }
    }

    private static let manifest = "post.json"
    let directory: URL

    public init(directory: URL) { self.directory = directory }

    /// The inbox this build shares with its extension; nil when it isn't
    /// signed for the app group.
    public static func standard() -> ShareInbox? {
        FileManager.default.containerURL(forSecurityApplicationGroupIdentifier: appGroup)
            .map { ShareInbox(directory: $0.appendingPathComponent("Inbox", isDirectory: true)) }
    }

    /// Leaves a post for the app. Its files are copied, not read into memory:
    /// extensions get little of it.
    public func add(body: String, files: [(name: String, url: URL)]) throws {
        let body = body.trimmingCharacters(in: .whitespacesAndNewlines)
        try Store.check(title: "", body: body, attachments: files.count)
        let now = ToriClock.nowMs()
        // The post's ID, so an import that was cut short never adds it twice.
        let id = ToriClock.newID("p", at: now)
        let manager = FileManager.default
        // The app skips it until it is whole and has its final name.
        let staging = directory.appendingPathComponent("." + id, isDirectory: true)
        try manager.createDirectory(at: staging, withIntermediateDirectories: true)
        do {
            var item = Item(body: body, createdAt: now, files: [])
            for (index, file) in files.enumerated() {
                try manager.copyItem(at: file.url, to: staging.appendingPathComponent(String(index)))
                item.files.append(.init(name: file.name, file: String(index)))
            }
            try JSONEncoder().encode(item).write(to: staging.appendingPathComponent(Self.manifest))
            try manager.moveItem(at: staging, to: directory.appendingPathComponent(id, isDirectory: true))
        } catch {
            try? manager.removeItem(at: staging)
            throw error
        }
    }

    /// The IDs of the posts waiting, oldest first.
    public func pending() -> [String] {
        ((try? FileManager.default.contentsOfDirectory(atPath: directory.path)) ?? []).filter(ToriClock.validPostID).sorted()
    }

    /// Adds a waiting post to the library, dated when it was shared, and
    /// takes it out of the inbox. `attachment` makes one from a file's name
    /// and content.
    public func move(_ id: String, to store: Store, attachment: (String, Data) throws -> NewAttachment) throws {
        let folder = directory.appendingPathComponent(id, isDirectory: true)
        if try !store.knows(id) {
            let item = try JSONDecoder().decode(Item.self, from: Data(contentsOf: folder.appendingPathComponent(Self.manifest)))
            let attachments = try item.files.map { try attachment($0.name, Data(contentsOf: folder.appendingPathComponent($0.file))) }
            _ = try store.create(id: id, createdAt: item.createdAt, body: item.body, attachments: attachments)
        }
        try FileManager.default.removeItem(at: folder)
    }
}
