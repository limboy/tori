import Foundation

/// The Mac article card's opening paragraph, reading time and cover.
/// Scan lines once, without rendering the entire article as rich text.
public struct ArticleText {
    public let excerpt: String
    public let minutes: Int
    public let cover: URL?

    public init(_ post: Post) {
        var opening: [String] = []
        var finished = false
        var words = 0
        var code = false
        var inSet = false
        var image: URL?
        for line in post.body.components(separatedBy: "\n") {
            let text = line.trimmingCharacters(in: .whitespaces)
            if text.hasPrefix("```") { code.toggle() }
            if let ref = Self.mediaRef(text, inSet: inSet) {
                if !code, image == nil {
                    image = post.attachments.first { $0.id == ref.id && $0.kind == .image }?.url
                }
                continue
            }
            if !code, Self.setOpen(text) != nil { inSet = true; continue }
            if !code, text == ":::" { inSet = false; continue }
            let range = NSRange(text.startIndex..., in: text)
            words += Self.word.numberOfMatches(in: text, range: range)
            guard !finished, !code, !text.hasPrefix("```") else { continue }
            if text.isEmpty || Self.skip.firstMatch(in: text, range: range) != nil {
                finished = !opening.isEmpty
                continue
            }
            opening.append(Self.marker.stringByReplacingMatches(in: text, range: range, withTemplate: ""))
        }
        let paragraph = opening.joined(separator: " ")
        let plain = (try? AttributedString(markdown: paragraph, options: .init(interpretedSyntax: .inlineOnlyPreservingWhitespace)))
            .map { String($0.characters) } ?? paragraph
        excerpt = plain.count > 220 ? String(plain.prefix(219)).trimmingCharacters(in: .whitespaces) + "…" : plain
        minutes = max(1, (words + 219) / 220)
        cover = image
    }

    private static func regex(_ pattern: String) -> NSRegularExpression { try! NSRegularExpression(pattern: pattern) }
    private static let word = regex(#"(?<!\S)\S*[\p{L}\p{N}]\S*"#)
    private static let skip = regex(#"^(#{1,3}\s|>|([-*_])(\s*\2){2,}$|tori://post/\S+$)"#)
    private static let marker = regex(#"^(?:[-*•]|\d+[.)])\s+(?:\[[ xX]\]\s*)?"#)
    private static let media = regex(#"^!\[([^\]\n]*)\]\(tori://file/(a_[0-9a-zA-Z][0-9a-zA-Z_-]{0,60}[0-9a-zA-Z])\)$"#)
    private static let bare = regex(#"^tori://file/(a_[0-9a-zA-Z][0-9a-zA-Z_-]{0,60}[0-9a-zA-Z])$"#)
    private static let set = regex(#"^:::\s*(gallery|collage)(?:\s+layout="([^"\n]*)")?\s*$"#)

    public struct MediaRef {
        public let id: String
        public let caption: String
    }

    public static func mediaRef(_ line: String, inSet: Bool) -> MediaRef? {
        guard line.contains("tori://file/") else { return nil }
        var text = line.trimmingCharacters(in: .whitespaces)
        if text.hasPrefix("- ") || text.hasPrefix("* ") { text = String(text.dropFirst(2)).trimmingCharacters(in: .whitespaces) }
        let ns = text as NSString
        let range = NSRange(location: 0, length: ns.length)
        if let m = media.firstMatch(in: text, range: range) {
            return MediaRef(id: ns.substring(with: m.range(at: 2)), caption: ns.substring(with: m.range(at: 1)).trimmingCharacters(in: .whitespaces))
        }
        if inSet, let m = bare.firstMatch(in: text, range: range) {
            return MediaRef(id: ns.substring(with: m.range(at: 1)), caption: "")
        }
        return nil
    }

    /// An empty row pattern means a scrolling gallery. Collages repeat
    /// the last row size, defaulting to one picture followed by threes.
    public static func setOpen(_ text: String) -> [Int]? {
        guard text.hasPrefix(":::"), let m = set.firstMatch(in: text, range: NSRange(text.startIndex..., in: text)) else { return nil }
        let ns = text as NSString
        if ns.substring(with: m.range(at: 1)) == "gallery" { return [] }
        guard m.range(at: 2).location != NSNotFound else { return [1, 3] }
        let pattern = ns.substring(with: m.range(at: 2))
        guard pattern.range(of: #"^[123](-[123])*$"#, options: .regularExpression) != nil else { return [1, 3] }
        return pattern.split(separator: "-").compactMap { Int($0) }
    }
}
