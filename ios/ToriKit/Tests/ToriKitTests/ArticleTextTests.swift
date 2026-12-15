import XCTest
@testable import ToriKit

final class ArticleTextTests: XCTestCase {
    private func article(_ body: String) -> Post {
        Post(id: "p_01", title: "Test", author: "", body: body, createdAt: 0, favorite: false, replyTo: "", deleted: false)
    }

    func testOpeningParagraph() {
        let post = article("""
        # Heading
        > Quote
        ```
        Code
        ```
        ---
        tori://post/p_1234
        ![Caption](tori://file/a_1234)
        - [x] First **line**
        - [a link](https://example.com)

        Another paragraph
        """)
        XCTAssertEqual(ArticleText(post).excerpt, "First line a link")
        XCTAssertEqual(ArticleText(article("# Only a heading")).excerpt, "")
        XCTAssertEqual(ArticleText(article(String(repeating: "猫", count: 221))).excerpt, String(repeating: "猫", count: 219) + "…")
    }

    func testMinutesExcludePlacedMedia() {
        let body = String(repeating: "word ", count: 220) + "\n:::gallery\n![A caption](tori://file/a_12)\n:::"
        XCTAssertEqual(ArticleText(article("")).minutes, 1)
        XCTAssertEqual(ArticleText(article(body)).minutes, 1)
        XCTAssertEqual(ArticleText(article(body + "\nword")).minutes, 2)
    }

    func testCoverFollowsTextOrder() {
        var post = article("```\n![](tori://file/a_01)\n```\n:::collage\ntori://file/a_02\ntori://file/a_01\n:::")
        post.attachments = ["a_01", "a_02"].map {
            Attachment(id: $0, kind: .image, name: $0, mime: "image/png", size: 0, url: URL(fileURLWithPath: "/" + $0), text: "", width: 0, height: 0)
        }
        XCTAssertEqual(ArticleText(post).cover, post.attachments[1].url)
        post.body = "No pictures here."
        XCTAssertNil(ArticleText(post).cover)
        XCTAssertEqual(ArticleText.setOpen(":::gallery"), [])
        XCTAssertEqual(ArticleText.setOpen(#":::collage layout="2-1""#), [2, 1])
        XCTAssertEqual(ArticleText.setOpen(#":::collage layout="0""#), [1, 3])
    }
}
