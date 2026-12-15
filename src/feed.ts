import { useEffect, useState } from "preact/hooks";
import { Posts, events, type FeedPage, type Post, type Query } from "./mygo";

// Keep the same row through refreshes. If it disappeared, select its
// neighbor on desktop or return to the list in a single pane.
export function selectionAfterLoad(
  id: string,
  previous: Pick<Post, "id">[],
  next: Pick<Post, "id">[],
  single: boolean,
) {
  if (id && next.some((post) => post.id === id)) return id;
  if (single || !next.length) return "";
  const index = previous.findIndex((post) => post.id === id);
  return next[index]?.id ?? (index < 0 ? next[0]!.id : next.at(-1)!.id);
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
      limit: Math.min(200, count - posts.length),
    });
    if (!current()) return;
    posts.push(...page.posts);
    if (!page.hasMore || !page.posts.length || posts.length >= count) return { ...page, posts };
  }
}

// A selection has its own request lifetime. Search and date limits only
// apply to the middle column, never to the ancestors or replies we read.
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
