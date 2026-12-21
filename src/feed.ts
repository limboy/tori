import { useEffect, useState } from "preact/hooks";
import { Posts, events, type FeedPage, type Post, type Query } from "./mygo";

// Keep the same row through refreshes. If it disappeared, return to the list.
export function selectionAfterLoad(id: string, next: Pick<Post, "id">[]) {
  return id && next.some((post) => post.id === id) ? id : "";
}

export type FeedSelection = { ids: Set<string>; anchor: string };

// Shift-click adds the range in display order, including pinned posts.
export function toggleSelection(current: FeedSelection | null, id: string, posts: Pick<Post, "id">[], shift: boolean): FeedSelection {
  const ids = new Set(current?.ids);
  if (shift && current) {
    const start = posts.findIndex((p) => p.id === current.anchor);
    const end = posts.findIndex((p) => p.id === id);
    if (start >= 0 && end >= 0) {
      for (const post of posts.slice(Math.min(start, end), Math.max(start, end) + 1)) ids.add(post.id);
      return { ids, anchor: current.anchor };
    }
  }
  if (!ids.delete(id)) ids.add(id);
  return { ids, anchor: id };
}

export function refreshSelection(current: FeedSelection | null, posts: Pick<Post, "id">[]): FeedSelection | null {
  if (!current || !posts.length) return null;
  const ids = new Set(posts.filter((p) => current.ids.has(p.id)).map((p) => p.id));
  return { ids, anchor: selectionAfterLoad(current.anchor, posts) };
}

// The service caps each page at 200. Refresh all the rows already loaded,
// or the entire conversation when the original may be on the last page.
export async function loadPages(
  filters: Pick<Query, "view" | "search" | "from" | "to">,
  count: number,
  current: () => boolean,
  list: (query: Query) => Promise<FeedPage> = Posts.list,
): Promise<FeedPage | undefined> {
  const posts: FeedPage["posts"] = [];
  while (current()) {
    const before = posts.at(-1);
    const page = await list({
      ...filters, beforeTime: before?.createdAt ?? 0, beforeID: before?.id ?? "",
      beforePinned: before?.pinned ?? false,
      limit: Math.min(200, count - posts.length),
    });
    if (!current()) return;
    posts.push(...page.posts);
    if (!page.hasMore || !page.posts.length || posts.length >= count) return { ...page, posts };
  }
}

// A selection has its own request lifetime. Search and date limits only
// apply to the list, never to the ancestors or replies we read.
export function useThread(id: string) {
  const [result, setResult] = useState<{ id: string; page?: FeedPage; error?: string }>();
  useEffect(() => {
    if (!id) return;
    let version = 0;
    const refresh = async () => {
      const request = ++version;
      try {
        const page = await loadPages({ view: `thread:${id}`, search: "", from: 0, to: 0 }, Infinity, () => request === version);
        if (request === version && page) setResult({ id, page: { ...page, posts: page.posts.reverse() } });
      } catch (error) {
        if (request === version) setResult({ id, error: String(error) });
      }
    };
    refresh();
    const off = events.toriChanged.on(refresh);
    return () => {
      version++;
      off();
    };
  }, [id]);
  return result?.id === id ? result : undefined;
}
