import { useEffect, useState } from "preact/hooks";
import { Posts, events, type FeedPage, type Post, type Query } from "./mygo";

// Keep the same row through refreshes. If it disappeared, return to the list.
export function selectionAfterLoad(id: string, next: Pick<Post, "id">[]) {
  return id && next.some((post) => post.id === id) ? id : "";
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
