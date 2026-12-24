import SwiftUI
import ToriKit

/// A post's age, kept up to date while it is on screen. VoiceOver reads the
/// full date and time.
struct TimeLabel: View {
    let post: Post

    var body: some View {
        TimelineView(.everyMinute) { _ in
            Text(post.timeLabel)
                .monospacedDigit()
                .accessibilityLabel(post.date.formatted(date: .abbreviated, time: .shortened))
        }
    }
}

extension Library {
    var title: LocalizedStringKey {
        switch self {
        case .activities: "Activities"
        case .posts: "Posts"
        case .articles: "Articles"
        case .favorites: "Favorites"
        case .tasks: "Tasks"
        case .untagged: "Untagged"
        case .trash: "Trash"
        }
    }

    var symbol: String {
        switch self {
        case .activities: "bubble.left.and.bubble.right"
        case .posts: "text.bubble"
        case .articles: "doc.richtext"
        case .favorites: "star"
        case .tasks: "checklist"
        case .untagged: "tag"
        case .trash: "trash"
        }
    }

    var empty: (title: LocalizedStringKey, message: LocalizedStringKey) {
        switch self {
        case .activities, .posts: ("No Posts Yet", "Tap \(Image(systemName: "square.and.pencil")) to write your first post.")
        case .articles: ("No Articles", "Articles written on your Mac appear here.")
        case .favorites: ("No Favorites", "Touch and hold a post, then choose Add to Favorites.")
        case .tasks: ("No Open Tasks", "Start a line with “- [ ]” to add a task to a post.")
        case .untagged: ("No Untagged Posts", "Every post has at least one tag.")
        case .trash: ("Trash Is Empty", "Deleted posts stay here for 30 days.")
        }
    }
}

extension Post {
    var dayLabel: String {
        let parts = Calendar.current.dateComponents([.year, .month, .day], from: date)
        return String(format: "%04d/%02d/%02d", parts.year ?? 0, parts.month ?? 0, parts.day ?? 0)
    }

    /// A compact age for posts and comments: minutes and hours under a
    /// day, 1d through 7d for the week, then the date itself.
    var timeLabel: String {
        let seconds = max(0, Int(Date().timeIntervalSince(date)))
        if seconds < 60 { return String(localized: "now") }
        if seconds < 3600 { return "\(seconds / 60)m" }
        if seconds < 86400 { return "\(seconds / 3600)h" }
        let days = seconds / 86400
        if seconds <= 7 * 86400 { return "\(days)d" }
        return dayLabel
    }

    /// A line of plain text to stand for the post.
    var snippet: String {
        if isArticle { return title }
        let text = Markdown.blocks(body, article: false, cards: Set(Tasks.postLinks(body))).map { block in
            switch block {
            case .code: return "code"
            case .task(_, let done, let text, _): return (done ? "☑ " : "☐ ") + String(Markdown.inline(text).characters)
            case .paragraph(let text), .quote(let text), .item(_, let text, _): return String(Markdown.inline(text).characters)
            default: return ""
            }
        }.joined(separator: "\n")
        if !text.isEmpty { return text }
        let count = attachments.count
        if count == 0 { return body.contains("tori://post/") ? String(localized: "A link to another post") : "" }
        if attachments.allSatisfy({ $0.kind == .image }) { return count == 1 ? "Photo" : "\(count) photos" }
        if attachments.allSatisfy(\.isVideo) { return count == 1 ? "Video" : "\(count) videos" }
        return count == 1 ? attachments[0].name : "\(count) attachments"
    }
}

func byteCount(_ n: Int64) -> String {
    ByteCountFormatter.string(fromByteCount: n, countStyle: .file)
}
