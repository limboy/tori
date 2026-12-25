import XCTest
@testable import ToriKit

func temporaryStore() throws -> Store {
    let dir = FileManager.default.temporaryDirectory.appendingPathComponent("tori-test-" + UUID().uuidString)
    return try Store(directory: dir)
}

final class ClockTests: XCTestCase {
    func testIDs() {
        let a = ToriClock.newID("p", at: 1_700_000_000_000)
        let b = ToriClock.newID("p", at: 1_700_000_000_000)
        XCTAssertEqual(a.count, 28)
        XCTAssertLessThan(a, b)
        XCTAssertTrue(ToriClock.validPostID(a))
        XCTAssertFalse(ToriClock.validPostID("p_a"))
        XCTAssertFalse(ToriClock.validPostID("x_abc"))
        // The time part is Crockford base32, as the Mac encodes it.
        XCTAssertEqual(String(ToriClock.encodeULID(0, [UInt8](repeating: 0, count: 10))), String(repeating: "0", count: 26))
        XCTAssertEqual(ToriClock.encodeULID(1, [UInt8](repeating: 0xff, count: 10)), "0000000001" + String(repeating: "z", count: 16))
    }

    func testHLC() throws {
        XCTAssertEqual(ToriClock.formatHLC(42, 10, "00112233aabbccdd"), "000000000000042-000a-00112233aabbccdd")
        let parsed = try XCTUnwrap(ToriClock.parseHLC("000000000000042-000a-dev"))
        XCTAssertEqual(parsed.ms, 42)
        XCTAssertEqual(parsed.counter, 10)
        XCTAssertNil(ToriClock.parseHLC("42-000a-dev"))

        let store = try temporaryStore()
        try store.locked {
            XCTAssertEqual(try ToriClock.next(store.db, device: "d", now: 100), "000000000000100-0000-d")
            XCTAssertEqual(try ToriClock.next(store.db, device: "d", now: 90), "000000000000100-0001-d")
            XCTAssertEqual(try ToriClock.observe(store.db, device: "d", remote: "000000000000200-0005-e", now: 150), "000000000000200-0006-d")
            XCTAssertEqual(try ToriClock.observe(store.db, device: "d", remote: "000000000000100-0009-e", now: 150), "000000000000200-0007-d")
        }
    }
}

final class TasksTests: XCTestCase {
    func testTasks() {
        let body = "Plan\n- [ ] milk\n- [x] eggs\n```\n- [ ] code\n```\n1. [ ] bread"
        XCTAssertEqual(Tasks.parse(body).map(\.line), [1, 2, 6])
        XCTAssertEqual(Tasks.openCount(body), 2)
        XCTAssertEqual(Tasks.setting(body, line: 1, done: true)?.components(separatedBy: "\n")[1], "- [x] milk")
        XCTAssertNil(Tasks.setting(body, line: 0, done: true))
    }

    func testPostLinks() {
        let body = "see tori://post/p_01abc and `tori://post/p_02abc`\n```\ntori://post/p_03abc\n```\ntori://post/p_01abc"
        XCTAssertEqual(Tasks.postLinks(body), ["p_01abc"])
    }
}

final class StoreTests: XCTestCase {
    func testSearchFindsEveryWordInAnyOrder() throws {
        let store = try temporaryStore()
        let bed = try store.create(body: "The strawberry bed. Fence goes up this weekend.")
        _ = try store.create(body: "Strawberry jam")
        let article = try store.create(title: "Strawberry notes", body: "On fences")
        XCTAssertEqual(try store.list(.activities, search: "fence strawberry").posts.map(\.id), [article, bed])
        XCTAssertEqual(try store.list(.activities, search: "“strawberry bed”").posts.map(\.id), [bed])
        XCTAssertEqual(try store.list(.activities, search: "fence jam").posts.map(\.id), [])
        XCTAssertEqual(try store.list(.activities, search: "100%").posts.map(\.id), [])
    }

