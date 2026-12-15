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
    /// "Today 9:41", "Yesterday 9:41", "Monday 9:41" within a week, then
    /// the date and time.
    var timeLabel: String {
        let calendar = Calendar.current
        let time = date.formatted(date: .omitted, time: .shortened)
        if calendar.isDateInToday(date) { return String(localized: "Today \(time)") }
        if calendar.isDateInYesterday(date) { return String(localized: "Yesterday \(time)") }
        if let days = calendar.dateComponents([.day], from: calendar.startOfDay(for: date), to: calendar.startOfDay(for: .now)).day, days < 7 {
            return date.formatted(.dateTime.weekday(.wide)) + " " + time
        }
        if calendar.isDate(date, equalTo: .now, toGranularity: .year) {
            return date.formatted(.dateTime.month(.abbreviated).day().hour().minute())
        }
        return date.formatted(.dateTime.year().month(.abbreviated).day().hour().minute())
    }

    /// A line of plain text to stand for the post.
    var snippet: String {
        if isArticle { return title }
        let text = body.replacingOccurrences(of: "\n", with: " ").trimmingCharacters(in: .whitespaces)
        if !text.isEmpty { return text }
        return attachments.first.map(\.name) ?? ""
    }
}

func byteCount(_ n: Int64) -> String {
    ByteCountFormatter.string(fromByteCount: n, countStyle: .file)
}
