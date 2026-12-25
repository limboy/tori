import type { ComponentChildren } from "preact";
import type { Post } from "./mygo";
import { AnswerIcon, LikeIcon } from "./icons";
import { play } from "./motion";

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

export function PostList({ posts, root, children: render }: {
  posts: Post[];
  root?: string;
  children: RenderPost;
}) {
  if (!root) {
    return <>{posts.map((p) => render(p, !!p.replyTo))}</>;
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
  const days = Math.floor(minutes / 1440);
  if (days < 7) return relative.format(-days, "day");
  if (days < 30) return relative.format(-Math.floor(days / 7), "week");
  if (days < 365) return relative.format(-Math.floor(days / 30.44) || -1, "month");
  return relative.format(-Math.floor(days / 365.25) || -1, "year");
}

/** The heart that adds a post to Favorites, filled once it is there. */
export function Heart({ post, size = 15, onClick }: { post: Post; size?: number; onClick: () => void }) {
  return (
    <button
      class="act heart"
      aria-label="Favorite"
      aria-pressed={post.favorite}
      title={post.favorite ? "Remove from Favorites" : "Add to Favorites"}
      onClick={(e) => {
        const beat = post.favorite ? [1, 0.8, 1] : [1, 0.7, 1.35, 0.95, 1];
        play(e.currentTarget.querySelector("svg"), beat.map((s) => ({ transform: `scale(${s})` })), post.favorite ? 180 : 380);
        onClick();
      }}
    >
      <LikeIcon size={size} filled={post.favorite} />
    </button>
  );
}

export function CommentActions({ post, onFavorite, onReply }: { post: Post; onFavorite: () => void; onReply: () => void }) {
  return (
    <>
      <Heart post={post} onClick={onFavorite} />
      <button class="act reply" aria-label="Reply" title="Reply" onClick={onReply}>
        <AnswerIcon size={16} />
      </button>
    </>
  );
}
