import { expect, test } from "bun:test";
import { loadPages, refreshSelection, selectionAfterLoad, toggleSelection } from "../src/feed";
import type { Post, Query } from "../src/mygo";

const rows = (...ids: string[]) => ids.map((id) => ({ id }));

test("selecting a row, extending upward and toggling a row leaves the original selection intact", () => {
  const list = rows("pinned", "b", "c", "d");
  const first = toggleSelection(null, "c", list, false);
  const range = toggleSelection(first, "pinned", list, true);
  expect(first.ids).toEqual(new Set(["c"]));
  expect(range.ids).toEqual(new Set(["pinned", "b", "c"]));
  expect(toggleSelection(range, "b", list, false).ids).toEqual(new Set(["pinned", "c"]));
  expect(toggleSelection(first, "c", list, false).ids.size).toBe(0);
});

test("a refresh drops missing rows and a stale range anchor", () => {
  const list = rows("a", "b", "c");
  const current = { ids: new Set(["a", "gone"]), anchor: "gone" };
  const refreshed = refreshSelection(current, list);
  expect(refreshed?.ids).toEqual(new Set(["a"]));
  expect(toggleSelection(refreshed, "c", list, true).ids).toEqual(new Set(["a", "c"]));
  expect(refreshSelection(current, [])).toBeNull();
});

test("keeps the open row through refreshes and returns to the list when it goes", () => {
  const list = rows("c", "b", "a");
  expect(selectionAfterLoad("", list)).toBe("");
  expect(selectionAfterLoad("a", rows("d", "c", "b", "a"))).toBe("a");
  expect(selectionAfterLoad("b", rows("c", "a"))).toBe("");
  expect(selectionAfterLoad("b", [])).toBe("");
});

const filters = { view: "posts", search: "notes", from: 12, to: 42 };
const posts = Array.from({ length: 252 }, (_, n): Post => ({
  id: String(252 - n), createdAt: 40, body: "notes", favorite: false, pinned: false, tags: [], attachments: [], replyTo: "", replies: 0,
}));

test("refresh retains loaded rows past the service limit, keeping filters and the cursor", async () => {
  const queries: Query[] = [];
  const page = await loadPages(filters, 250, () => true, async (q) => {
    queries.push(q);
    const start = q.beforeID ? posts.findIndex((p) => p.id === q.beforeID) + 1 : 0;
    return { posts: posts.slice(start, start + q.limit), hasMore: true };
  });
  expect(queries).toEqual([
    { ...filters, beforeID: "", beforeTime: 0, beforePinned: false, limit: 200 },
    { ...filters, beforeID: "53", beforeTime: 40, beforePinned: false, limit: 50 },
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
