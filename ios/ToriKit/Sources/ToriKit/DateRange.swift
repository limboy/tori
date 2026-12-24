import Foundation

/// The day, week or month a feed is filtered to, as the Mac's heatmap picks
/// it (dates.tsx).
public struct DateRange: Hashable, Sendable {
    public enum Unit: String, CaseIterable, Identifiable, Sendable {
        case day, week, month
        public var id: String { rawValue }

        var component: Calendar.Component {
            switch self {
            case .day: .day
            case .week: .weekOfYear
            case .month: .month
            }
        }
    }

    public let unit: Unit
    /// The start of the first day.
    public let start: Date
    /// The start of the day after the last.
    public let end: Date

    /// The day, week or month `date` is in. Weeks start as the calendar's do.
    public init(_ unit: Unit, around date: Date, calendar: Calendar = .current) {
        self.unit = unit
        // Only nil for dates outside what the calendar can represent.
        let interval = calendar.dateInterval(of: unit.component, for: date) ?? DateInterval(start: date, duration: 0)
        start = interval.start
        end = interval.end
    }

    public func contains(_ date: Date) -> Bool { date >= start && date < end }

    /// "Today", "Wed, Dec 9", "This Week", "Nov 22 – 28", "December", "December 2025".
    public func label(now: Date = Date(), calendar: Calendar = .current, locale: Locale = .current) -> String {
        func before(_ component: Calendar.Component) -> Date {
            calendar.date(byAdding: component, value: -1, to: now) ?? now
        }
        let thisYear = calendar.component(.year, from: start) == calendar.component(.year, from: now)
        let style = Date.FormatStyle(locale: locale, calendar: calendar, timeZone: calendar.timeZone)
        switch unit {
        case .day:
            if contains(now) { return String(localized: "Today") }
            if contains(before(.day)) { return String(localized: "Yesterday") }
            let day = style.weekday(.abbreviated).month(.abbreviated).day()
            return start.formatted(thisYear ? day : day.year())
        case .week:
            if contains(now) { return String(localized: "This Week") }
            if contains(before(.weekOfYear)) { return String(localized: "Last Week") }
            let last = calendar.date(byAdding: .day, value: -1, to: end) ?? end
            let interval = Date.IntervalFormatStyle(locale: locale, calendar: calendar, timeZone: calendar.timeZone).month(.abbreviated).day()
            return (start..<last).formatted(thisYear ? interval : interval.year())
        case .month:
            let month = style.month(.wide)
            return start.formatted(thisYear ? month : month.year())
        }
    }
}