    func testPostsAndViews() throws {
        let store = try temporaryStore()
        let first = try store.create(body: "hello\n- [ ] task")
        let article = try store.create(title: "  My   title ", body: "long text")
        let reply = try store.create(body: "a reply", replyTo: first)
        try store.setFavorite(article, true)

        var counts = try store.counts()
        XCTAssertEqual(counts.activities, 2)
        XCTAssertEqual(counts.posts, 1)
        XCTAssertEqual(counts.articles, 1)
        XCTAssertEqual(counts.favorites, 1)
        XCTAssertEqual(counts.tasks, 1)
        XCTAssertEqual(try store.post(article)?.title, "My title")

        let activities = try store.list(.activities)
        XCTAssertEqual(activities.posts.map(\.id), [article, first])
        XCTAssertEqual(activities.posts.last?.replies, 1)
        // Searching Activities finds replies too.
        XCTAssertEqual(try store.list(.activities, search: "reply").posts.map(\.id), [reply])
        XCTAssertEqual(try store.list(.posts, search: "reply").posts.map(\.id), [])
        XCTAssertEqual(try store.thread(reply).map(\.id), [first, reply])
        XCTAssertEqual(try store.post(reply)?.ref?.id, first)

        try store.setTask(first, line: 1, done: true)
        XCTAssertEqual(try store.counts().tasks, 0)

        try store.delete(first)
        counts = try store.counts()
        XCTAssertEqual(counts.trash, 1)
        XCTAssertEqual(try store.thread(reply).map(\.deleted), [true, false])
        try store.restore(first)
        try store.delete(first)
        try store.emptyTrash()
        XCTAssertEqual(try store.counts().trash, 0)
        XCTAssertEqual(try store.post(reply)?.replyTo, "deleted")
        XCTAssertThrowsError(try store.create(body: "   "))
    }

    func testDeleteSelection() throws {
        let store = try temporaryStore()
        let post = try store.create(body: "first")
        let reply = try store.create(body: "reply", replyTo: post)
        let article = try store.create(title: "Article", body: "second")
        let other = try store.create(body: "keep")

        try store.delete([post, article])
        XCTAssertEqual(Set(try store.list(.trash).posts.map(\.id)), [post, article])
        XCTAssertEqual(try store.list(.activities).posts.map(\.id), [other])
        XCTAssertEqual(try store.thread(reply).map(\.deleted), [true, false])

        try store.restore(article)
        XCTAssertEqual(try store.list(.articles).posts.map(\.id), [article])
        XCTAssertEqual(try store.list(.trash).posts.map(\.id), [post])

        // Undoing brings the whole selection back.
        try store.delete([post, article])
        try store.restore([post, article])
        XCTAssertEqual(try store.counts().trash, 0)
        XCTAssertEqual(Set(try store.list(.activities).posts.map(\.id)), [post, article, other])
    }

