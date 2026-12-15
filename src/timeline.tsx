import { useMemo } from "preact/hooks";
import { ArticleCard, readTime } from "./article";
import { Glyph, snippet } from "./composer";
import { LikeIcon, ReplyIcon } from "./icons";
import { Markdown, postLinks } from "./markdown";
import type { Post } from "./mygo";

export const POSTS_ICON = "M3 4.5h10M3 8h10M3 11.5h6";

const pad = (n: number) => String(n).padStart(2, "0");
const dayKey = (ms: number) => {
  const d = new Date(ms);
  return `${d.getFullYear()}-${d.getMonth()}-${d.getDate()}`;
};
export function dayLabel(ms: number) {
  const d = new Date(ms);
  const now = new Date();
  const start = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime();
  const that = new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
  const days = Math.round((start - that) / 86400000);
  if (days === 0) return "Today";
  if (days === 1) return "Yesterday";
  const opts: Intl.DateTimeFormatOptions = { weekday: "long", month: "short", day: "numeric" };
  if (d.getFullYear() !== now.getFullYear()) opts.year = "numeric";
  return d.toLocaleDateString(undefined, opts);
}
export const clock = (ms: number) => {
  const d = new Date(ms);
  return `${pad(d.getHours())}:${pad(d.getMinutes())}`;
};

type OpenPost = (id: string) => void;

export const cardsOf = (post: Pick<Post, "id" | "body">) => postLinks(post.body).filter((id) => id !== post.id);

// The list and the reader share the same reply and linked-post cards.
export function ReferenceCard({ post, replying, onOpen }: { post?: Post; replying?: boolean; onOpen: OpenPost }) {
  if (!post) return <div class="ref gone">{replying ? "The post this replies to was deleted" : "The linked post is gone"}</div>;
  const img = post.attachments.find((a) => a.kind === "image");
  return (
    <button class="ref" title="Open the thread" onClick={() => onOpen(post.id)}>
      <span class="ref-main">
        <span class="ref-meta">
          {replying && "Replying to · "}
          {post.author ? `@${post.author} · ` : ""}
          {post.title ? `Article · ${readTime(post.body)} · ` : ""}
          {dayLabel(post.createdAt)} · {clock(post.createdAt)}
        </span>
        <span class={"ref-text" + (post.title ? " ref-title" : "")}>{snippet(post)}</span>
      </span>
      {img && <img src={img.url} alt="" loading="lazy" />}
    </button>
  );
}

export function LinkedPosts({ post, onOpen }: { post: Post; onOpen: OpenPost }) {
  const ids = useMemo(() => cardsOf(post), [post]);
  return (
    <>
      {ids.map((id) => (
        <ReferenceCard key={id} post={post.links?.find((link) => link.id === id)} onOpen={onOpen} />
      ))}
    </>
  );
}

type TimelineProps = {
  posts: Post[];
  selected: string;
  username: string;
  onSelect: OpenPost;
  onOpen: OpenPost;
};

function Preview({ post, selected, username, onSelect, onOpen, tabbable }: Omit<TimelineProps, "posts"> & { post: Post; tabbable: boolean }) {
  const { title, author, replyTo, createdAt, favorite, replies } = post;
  const image = !title && post.attachments.find((a) => a.kind === "image" && a.url);
  const body = useMemo(() => {
    if (title) return <ArticleCard post={post} />;
    if (!post.body) return snippet(post);
    return <Markdown text={post.body} inList cards={cardsOf(post)} onOpenPost={onOpen} />;
  }, [post, onOpen]);
  return (
    <article class="preview" aria-current={selected === post.id}>
      <button
        class="preview-head"
        aria-describedby={`preview-${post.id}`}
        tabIndex={tabbable ? 0 : -1}
        onClick={(e) => {
          e.currentTarget.focus({ preventScroll: true });
          onSelect(post.id);
        }}
      >
        {replyTo ? <ReplyIcon size={13} /> : <Glyph d={POSTS_ICON} size={14} />}
        <strong>{author ? `@${author}` : replyTo ? "Reply" : username || "You"}</strong>
        {favorite && <span class="preview-heart" aria-label="Favorite"><LikeIcon filled size={12} /></span>}
        {!!replies && <span class="preview-count"><ReplyIcon size={12} />{replies}</span>}
        <time dateTime={new Date(createdAt).toISOString()}>{clock(createdAt)}</time>
      </button>
      {replyTo && <ReferenceCard post={post.ref} replying onOpen={onOpen} />}
      <div class="preview-body" id={`preview-${post.id}`}>
        <div class="preview-copy">{body}</div>
        {image && <img class="preview-image" src={image.url} alt="" loading="lazy" />}
      </div>
      <LinkedPosts post={post} onOpen={onOpen} />
    </article>
  );
}

export function Timeline({ posts, ...props }: TimelineProps) {
  const groups = useMemo(() => {
    const days = new Map<string, Post[]>();
    for (const post of posts) {
      const key = dayKey(post.createdAt);
      const group = days.get(key);
      if (group) group.push(post);
      else days.set(key, [post]);
    }
    return [...days];
  }, [posts]);

  return (
    <div onKeyDown={(e) => {
      const row = e.target as HTMLElement;
      if (!row.matches(".preview-head")) return;
      const step = e.key === "ArrowDown" ? 1 : e.key === "ArrowUp" ? -1 : 0;
      if (!step || e.metaKey || e.ctrlKey || e.altKey) return;
      e.preventDefault();
      const rows = Array.from(e.currentTarget.querySelectorAll<HTMLElement>(".preview-head"));
      const next = rows[rows.indexOf(row) + step];
      next?.closest(".preview")?.scrollIntoView({ block: "nearest" });
      next?.click();
    }}>
      {groups.map(([key, items]) => (
        <section key={key}>
          <h2 class="day">{dayLabel(items[0]!.createdAt)}</h2>
          {items.map((post) => (
            <Preview key={post.id} post={post} {...props} tabbable={(props.selected || posts[0]?.id) === post.id} />
          ))}
        </section>
      ))}
    </div>
  );
}
