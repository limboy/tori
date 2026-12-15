import { expect, test } from "bun:test";
import { loadPages, selectionAfterLoad } from "../src/feed";
import type { Post, Query } from "../src/mygo";

const rows = (...ids: string[]) => ids.map((id) => ({ id }));

test("desktop opens the newest row and preserves the selection as posts arrive", () => {
  const list = rows("b", "a");
  expect(selectionAfterLoad("", [], list, false)).toBe("b");
  expect(selectionAfterLoad("a", list, rows("c", "b", "a"), false)).toBe("a");
  expect(selectionAfterLoad("b", list, [], false)).toBe("");
});

test("removing an item selects the adjacent row, or returns to the list in one pane", () => {
  const list = rows("c", "b", "a");
  expect(selectionAfterLoad("b", list, rows("c", "a"), false)).toBe("a");
  expect(selectionAfterLoad("a", list, rows("c", "b"), false)).toBe("b");
  expect(selectionAfterLoad("", [], list, true)).toBe("");
  expect(selectionAfterLoad("b", list, list, true)).toBe("b");
  expect(selectionAfterLoad("b", list, rows("c", "a"), true)).toBe("");
});

const filters = { view: "posts", search: "notes", from: 12, to: 42 };
const posts = Array.from({ length: 252 }, (_, n): Post => ({
  id: String(252 - n), createdAt: 40, body: "notes", favorite: false, attachments: [], replyTo: "", replies: 0,
}));

test("refresh retains loaded rows past the service limit, keeping filters and the cursor", async () => {
  const queries: Query[] = [];
  const page = await loadPages(filters, 250, () => true, async (q) => {
    queries.push(q);
    const start = q.beforeID ? posts.findIndex((p) => p.id === q.beforeID) + 1 : 0;
    return { posts: posts.slice(start, start + q.limit), hasMore: true };
  });
  expect(queries).toEqual([
    { ...filters, beforeID: "", beforeTime: 0, limit: 200 },
    { ...filters, beforeID: "53", beforeTime: 40, limit: 50 },
  ]);
  expect(page?.posts).toEqual(posts.slice(0, 250));
  expect(page?.hasMore).toBe(true);
});

test("a thread includes its original post even when it is on a later page", async () => {
  const page = await loadPages({ view: "thread:252", search: "", from: 0, to: 0 }, Infinity, () => true, async (q) => ({
    posts: q.beforeID ? posts.slice(200) : posts.slice(0, 200), root: "1", hasMore: !q.beforeID,
  }));
  expect(page?.posts.at(-1)?.id).toBe(page?.root);
  expect(page?.posts).toHaveLength(252);
});

test("switching rows discards the previous request without fetching more pages", async () => {
  let calls = 0;
  const result = await loadPages(filters, Infinity, () => calls === 0, async () => {
    calls++;
    return { posts: posts.slice(0, 200), hasMore: true };
  });
  expect(result).toBeUndefined();
  expect(calls).toBe(1);
});
