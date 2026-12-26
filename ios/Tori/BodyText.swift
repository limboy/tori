import SwiftUI
import ToriKit

/// The light Markdown of a post, as the Mac shows it: paragraphs, quotes,
/// lists with tasks you can tick, code blocks, and inline bold, italic,
/// code and links. Articles also have headings, rules and placed media.
struct BodyText: View {
    let post: Post
    let blocks: [Markdown.Block]
    let preview: Bool
    @Environment(AppModel.self) private var model
    @Environment(\.searchTerms) private var searchTerms
    @Environment(\.horizontalSizeClass) private var sizeClass
    /// Whether a long post in a timeline was opened in place.
    @State private var expanded = false

    var body: some View {
        // A search shows the whole post, as a match can be anywhere in it.
        let fold = preview && !expanded && searchTerms.isEmpty ? Fold(blocks, wide: sizeClass == .regular) : nil
        VStack(alignment: .leading, spacing: 0) {
            ForEach(Array(blocks.prefix(fold?.count ?? blocks.count).enumerated()), id: \.offset) { index, block in
                view(block)
                    .lineLimit(fold?.count == index + 1 ? fold?.lines : nil)
                    .padding(.top, index == 0 ? 0 : gap(blocks[index - 1], block))
            }
            if fold != nil {
                // Not animated: the list would slide the whole row in from
                // the middle of its new height, away from what is being read.
                Button("Show More") { expanded = true }
                    .font(.subheadline.weight(.medium))
                    .buttonStyle(.plain)
                    .foregroundStyle(Color.postLink)
                    .padding(.vertical, 8)
                    .contentShape(Rectangle())
                    .padding(.vertical, -2)
            }
        }
        // An article is for reading: its words can be selected.
        .modifier(Selectable(enabled: post.isArticle && !preview))
        .font(post.isArticle ? model.postFont(offset: 2) : model.postFont())
        .lineSpacing(model.scaledSpacing(post.isArticle ? 8 : preview ? 4 : 5))
        .foregroundStyle(.primary)
        .tint(Color.postLink)
        .fixedSize(horizontal: false, vertical: true)
    }

    /// The items of a list sit closer together than paragraphs do.
    private func gap(_ above: Markdown.Block, _ below: Markdown.Block) -> CGFloat {
        if above.isItem && below.isItem { return post.isArticle ? 8 : 6 }
        return post.isArticle ? 14 : preview ? 8 : 10
    }

    /// Inline Markdown with the Mac's look for code and mentions, and the
    /// words searched for marked.
    private func inline(_ text: String) -> AttributedString {
        Markdown.inline(text, agents: model.agents).marking(searchTerms)
    }

    @ViewBuilder
    private func view(_ block: Markdown.Block) -> some View {
        switch block {
        case .paragraph(let text):
            Text(inline(text))
        case .heading(let level, let text):
            Text(inline(text))
                .font(model.postFont(offset: post.isArticle ? 2 : 0,
                                     scale: level == 1 ? 1.35 : level == 2 ? 1.15 : 1,
                                     weight: .bold))
                .accessibilityAddTraits(.isHeader)
                .padding(.top, 6)
        case .quote(let text):
            Text(inline(text))
                .foregroundStyle(Color.previewInk)
                .padding(.leading, 17)
                .overlay(alignment: .leading) { Rectangle().fill(Color.cardLine).frame(width: 3) }
        case .item(let marker, let text, let indent):
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                Text(marker)
                    .foregroundStyle(.secondary)
                    .monospacedDigit()
                Text(inline(text))
            }
            .padding(.leading, CGFloat(indent) * 16)
        case .task(let line, let done, let text, let indent):
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                Button {
                    model.perform { try model.store.setTask(post.id, line: line, done: !done) }
                } label: {
                    Image(systemName: done ? "checkmark.square.fill" : "square")
                        .imageScale(preview ? .medium : .large)
                        .contentTransition(.symbolEffect(.replace))
                        // Easier to hit, without taking more room.
                        .padding(.horizontal, 14)
                        .padding(.vertical, 6)
                        .contentShape(Rectangle())
                        .padding(.horizontal, -14)
                        .padding(.vertical, -6)
                }
                .buttonStyle(.plain)
                .disabled(post.deleted)
                .accessibilityLabel(text.isEmpty ? String(localized: "Task") : String(Markdown.inline(text).characters))
                .accessibilityValue(done ? "Done" : "Not done")
                .accessibilityAddTraits(.isToggle)
                Text(inline(text))
                    .foregroundStyle(done ? Color.secondary : Color.primary)
                    .strikethrough(done, color: .secondary)
                    // The button already says it, unless there is a link to open.
                    .accessibilityHidden(!text.contains("://"))
            }
            .padding(.leading, CGFloat(indent) * 16)
            .sensoryFeedback(.selection, trigger: done)
        case .code(let text):
            let code = Text(text).font(model.postFont(offset: post.isArticle ? 2 : 0, scale: 0.85, code: true))
            Group {
                if preview {
                    code.frame(maxWidth: .infinity, alignment: .leading)
                } else {
                    ScrollView(.horizontal, showsIndicators: false) { code }
                }
            }
            .padding(.horizontal, 14)
            .padding(.vertical, 12)
            .background(.fill.quaternary, in: .rect(cornerRadius: 10))
            .overlay(RoundedRectangle(cornerRadius: 10).strokeBorder(Color.cardLine))
        case .rule:
            Divider().padding(.vertical, 8)
        case .media(let refs, let rows):
            PlacedMedia(post: post, refs: refs, rows: rows)
        }
    }
}

