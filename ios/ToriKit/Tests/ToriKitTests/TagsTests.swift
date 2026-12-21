import XCTest
@testable import ToriKit

final class TagsTests: XCTestCase {
    func testStarterTagsSeedOnce() throws {
        let store = try temporaryStore()
        let tags = try store.tags()
        XCTAssertEqual(tags.map(\.id), ["t_starter_ideas", "t_starter_reading", "t_starter_questions", "t_starter_decisions"])
        XCTAssertEqual(tags.map(\.name), ["Ideas", "Reading", "Questions", "Decisions"])

        // Deleting all tags and reopening must not re-seed starter tags.
        for tag in tags { try store.deleteTag(tag.id) }
        let reopened = try Store(directory: store.directory)
        XCTAssertTrue(try reopened.tags().isEmpty)
    }

    func testNestedTagsLifecycleAndCounts() throws {
        let store = try temporaryStore()
        let books = try store.createTag(TagInput(name: " reading /  Books ", icon: "📚", color: "#3f9b5c"))
        XCTAssertEqual(books.name, "Reading/Books")
        let novels = try store.createTag(TagInput(name: "Reading/Books/Novels"))
        let film = try store.createTag(TagInput(name: "Watching/Film", icon: "🎬", color: "#c4473a"))

        let byName = Dictionary(try store.tags().map { ($0.name, $0) }, uniquingKeysWith: { a, _ in a })
        let watching = try XCTUnwrap(byName["Watching"])
        XCTAssertEqual(watching.icon, "🎬")
        XCTAssertEqual(watching.color, "#c4473a")

        for bad in ["a//b", "/a", "a/", "a/b/c/d/e/f", "a/" + String(repeating: "x", count: 41), ""] {
            XCTAssertThrowsError(try store.createTag(TagInput(name: bad)), "expected failure for \(bad)")
        }

        let reading = try XCTUnwrap(byName["Reading"])
        let pOwn = try store.create(body: "own", tags: [reading.id])
        _ = try store.create(body: "book", tags: [books.id])
        let pNovel = try store.create(body: "novel", tags: [novels.id])
        let pBoth = try store.create(body: "both", tags: [reading.id, novels.id])
        _ = try store.create(body: "film", tags: [film.id])
        _ = try store.create(body: "untagged")

        var counts = try store.counts()
        XCTAssertEqual(counts.untagged, 1)
        XCTAssertEqual(try store.list(.library(.untagged)).posts.map(\.body), ["untagged"])
        XCTAssertEqual(Set(try store.post(pBoth)?.tags ?? []), [reading.id, novels.id])

        var current = Dictionary(try store.tags().map { ($0.name, $0) }, uniquingKeysWith: { a, _ in a })
        XCTAssertEqual(current["Reading"]?.count, 4)
        XCTAssertEqual(current["Reading/Books"]?.count, 3)
        XCTAssertEqual(try store.list(.tag(books.id), search: "o").posts.count, 3)

        // Rename cascades to descendants and moves across parents.
        try store.updateTag(books.id, TagInput(name: "Reading/Shelf", icon: "📚", color: "#3f9b5c"))
        current = Dictionary(try store.tags().map { ($0.name, $0) }, uniquingKeysWith: { a, _ in a })
        XCTAssertEqual(current["Reading/Shelf/Novels"]?.id, novels.id)

        try store.updateTag(books.id, TagInput(name: "Library/Shelf", icon: "📚", color: "#3f9b5c"))
        current = Dictionary(try store.tags().map { ($0.name, $0) }, uniquingKeysWith: { a, _ in a })
        XCTAssertNotNil(current["Library"])
        XCTAssertEqual(current["Library/Shelf/Novels"]?.count, 2)
        XCTAssertEqual(current["Reading"]?.count, 2)

        XCTAssertThrowsError(try store.updateTag(books.id, TagInput(name: "Library/Shelf/Novels/Old")))
        XCTAssertThrowsError(try store.updateTag(film.id, TagInput(name: "Library/Shelf")))

        // Deleting a parent cascades to descendants while keeping posts.
        try store.deleteTag(try XCTUnwrap(current["Library"]?.id))
        counts = try store.counts()
        XCTAssertEqual(counts.all, 6)
        XCTAssertEqual(counts.untagged, 3)
        XCTAssertTrue(try store.post(pNovel)?.tags.isEmpty == true)
        XCTAssertEqual(try store.post(pOwn)?.tags, [reading.id])

        // Prefix collision check: "Watchingly" is not nested under "Watching".
        let other = try store.createTag(TagInput(name: "Watchingly"))
        _ = try store.create(body: "other", tags: [other.id])
        current = Dictionary(try store.tags().map { ($0.name, $0) }, uniquingKeysWith: { a, _ in a })
        XCTAssertEqual(current["Watching"]?.count, 1)

        // Updating a post with tags: nil leaves tags untouched; tags: [] clears them.
        try store.update(pOwn, title: "", body: "own edited", keep: [])
        XCTAssertEqual(try store.post(pOwn)?.tags, [reading.id])
        try store.update(pOwn, title: "", body: "own untagged", keep: [], tags: [])
        XCTAssertEqual(try store.post(pOwn)?.tags, [])
    }