    func testPinning() throws {
        let store = try temporaryStore()
        let first = try store.create(body: "first")
        let second = try store.create(body: "second")
        let third = try store.create(body: "third")
        let fourth = try store.create(body: "fourth")
        let article = try store.create(title: "Article", body: "essay")
        let reply = try store.create(body: "reply", replyTo: first)

        try store.setPinned(second, true)
        try store.setPinned(second, true)
        try store.setPinned(fourth, true)
        try store.setPinned(article, true)
        XCTAssertThrowsError(try store.setPinned(reply, true))
        XCTAssertEqual(try store.list(.posts).posts.map(\.id), [fourth, second, third, first])
        XCTAssertEqual(try store.list(.articles).posts.map(\.id), [article])

        // Paging crosses the pinned group without gaps or duplicates.
        var seen: [String] = []
        var before: Post?
        while true {
            let page = try store.list(.posts, before: before, limit: 1)
            guard let post = page.posts.first else { break }
            seen.append(post.id)
            before = post
            if !page.hasMore { break }
        }
        XCTAssertEqual(seen, [fourth, second, third, first])

        // Editing keeps the pin.
        try store.update(second, title: "", body: "second, edited", keep: [])
        XCTAssertEqual(try store.post(second)?.pinned, true)

        // Trash hides it; restoring brings the pin back.
        try store.delete(fourth)
        XCTAssertEqual(try store.list(.posts).posts.map(\.id), [second, third, first])
        try store.restore(fourth)
        XCTAssertEqual(try store.post(fourth)?.pinned, true)

        try store.setPinned(fourth, false)
        XCTAssertEqual(try store.list(.posts).posts.map(\.id), [second, fourth, third, first])

        // A purged post forgets its pin.
        try store.delete(second)
        try store.deleteForever(second)
        let pinned = try store.locked { try store.db.one("SELECT pinned FROM posts WHERE id = ?", second, map: { $0.bool(0) }) }
        XCTAssertEqual(pinned, false)
    }

    func testAttachments() throws {
        let store = try temporaryStore()
        let image = NewAttachment(name: "Photo.JPG", mime: "image/jpeg", data: Data([1, 2, 3]))
        let id = try store.create(body: "", attachments: [image, .text("pasted")])
        let post = try XCTUnwrap(try store.post(id))
        XCTAssertEqual(post.attachments.map(\.kind), [.image, .text])
        let url = try XCTUnwrap(post.attachments[0].url)
        XCTAssertEqual(url.pathExtension, "jpg")
        XCTAssertEqual(try Data(contentsOf: url), Data([1, 2, 3]))
        XCTAssertEqual(post.attachments[1].text, "pasted")

        try store.update(id, title: "", body: "edited", keep: [post.attachments[1].id])
        XCTAssertEqual(try store.post(id)?.attachments.map(\.kind), [.text])

        try store.delete(id)
        try store.deleteForever(id)
        XCTAssertNil(try store.post(id))
    }
}

final class DateRangeTests: XCTestCase {
    private var calendar: Calendar {
        var c = Calendar(identifier: .gregorian)
        c.timeZone = TimeZone(identifier: "America/New_York")!
        c.firstWeekday = 2
        return c
    }

    private func date(_ y: Int, _ m: Int, _ d: Int, _ h: Int = 0) -> Date {
        calendar.date(from: DateComponents(year: y, month: m, day: d, hour: h))!
    }

    func testUnits() {
        let day = DateRange(.day, around: date(2026, 3, 8, 15), calendar: calendar)
        // Clocks go forward: the day is 23 hours long.
        XCTAssertEqual(day.start, date(2026, 3, 8))
        XCTAssertEqual(day.end, date(2026, 3, 9))
        let week = DateRange(.week, around: date(2026, 12, 9), calendar: calendar)
        XCTAssertEqual(week.start, date(2026, 12, 7))
        XCTAssertEqual(week.end, date(2026, 12, 14))
        let month = DateRange(.month, around: date(2026, 12, 9), calendar: calendar)
        XCTAssertEqual(month.start, date(2026, 12, 1))
        XCTAssertEqual(month.end, date(2027, 1, 1))
        XCTAssertFalse(month.contains(month.end))
    }

    func testLabels() {
        let now = date(2026, 12, 24, 12)
        func label(_ unit: DateRange.Unit, _ around: Date) -> String {
            DateRange(unit, around: around, calendar: calendar).label(now: now, calendar: calendar, locale: Locale(identifier: "en_US"))
        }
        XCTAssertEqual(label(.day, now), "Today")
        XCTAssertEqual(label(.day, date(2026, 12, 23)), "Yesterday")
        XCTAssertEqual(label(.day, date(2026, 12, 9)), "Wed, Dec 9")
        XCTAssertEqual(label(.week, date(2026, 12, 21)), "This Week")
        XCTAssertEqual(label(.week, date(2026, 12, 20)), "Last Week")
        XCTAssertTrue(label(.week, date(2026, 11, 25)).hasPrefix("Nov 23"))
        XCTAssertTrue(label(.week, date(2026, 11, 25)).hasSuffix("29"))
        XCTAssertEqual(label(.month, now), "December")
        XCTAssertEqual(label(.month, date(2025, 12, 1)), "December 2025")
    }

