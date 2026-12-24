import SwiftUI
import ToriKit

/// The Mac's activity heatmap, with days big enough to tap: picks the day,
/// week or month a feed shows.
struct DateFilterView: View {
    let days: [Date: Int]
    @Binding var range: DateRange?
    @Environment(\.dismiss) private var dismiss
    @State private var unit: DateRange.Unit
    /// The day last tapped, which a new unit is picked around.
    @State private var anchor: Date?

    private static let cell: CGFloat = 28
    private static let gap: CGFloat = 4
    /// At least this many weeks, so the heatmap fills the sheet even with few posts.
    private static let minWeeks = 26

    init(days: [Date: Int], range: Binding<DateRange?>) {
        self.days = days
        _range = range
        _unit = State(initialValue: range.wrappedValue?.unit ?? .day)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 16) {
            HStack {
                Text("Activity").font(.headline)
                Spacer()
                Button { dismiss() } label: {
                    Image(systemName: "xmark")
                        .font(.footnote.weight(.bold))
                        .foregroundStyle(.secondary)
                        .frame(width: 30, height: 30)
                        .background(.fill.tertiary, in: .circle)
                        .padding(7)
                        .contentShape(Rectangle())
                        .padding(-7)
                }
                .buttonStyle(.plain)
                .keyboardShortcut(.cancelAction)
                .accessibilityLabel("Close")
            }
            Picker("Filter by", selection: Binding(get: { unit }, set: changeUnit)) {
                Text("Day").tag(DateRange.Unit.day)
                Text("Week").tag(DateRange.Unit.week)
                Text("Month").tag(DateRange.Unit.month)
            }
            .pickerStyle(.segmented)
            heatmap
                .padding(.horizontal, -20)
            HStack {
                Text(caption)
                    .foregroundStyle(range == nil ? .secondary : .primary)
                Spacer()
                if range != nil {
                    Button("Clear") { range = nil }
                }
            }
            .font(.subheadline)
            .frame(minHeight: 24)
        }
        .padding(20)
        .frame(minWidth: 340)
        .sensoryFeedback(.selection, trigger: range)
    }

    private var heatmap: some View {
        let calendar = Calendar.current
        let now = Date()
        let busiest = days.values.max() ?? 1
        return ScrollView(.horizontal, showsIndicators: false) {
            LazyHStack(alignment: .top, spacing: Self.gap) {
                ForEach(weeks(calendar, now: now), id: \.self) { week in
                    let dates = (0..<7).compactMap { calendar.date(byAdding: .day, value: $0, to: week).map(calendar.startOfDay) }
                    VStack(spacing: Self.gap) {
                        monthName(dates, calendar)
                        ForEach(dates, id: \.self) { day in
                            if day > now {
                                Color.clear.frame(width: Self.cell, height: Self.cell)
                            } else {
                                cell(day, busiest: busiest, today: calendar.isDate(day, inSameDayAs: now))
                            }
                        }
                    }
                }
            }
            .padding(.horizontal, 20)
        }
        .defaultScrollAnchor(.trailing)
        .frame(height: 8 * Self.cell + 7 * Self.gap)
    }

    /// The month's name above the first week that starts in it; tapping it picks the month.
    @ViewBuilder
    private func monthName(_ dates: [Date], _ calendar: Calendar) -> some View {
        if let first = dates.first(where: { calendar.component(.day, from: $0) == 1 }), first <= Date() {
            Button {
                unit = .month
                pick(first)
            } label: {
                Text(first, format: .dateTime.month(.abbreviated))
                    .font(.caption2)
                    .foregroundStyle(.secondary)
                    .fixedSize()
                    .frame(width: Self.cell, height: Self.cell)
                    .contentShape(.rect)
            }
            .buttonStyle(.plain)
            .accessibilityLabel(Text(first, format: .dateTime.month(.wide).year()))
        } else {
            Color.clear.frame(width: Self.cell, height: Self.cell)
        }
    }

    private func cell(_ day: Date, busiest: Int, today: Bool) -> some View {
        let count = days[day] ?? 0
        let picked = range?.contains(day) == true
        let shape = RoundedRectangle(cornerRadius: 7)
        return Button { pick(day) } label: {
            shape
                .fill(count == 0 ? AnyShapeStyle(.fill.tertiary) : AnyShapeStyle(Color.heat.opacity(Self.strength(count, busiest))))
                .overlay {
                    if picked {
                        shape.strokeBorder(.primary.opacity(0.5), lineWidth: 1.5)
                    } else if today {
                        shape.strokeBorder(.secondary, lineWidth: 1)
                    }
                }
                .opacity(range == nil || picked ? 1 : 0.35)
                .frame(width: Self.cell, height: Self.cell)
        }
        .buttonStyle(.plain)
        .accessibilityLabel(Text(day, format: .dateTime.weekday(.wide).month(.wide).day().year()))
        .accessibilityValue(posts(count))
        .accessibilityAddTraits(picked ? .isSelected : [])
    }

    /// How dark a day is, in the Mac's four steps against the busiest day.
    private static func strength(_ count: Int, _ busiest: Int) -> Double {
        [0.3, 0.55, 0.78, 1][min(3, max(0, (count * 4 + busiest - 1) / busiest - 1))]
    }

    /// The starts of the weeks from the first post, or `minWeeks` ago, to this one.
    private func weeks(_ calendar: Calendar, now: Date) -> [Date] {
        let end = DateRange(.week, around: now, calendar: calendar).start
        var start = calendar.date(byAdding: .weekOfYear, value: 1 - Self.minWeeks, to: end) ?? end
        if let first = days.keys.min(), first < start { start = DateRange(.week, around: first, calendar: calendar).start }
        var out: [Date] = []
        var week = start
        while week <= end {
            out.append(week)
            guard let next = calendar.date(byAdding: .weekOfYear, value: 1, to: week) else { break }
            week = next
        }
        return out
    }

    private var caption: String {
        guard let range else {
            return switch unit {
            case .day: String(localized: "Tap a day to filter")
            case .week: String(localized: "Tap a week to filter")
            case .month: String(localized: "Tap a month to filter")
            }
        }
        return "\(range.label()) · \(posts(days.total(in: range)))"
    }

    private func posts(_ count: Int) -> String {
        count == 1 ? String(localized: "1 post") : String(localized: "\(count) posts")
    }

    private func pick(_ day: Date) {
        anchor = day
        let next = DateRange(unit, around: day)
        range = next == range ? nil : next
    }

    private func changeUnit(_ next: DateRange.Unit) {
        unit = next
        if let range { self.range = DateRange(next, around: anchor ?? range.start) }
    }
}

extension [Date: Int] {
    func total(in range: DateRange) -> Int {
        reduce(0) { range.contains($1.key) ? $0 + $1.value : $0 }
    }
}