    func testDepthRollbackAndASCIICaseFolding() throws {
        let store = try temporaryStore()
        let deep = try store.createTag(TagInput(name: "A/B/C/D/E"))
        let byName = { Dictionary((try? store.tags())?.map { ($0.name, $0) } ?? [], uniquingKeysWith: { a, _ in a }) }
        let a = try XCTUnwrap(byName()["A"])
        XCTAssertThrowsError(try store.updateTag(a.id, TagInput(name: "X/Y")))
        XCTAssertNil(byName()["X"], "failed rename must roll back auto-created parent")
        XCTAssertEqual(byName()["A/B/C/D/E"]?.id, deep.id)

        // Non-ASCII case stays distinct, matching SQLite COLLATE NOCASE.
        let cafe = try store.createTag(TagInput(name: "Café"))
        let latte = try store.createTag(TagInput(name: "CAFÉ/Latte"))
        let current = byName()
        let upperCafe = try XCTUnwrap(current["CAFÉ"])
        XCTAssertNotEqual(upperCafe.id, cafe.id)
        let p1 = try store.create(body: "espresso", tags: [cafe.id])
        let p2 = try store.create(body: "latte", tags: [latte.id])
        XCTAssertEqual(try store.list(.tag(cafe.id)).posts.map(\.id), [p1])
        XCTAssertEqual(try store.list(.tag(upperCafe.id)).posts.map(\.id), [p2])
        XCTAssertThrowsError(try store.updateTag(cafe.id, TagInput(name: "Café/Sub")))
        XCTAssertNoThrow(try store.updateTag(cafe.id, TagInput(name: "CAFÉ/Sub")))
    }

    func testTreeMatchingAndReorder() throws {
        let sample = ["Work/Ideas", "Homework", "Work", "Book club"].map {
            Tag(id: $0, name: $0, icon: "💡", color: "#55555c")
        }
        XCTAssertEqual(Tags.match(sample, query: "work").map(\.name), ["Work", "Work/Ideas", "Homework"])
        XCTAssertFalse(Tags.canCreate(sample, query: "work / ideas"))
        XCTAssertTrue(Tags.canCreate(sample, query: "Work/Other"))
        XCTAssertFalse(Tags.canCreate(sample, query: " book   CLUB "))
        XCTAssertFalse(Tags.canCreate(sample, query: "a/b/c/d/e/f"))
        XCTAssertTrue(Tags.isNested("Work/Ideas/Next", under: "work"))
        XCTAssertFalse(Tags.isNested("Worker", under: "work"))
        XCTAssertFalse(Tags.isNested("CAFÉ/Latte", under: "Café"))

        let withChildren = sample + [
            Tag(id: "Next", name: "work/Ideas/Next", icon: "💡", color: "#55555c"),
            Tag(id: "Notes", name: "Work/Notes", icon: "💡", color: "#55555c"),
        ]
        let tree = Tags.tree(withChildren)
        XCTAssertEqual(Tags.treeOrder(tree), ["Homework", "Work", "Work/Ideas", "Next", "Notes", "Book club"])
        let sibs = try XCTUnwrap(Tags.siblings(in: tree, of: "Notes"))
        XCTAssertEqual(sibs.parent, "Work")
        XCTAssertEqual(sibs.ids, ["Work/Ideas", "Notes"])
        XCTAssertEqual(sibs.index, 1)
        XCTAssertEqual(Tags.treeOrder(tree, parent: "Work", siblings: ["Notes", "Work/Ideas"]),
                       ["Homework", "Work", "Notes", "Work/Ideas", "Next", "Book club"])

        // Fractional positions & LIS reorder.
        var cur = ""
        for _ in 0..<50 {
            let next = try TagPosition.between(cur, "")
            XCTAssertTrue(TagPosition.valid(next))
            if !cur.isEmpty { XCTAssertLessThan(cur, next) }
            cur = next
        }
        var lo = "a", hi = "b"
        for i in 0..<50 {
            let mid = try TagPosition.between(lo, hi)
            XCTAssertTrue(lo < mid && mid < hi)
            if i.isMultiple(of: 2) { lo = mid } else { hi = mid }
        }
        let store = try temporaryStore()
        let list = try store.tags()
        let moved = [list[0].id, list[3].id, list[1].id, list[2].id]
        try store.reorderTags(moved)
        XCTAssertEqual(try store.tags().map(\.id), moved)
        let unchangedHLC = try store.locked { try store.db.one("SELECT hlc FROM tags WHERE id=?", list[0].id, map: { $0.string(0) }) }
        let movedHLC = try store.locked { try store.db.one("SELECT hlc FROM tags WHERE id=?", list[3].id, map: { $0.string(0) }) }
        XCTAssertEqual(unchangedHLC, Tags.starterHLC)
        XCTAssertNotEqual(movedHLC, Tags.starterHLC)
    }
}
