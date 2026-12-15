import SwiftUI
import ToriKit

extension Library {
    var title: LocalizedStringKey {
        switch self {
        case .activities: "Activities"
        case .posts: "Posts"
        case .articles: "Articles"
        case .favorites: "Favorites"
        case .tasks: "Tasks"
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
        case .trash: "trash"
        }
    }

    var empty: (title: LocalizedStringKey, message: LocalizedStringKey) {
        switch self {
        case .activities, .posts: ("No Posts Yet", "Tap \(Image(systemName: "square.and.pencil")) to write your first post.")
        case .articles: ("No Articles", "Write long-form text with a title as an article.")
        case .favorites: ("No Favorites", "Swipe right on a post to add it to Favorites.")
        case .tasks: ("No Open Tasks", "Start a line with “- [ ]” to add a task to a post.")
        case .trash: ("Trash Is Empty", "Deleted posts stay here for 30 days.")
        }
    }
}

extension Post {
    var dayLabel: String {
        let calendar = Calendar.current
        if calendar.isDateInToday(date) { return String(localized: "Today") }
        if calendar.isDateInYesterday(date) { return String(localized: "Yesterday") }
        let style = Date.FormatStyle.dateTime.weekday(.wide).month(.abbreviated).day()
        return date.formatted(calendar.isDate(date, equalTo: .now, toGranularity: .year) ? style : style.year())
    }

    var timeLabel: String {
        let time = date.formatted(.verbatim("\(hour: .twoDigits(clock: .twentyFourHour, hourCycle: .zeroBased)):\(minute: .twoDigits)", timeZone: .current, calendar: .current))
        return dayLabel + " · " + time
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
