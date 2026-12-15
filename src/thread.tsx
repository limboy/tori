import type { ComponentChildren } from "preact";
import type { Post } from "./mygo";
import { REPLY_ICON } from "./composer";

type RenderPost = (post: Post, showRef: boolean) => ComponentChildren;

/** Each top-level comment starts one flat conversation. Keep the exact
 * reply target for agent follow-ups, but give all replies the same level. */
export function commentGroups<T extends Pick<Post, "id" | "replyTo">>(posts: T[], root: string) {
  const byID = new Map(posts.map((p) => [p.id, p]));
  const groups = new Map<string, { comment: T; replies: T[]; showRef: boolean }>();
  const owner = new Map<string, T>();
  for (const post of posts) {
    if (post.id === root) continue;
    // A parent can be missing (deleted or filtered), or even dated later
    // than the reply. Cache each path so long exchanges take one pass.
    let head = post;
    const path = new Set<string>();
    while (head.replyTo !== root && !owner.has(head.id) && !path.has(head.id)) {
      path.add(head.id);
      const parent = byID.get(head.replyTo);
      if (!parent) break;
      head = parent;
    }
    const comment = owner.get(head.id) ?? head;
    for (const id of path) owner.set(id, comment);
    const group = groups.get(comment.id) ?? { comment, replies: [], showRef: !byID.has(comment.replyTo) };
    if (post !== comment) group.replies.push(post);
    groups.set(comment.id, group);
  }
  return [...groups.values()];
}

export function PostList({ posts, root, backlinks, children: render }: {
  posts: Post[];
  root?: string;
  backlinks: boolean;
  children: RenderPost;
}) {
  if (!root) {
    return <>{posts.map((p, i) => render(p, !!p.replyTo && !(backlinks && posts[i - 1]?.id === p.replyTo)))}</>;
  }

  const original = posts.find((p) => p.id === root);
  return (
    <>
      {original && render(original, !!original.replyTo)}
      {commentGroups(posts, root).map(({ comment, replies, showRef }) => (
        <div key={comment.id} class="thread-group">
          {render(comment, showRef)}
          {replies.map((p) => render(p, false))}
        </div>
      ))}
    </>
  );
}

const relative = new Intl.RelativeTimeFormat(undefined, { numeric: "auto", style: "short" });
export function timeAgo(created: number, now: number) {
  const minutes = Math.max(0, Math.floor((now - created) / 60000));
  if (!minutes) return relative.format(0, "second");
  if (minutes < 60) return relative.format(-minutes, "minute");
  if (minutes < 1440) return relative.format(-Math.floor(minutes / 60), "hour");
  return relative.format(-Math.floor(minutes / 1440), "day");
}

/** A speech bubble, for a post's comments. */
export const COMMENT_ICON = "M3.5 3.5h9a1.5 1.5 0 0 1 1.5 1.5v5.5a1.5 1.5 0 0 1-1.5 1.5H8l-3 2.5V12H3.5A1.5 1.5 0 0 1 2 10.5V5A1.5 1.5 0 0 1 3.5 3.5z";

/** The heart that adds a post to Favorites, filled once it is there. */
export function Heart({ post, size = 17, onClick }: { post: Post; size?: number; onClick: () => void }) {
  return (
    <button
      class="act heart"
      aria-label="Favorite"
      aria-pressed={post.favorite}
      title={post.favorite ? "Remove from Favorites" : "Add to Favorites"}
      onClick={onClick}
    >
      <svg width={size} height={size} viewBox="0 0 20 20" fill={post.favorite ? "currentColor" : "none"} aria-hidden="true">
        <path d="M10 17.2 3.4 10.8C-1 6.2 5.4.3 10 5.1 14.6.3 21 6.2 16.6 10.8Z" stroke="currentColor" stroke-width="1.6" stroke-linejoin="round" />
      </svg>
    </button>
  );
}

export function CommentActions({ post, onFavorite, onReply }: { post: Post; onFavorite: () => void; onReply: () => void }) {
  return (
    <>
      <Heart post={post} onClick={onFavorite} />
      <button class="act reply" aria-label="Reply" title="Reply" onClick={onReply}>
        <svg width="17" height="17" viewBox="0 0 16 16" aria-hidden="true">
          <path d={REPLY_ICON} stroke="currentColor" stroke-width="1.4" fill="none" stroke-linejoin="round" stroke-linecap="round" />
        </svg>
      </button>
    </>
  );
}
