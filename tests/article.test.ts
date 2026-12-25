import { expect, test } from "bun:test";
import { articleDraftKey, hasDraftContent, normalizeTitle, plain } from "../src/article";

test("the text a match is previewed in has no Markdown marks", () => {
  const body = "Intro with **bold** and [a link](https://example.com).\n\n> Putting them away.\n\n## Tags - later\n\n- one\n1. two\n- [ ] three\n\n---\n\n```js\nrun()\n```\n\n5 > 3 and C# stay";
  expect(plain(body)).toBe("Intro with bold and a link. Putting them away. Tags - later one two three run() 5 > 3 and C# stay");
});

test("article draft helpers normalize titles and detect content", () => {
  expect(normalizeTitle("Line one\n\nLine two")).toBe("Line one Line two");
  expect(normalizeTitle("a".repeat(250)).length).toBe(200);
  expect(articleDraftKey()).toBe("tori.article.draft");
  expect(articleDraftKey("p_123")).toBe("tori.article.edit.p_123");
  expect(hasDraftContent({ title: "  ", body: "", tags: ["t_1"] })).toBe(false);
  expect(hasDraftContent({ title: "", body: "Body", tags: [] })).toBe(true);
});