    func testListAndDays() throws {
        let store = try temporaryStore()
        func add(_ at: Date, _ body: String) throws -> String {
            let ms = ToriClock.ms(at)
            return try store.create(id: ToriClock.newID("p", at: ms), createdAt: ms, body: body)
        }
        let early = try add(date(2026, 12, 8, 23), "early")
        let start = try add(date(2026, 12, 9), "first moment")
        let late = try add(date(2026, 12, 9, 23), "late")
        let next = try add(date(2026, 12, 10), "next day")
        try store.setPinned(early, true)

        let day = DateRange(.day, around: date(2026, 12, 9, 12), calendar: calendar)
        XCTAssertEqual(try store.list(.activities, range: day).posts.map(\.id), [late, start])
        XCTAssertEqual(try store.list(.activities, search: "late", range: day).posts.map(\.id), [late])
        let first = try store.list(.activities, range: day, limit: 1)
        XCTAssertTrue(first.hasMore)
        XCTAssertEqual(try store.list(.activities, range: day, before: first.posts[0]).posts.map(\.id), [start])
        let week = DateRange(.week, around: day.start, calendar: calendar)
        XCTAssertEqual(try store.list(.activities, range: week).posts.map(\.id), [early, next, late, start])

        XCTAssertEqual(try store.days(.library(.activities), calendar: calendar),
                       [date(2026, 12, 8): 1, date(2026, 12, 9): 2, date(2026, 12, 10): 1])
        XCTAssertEqual(try store.days(.library(.articles), calendar: calendar), [:])
    }
}

final class ShareInboxTests: XCTestCase {
    func testMovesSharedPostsIntoTheLibraryOnce() throws {
        let store = try temporaryStore()
        let inbox = ShareInbox(directory: store.directory.appendingPathComponent("Inbox"))
        XCTAssertEqual(inbox.pending(), [])
        let file = store.directory.appendingPathComponent("source.txt")
        try Data("hello".utf8).write(to: file)
        try inbox.add(body: " https://example.com ", files: [("notes.txt", file)])
        XCTAssertThrowsError(try inbox.add(body: " ", files: []))
        XCTAssertThrowsError(try inbox.add(body: "x", files: [("gone", store.directory.appendingPathComponent("gone"))]))
        let id = try XCTUnwrap(inbox.pending().first)
        XCTAssertEqual(try FileManager.default.contentsOfDirectory(atPath: inbox.directory.path), [id])

        let copy = store.directory.appendingPathComponent("copy")
        try FileManager.default.copyItem(at: inbox.directory.appendingPathComponent(id), to: copy)
        let make = { (name: String, data: Data) in NewAttachment(name: name, mime: NewAttachment.mime(forName: name), data: data) }
        try inbox.move(id, to: store, attachment: make)
        XCTAssertEqual(inbox.pending(), [])
        let post = try XCTUnwrap(store.post(id))
        XCTAssertEqual(post.body, "https://example.com")
        XCTAssertEqual(post.attachments.map(\.name), ["notes.txt"])
        XCTAssertEqual(try post.attachments.first?.url.map { try Data(contentsOf: $0) }, Data("hello".utf8))

        // Cut short before the folder went away: it isn't added again.
        try FileManager.default.moveItem(at: copy, to: inbox.directory.appendingPathComponent(id))
        try inbox.move(id, to: store, attachment: make)
        XCTAssertEqual(inbox.pending(), [])
        XCTAssertEqual(try store.list(.activities).posts.count, 1)
    }
}
