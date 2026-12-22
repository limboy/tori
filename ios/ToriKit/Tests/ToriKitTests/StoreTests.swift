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