private struct Selectable: ViewModifier {
    let enabled: Bool

    func body(content: Content) -> some View {
        if enabled { content.textSelection(.enabled) } else { content }
    }
}

/// Where a long post is cut in a timeline. It is worked out from the text
/// rather than measured, so a row has its height from the start and the list
/// doesn't jump.
struct Fold {
    /// How many blocks show, and how many lines of the last one.
    let count: Int
    let lines: Int

    private static let limit = 12
    /// Showing this little more isn't worth a tap.
    private static let slack = 5

    /// Nil when the post is short enough to show whole.
    init?(_ blocks: [Markdown.Block], wide: Bool) {
        let heights = blocks.map { Self.lines($0, width: wide ? 84 : 42) }
        guard heights.reduce(0, +) > Self.limit + Self.slack else { return nil }
        var left = Self.limit
        var count = 0
        for height in heights {
            count += 1
            if height >= left { break }
            left -= height
        }
        self.count = count
        lines = max(1, left)
    }

    /// About how many lines a block takes, where a Chinese character is as
    /// wide as two Latin ones.
    private static func lines(_ block: Markdown.Block, width: Int) -> Int {
        let text: String
        switch block {
        case .paragraph(let t), .heading(_, let t), .quote(let t), .item(_, let t, _), .task(_, _, let t, _), .code(let t): text = t
        case .rule, .media: return 1
        }
        return text.split(separator: "\n", omittingEmptySubsequences: false).reduce(0) { sum, line in
            let units = line.unicodeScalars.reduce(0) { $0 + ($1.value >= 0x2E80 ? 2 : 1) }
            return sum + max(1, (units + width - 1) / width)
        }
    }
}

enum Markdown {
    enum Block {
        case paragraph(String)
        case heading(Int, String)
        case quote(String)
        case item(marker: String, text: String, indent: Int)
        case task(line: Int, done: Bool, text: String, indent: Int)
        case code(String)
        case rule
        case media([ArticleText.MediaRef], rows: [Int])

        var isItem: Bool {
            switch self {
            case .item, .task: true
            default: false
            }
        }

        var mediaIDs: [String] {
            if case .media(let refs, _) = self { return refs.map(\.id) }
            return []
        }
    }

