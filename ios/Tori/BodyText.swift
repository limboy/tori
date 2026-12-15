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

    private static func compactPreview(_ preview: Bool) -> Bool {
        preview && UIDevice.current.userInterfaceIdiom == .pad
    }

    static func postColor(preview: Bool) -> Color {
        compactPreview(preview) ? .previewInk : .primary
    }

    static func postFont(preview: Bool, code: Bool = false) -> Font {
        let compact = compactPreview(preview)
        if code { return .system(compact ? .footnote : .callout, design: .monospaced) }
        return compact ? .subheadline : .callout
    }

    var body: some View {
        VStack(alignment: .leading, spacing: post.isArticle ? 14 : preview ? 8 : 10) {
            ForEach(Array(blocks.enumerated()), id: \.offset) { _, block in
                view(block)
            }
        }
        .font(post.isArticle ? .body : Self.postFont(preview: preview))
        .lineSpacing(post.isArticle ? 8 : preview ? 3 : 5)
        .foregroundStyle(Self.postColor(preview: preview))
        .tint(Self.compactPreview(preview) ? Color.previewInk : .blue)
        .fixedSize(horizontal: false, vertical: true)
    }

    @ViewBuilder
    private func view(_ block: Markdown.Block) -> some View {
        switch block {
        case .paragraph(let text):
            Text(Markdown.inline(text))
        case .heading(let level, let text):
            Text(Markdown.inline(text))
                .font(level == 1 ? .title2.bold() : level == 2 ? .title3.bold() : .headline)
                .accessibilityAddTraits(.isHeader)
                .padding(.top, 6)
        case .quote(let text):
            Text(Markdown.inline(text))
                .foregroundStyle(Color.previewInk)
                .padding(.leading, 17)
                .overlay(alignment: .leading) { Rectangle().fill(Color.cardLine).frame(width: 3) }
        case .item(let marker, let text, let indent):
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                Text(marker)
                    .foregroundStyle(.secondary)
                    .monospacedDigit()
                Text(Markdown.inline(text))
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
                }
                .buttonStyle(.plain)
                .disabled(post.deleted)
                .accessibilityLabel(done ? "Done" : "Not done")
                Text(Markdown.inline(text))
                    .foregroundStyle(done ? Color.secondary : Self.postColor(preview: preview))
                    .strikethrough(done, color: .secondary)
            }
            .padding(.leading, CGFloat(indent) * 16)
            .sensoryFeedback(.selection, trigger: done)
        case .code(let text):
            let code = Text(text).font(Self.postFont(preview: preview, code: true))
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
    static func inline(_ text: String) -> AttributedString {
        var out = (try? AttributedString(markdown: text, options: .init(interpretedSyntax: .inlineOnlyPreservingWhitespace))) ?? AttributedString(text)
        let plain = String(out.characters)
        let ns = plain as NSString
        for m in autolink.matches(in: plain, range: NSRange(location: 0, length: ns.length)).reversed() {
            guard let range = Range(m.range, in: plain) else { continue }
            let start = out.index(out.startIndex, offsetByCharacters: plain.distance(from: plain.startIndex, to: range.lowerBound))
            let end = out.index(start, offsetByCharacters: plain.distance(from: range.lowerBound, to: range.upperBound))
            guard out[start..<end].link == nil, out[start..<end].inlinePresentationIntent?.contains(.code) != true, let url = URL(string: String(plain[range])) else { continue }
            if url.scheme == "tori" {
                var label = AttributedString(String(localized: "Post"))
                label.link = url
                out.replaceSubrange(start..<end, with: label)
            } else {
                out[start..<end].link = url
            }
        }
        return out
    }
}
