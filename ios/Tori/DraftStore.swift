import Foundation

/// A post or reply not sent yet, kept until it is, so leaving the composer
/// or the app doesn't lose it. Like the Mac's, a draft has no attachments.
struct DraftStore {
    struct Saved: Codable, Equatable {
        var text: String
        var tags: [String]
    }

    private let key: String

    static let newPost = DraftStore(key: "new")
    /// Each conversation has its own reply.
    static func reply(in threadID: String) -> DraftStore { DraftStore(key: "reply/" + threadID) }

    private static let defaultsKey = "drafts"

    private static var all: [String: Data] {
        UserDefaults.standard.dictionary(forKey: defaultsKey) as? [String: Data] ?? [:]
    }

    func load() -> Saved? {
        Self.all[key].flatMap { try? JSONDecoder().decode(Saved.self, from: $0) }
    }

    /// Without text there is nothing to keep.
    func save(_ text: String, tags: [String]) {
        var all = Self.all
        let empty = text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
        all[key] = empty ? nil : try? JSONEncoder().encode(Saved(text: text, tags: tags))
        UserDefaults.standard.set(all, forKey: Self.defaultsKey)
    }

    func clear() { save("", tags: []) }
}