    private static func regex(_ p: String) -> NSRegularExpression { try! NSRegularExpression(pattern: p) }
    private static let task = regex(#"^(\s*)(?:[-*•]|\d+[.)])\s+\[([ xX])\](?:\s+(.*))?$"#)
    private static let bullet = regex(#"^(\s*)[-*•]\s+(.*)$"#)
    private static let numbered = regex(#"^(\s*)(\d+)[.)]\s+(.*)$"#)
    private static let heading = regex(#"^(#{1,3})\s+(.*)$"#)
    private static let rule = regex(#"^([-*_])(\s*\1){2,}$"#)

    private static func match(_ re: NSRegularExpression, _ s: String) -> [String]? {
        let ns = s as NSString
        guard let m = re.firstMatch(in: s, range: NSRange(location: 0, length: ns.length)) else { return nil }
        return (0..<m.numberOfRanges).map { m.range(at: $0).location == NSNotFound ? "" : ns.substring(with: m.range(at: $0)) }
    }

    static func blocks(_ body: String, article: Bool, cards: Set<String>) -> [Block] {
        var out: [Block] = []
        var paragraph: [String] = []
        func flush() {
            if !paragraph.isEmpty { out.append(.paragraph(paragraph.joined(separator: "\n"))) }
            paragraph = []
        }
        let lines = body.components(separatedBy: "\n")
        var i = 0
        while i < lines.count {
            let line = lines[i]
            let trimmed = line.trimmingCharacters(in: .whitespaces)
            if trimmed.hasPrefix("```") {
                flush()
                var code: [String] = []
                i += 1
                while i < lines.count && !lines[i].trimmingCharacters(in: .whitespaces).hasPrefix("```") {
                    code.append(lines[i])
                    i += 1
                }
                out.append(.code(code.joined(separator: "\n")))
                i += 1
                continue
            }
            defer { i += 1 }
            if trimmed.isEmpty { flush(); continue }
            // Keep source line numbers for task edits when a card replaces a link.
            if trimmed.hasPrefix("tori://post/"), cards.contains(String(trimmed.dropFirst("tori://post/".count))) {
                flush()
                continue
            }
            if article {
                if let rows = ArticleText.setOpen(trimmed) {
                    flush()
                    var refs: [ArticleText.MediaRef] = []
                    i += 1
                    while i < lines.count && lines[i].trimmingCharacters(in: .whitespaces).range(of: #"^:::\s*$"#, options: .regularExpression) == nil {
                        if let ref = ArticleText.mediaRef(lines[i], inSet: true) { refs.append(ref) }
                        i += 1
                    }
                    if !refs.isEmpty { out.append(.media(refs, rows: rows)) }
                    continue
                }
                if let ref = ArticleText.mediaRef(trimmed, inSet: false) {
                    flush()
                    out.append(.media([ref], rows: []))
                    continue
                }
                if let m = match(heading, trimmed) {
                    flush()
                    out.append(.heading(m[1].count, m[2]))
                    continue
                }
                if match(rule, trimmed) != nil {
                    flush()
                    out.append(.rule)
                    continue
                }
            }
            if let m = match(task, line) {
                flush()
                out.append(.task(line: i, done: m[2] != " ", text: m[3], indent: m[1].count / 2))
            } else if let m = match(bullet, line) {
                flush()
                out.append(.item(marker: "•", text: m[2], indent: m[1].count / 2))
            } else if let m = match(numbered, line) {
                flush()
                out.append(.item(marker: m[2] + ".", text: m[3], indent: m[1].count / 2))
            } else if trimmed.hasPrefix(">") {
                flush()
                let text = String(trimmed.dropFirst()).trimmingCharacters(in: .whitespaces)
                if case .quote(let previous) = out.last {
                    out[out.count - 1] = .quote(previous + "\n" + text)
                } else {
                    out.append(.quote(text))
                }
            } else {
                paragraph.append(line)
            }
        }
        flush()
        return out
    }

    private static let autolink = regex(#"(?:https?://[^\s<]+[^\s<.,;:!?)\]'"]|tori://post/p_[0-9a-zA-Z][0-9a-zA-Z_-]{0,60}[0-9a-zA-Z])"#)

    /// Inline Markdown, with bare web and post links made links. A post
    /// link reads as "Post", as a card below shows which.
    static func inline(_ text: String, agents: Set<String> = []) -> AttributedString {
        var out = (try? AttributedString(markdown: text, options: .init(interpretedSyntax: .inlineOnlyPreservingWhitespace))) ?? AttributedString(text)
        let plain = String(out.characters)
        let ns = plain as NSString
        for m in autolink.matches(in: plain, range: NSRange(location: 0, length: ns.length)).reversed() {
            guard let range = Range(m.range, in: plain) else { continue }
            let start = out.index(out.startIndex, offsetByCharacters: plain.distance(from: plain.startIndex, to: range.lowerBound))
            let end = out.index(start, offsetByCharacters: plain.distance(from: range.lowerBound, to: range.upperBound))
            // The parser already links a bare address; a link with its own words stays.
            let linked = out[start..<end].link
            guard linked == nil || linked?.absoluteString == String(plain[range]), out[start..<end].inlinePresentationIntent?.contains(.code) != true, let url = URL(string: String(plain[range])) else { continue }
            if url.scheme == "tori" {
                var label = AttributedString(String(localized: "Post"))
                label.link = url
                out.replaceSubrange(start..<end, with: label)
            } else {
                // Shorter, as on the Mac.
                var shown = String(plain[range]).replacing(/^https?:\/\/(www\.)?/, with: "")
                if shown.count > 48 { shown = shown.prefix(46) + "…" }
                var label = AttributedString(shown, attributes: out[start..<end].runs.first?.attributes ?? AttributeContainer())
                label.link = url
                out.replaceSubrange(start..<end, with: label)
            }
        }
        for run in out.runs where run.inlinePresentationIntent?.contains(.code) == true {
            out[run.range].backgroundColor = .inlineCode
        }
        guard !agents.isEmpty, text.contains("@") else { return out }
        let shown = String(out.characters)
        for m in mention.matches(in: shown, range: NSRange(shown.startIndex..., in: shown)) {
            guard let range = Range(m.range, in: shown), agents.contains(shown[range].dropFirst().lowercased()),
                  let there = out.range(of: range, in: shown) else { continue }
            guard out[there].link == nil, out[there].inlinePresentationIntent?.contains(.code) != true else { continue }
            out[there].foregroundColor = .postLink
        }
        return out
    }

    private static let mention = regex(#"(?<![\w@./\\-])@[a-zA-Z0-9][a-zA-Z0-9_-]*"#)
}

extension AttributedString {
    /// The same place as a range in this text's plain characters.
    fileprivate func range(of range: Range<String.Index>, in plain: String) -> Range<AttributedString.Index>? {
        let start = index(startIndex, offsetByCharacters: plain.distance(from: plain.startIndex, to: range.lowerBound))
        return start..<index(start, offsetByCharacters: plain.distance(from: range.lowerBound, to: range.upperBound))
    }

    /// Marks each of the words where it appears.
    func marking(_ terms: [String]) -> AttributedString {
        guard !terms.isEmpty else { return self }
        var out = self
        let plain = String(characters)
        for term in terms {
            var from = plain.startIndex
            while let found = plain.range(of: term, options: .caseInsensitive, range: from..<plain.endIndex) {
                if let there = out.range(of: found, in: plain) { out[there].backgroundColor = .searchMatch }
                from = found.upperBound
            }
        }
        return out
    }
}
