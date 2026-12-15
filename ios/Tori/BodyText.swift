import SwiftUI
import ToriKit

/// The light Markdown of a post, as the Mac shows it: paragraphs, quotes,
/// lists with tasks you can tick, code blocks, and inline bold, italic,
/// code and links. Articles also have headings, rules and placed media.
struct BodyText: View {
    let post: Post
    var interactive = true
    var font: Font = .body
    var article = false
    @Environment(AppModel.self) private var model

    var body: some View {
        VStack(alignment: .leading, spacing: article ? 12 : 6) {
            ForEach(Array(Markdown.blocks(post.body, article: article).enumerated()), id: \.offset) { _, block in
                view(block)
            }
        }
        .font(font)
        .fixedSize(horizontal: false, vertical: true)
    }

    @ViewBuilder
    private func view(_ block: Markdown.Block) -> some View {
        switch block {
        case .paragraph(let text):
            Text(Markdown.inline(text))
                .lineSpacing(article ? 4 : 1)
        case .heading(let level, let text):
            Text(Markdown.inline(text))
                .font(level == 1 ? .title2.bold() : level == 2 ? .title3.bold() : .headline)
                .padding(.top, 6)
        case .quote(let text):
            HStack(spacing: 10) {
                RoundedRectangle(cornerRadius: 1.5)
                    .fill(.tertiary)
                    .frame(width: 3)
                Text(Markdown.inline(text))
                    .foregroundStyle(.secondary)
            }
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
                    Image(systemName: done ? "checkmark.circle.fill" : "circle")
                        .foregroundStyle(done ? AnyShapeStyle(.tint) : AnyShapeStyle(.secondary))
                        .imageScale(.large)
                        .contentTransition(.symbolEffect(.replace))
                }
                .buttonStyle(.plain)
                .disabled(!interactive || post.deleted)
                .accessibilityLabel(done ? "Done" : "Not done")
                Text(Markdown.inline(text))
                    .foregroundStyle(done ? .secondary : .primary)
                    .strikethrough(done, color: .secondary)
            }
            .padding(.leading, CGFloat(indent) * 16)
            .sensoryFeedback(.selection, trigger: done)
        case .code(let text):
            ScrollView(.horizontal, showsIndicators: false) {
                Text(text)
                    .font(.system(.callout, design: .monospaced))
                    .padding(10)
            }
            .background(.fill.quaternary, in: .rect(cornerRadius: 8))
        case .rule:
            Divider().padding(.vertical, 6)
        case .media(let ids, let caption):
            PlacedMedia(post: post, ids: ids, caption: caption)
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
        case media([String], caption: String)
    }

    private static func regex(_ p: String) -> NSRegularExpression { try! NSRegularExpression(pattern: p) }
    private static let task = regex(#"^(\s*)(?:[-*•]|\d+[.)])\s+\[([ xX])\](?:\s+(.*))?$"#)
    private static let bullet = regex(#"^(\s*)[-*•]\s+(.*)$"#)
    private static let numbered = regex(#"^(\s*)(\d+)[.)]\s+(.*)$"#)
    private static let heading = regex(#"^(#{1,3})\s+(.*)$"#)
    private static let mediaLine = regex(#"^!\[([^\]\n]*)\]\(tori://file/(a_[0-9a-zA-Z][0-9a-zA-Z_-]{0,60}[0-9a-zA-Z])\)$"#)
    private static let bareMedia = regex(#"^tori://file/(a_[0-9a-zA-Z][0-9a-zA-Z_-]{0,60}[0-9a-zA-Z])$"#)
    private static let setOpen = regex(#"^:::\s*(gallery|collage)(?:\s+layout="[^"\n]*")?\s*$"#)

    private static func match(_ re: NSRegularExpression, _ s: String) -> [String]? {
        let ns = s as NSString
        guard let m = re.firstMatch(in: s, range: NSRange(location: 0, length: ns.length)) else { return nil }
        return (0..<m.numberOfRanges).map { m.range(at: $0).location == NSNotFound ? "" : ns.substring(with: m.range(at: $0)) }
    }

    /// The attachment a line places in an article, and its caption.
    static func mediaRef(_ line: String, inSet: Bool) -> (id: String, caption: String)? {
        var t = line.trimmingCharacters(in: .whitespaces)
        if t.hasPrefix("- ") || t.hasPrefix("* ") { t = String(t.dropFirst(2)).trimmingCharacters(in: .whitespaces) }
        if let m = match(mediaLine, t) { return (m[2], m[1].trimmingCharacters(in: .whitespaces)) }
        if inSet, let m = match(bareMedia, t) { return (m[1], "") }
        return nil
    }

    static func blocks(_ body: String, article: Bool) -> [Block] {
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
            if article {
                if match(setOpen, trimmed) != nil {
                    flush()
                    var ids: [String] = []
                    i += 1
                    while i < lines.count && lines[i].trimmingCharacters(in: .whitespaces).range(of: #"^:::\s*$"#, options: .regularExpression) == nil {
                        if let ref = mediaRef(lines[i], inSet: true) { ids.append(ref.id) }
                        i += 1
                    }
                    if !ids.isEmpty { out.append(.media(ids, caption: "")) }
                    continue
                }
                if let ref = mediaRef(trimmed, inSet: false) {
                    flush()
                    out.append(.media([ref.id], caption: ref.caption))
                    continue
                }
                if let m = match(heading, trimmed) {
                    flush()
                    out.append(.heading(m[1].count, m[2]))
                    continue
                }
                if ["---", "***", "___"].contains(trimmed) {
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
            guard out[start..<end].link == nil, let url = URL(string: String(plain[range])) else { continue }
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

enum Article {
    /// The attachments an article's text places inline.
    static func placed(_ body: String) -> [String] {
        Markdown.blocks(body, article: true).flatMap { block -> [String] in
            if case .media(let ids, _) = block { return ids }
            return []
        }
    }

    /// The start of an article's text, as plain words.
    static func excerpt(_ body: String) -> String {
        Markdown.blocks(body, article: true).compactMap { block -> String? in
            switch block {
            case .paragraph(let t), .quote(let t), .heading(_, let t): String(Markdown.inline(t).characters)
            case .item(_, let t, _), .task(_, _, let t, _): String(Markdown.inline(t).characters)
            default: nil
            }
        }
        .joined(separator: " ")
        .replacingOccurrences(of: "\n", with: " ")
    }
}
