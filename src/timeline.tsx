import type { ComponentChildren } from "preact";
import { useMemo } from "preact/hooks";
import { ArticleCard, readTime } from "./article";
import { PostTags } from "./tags";
import { Avatar } from "./avatar";
import { Glyph, snippet } from "./composer";
import { MoreIcon, PinIcon, ReplyIcon } from "./icons";
import { postLinks } from "./markdown";
import { Heart } from "./thread";
import type { Agent, Attachment, Post, Profile, Tag } from "./mygo";

export const POSTS_ICON = "M3 4.5h10M3 8h10M3 11.5h6";
const RESTORE_ICON = "M3 8a5 5 0 1 0 1.5-3.6M3 2.5v2.5h2.5";
const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`;

const pad = (n: number) => String(n).padStart(2, "0");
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

// The list and the reader show a post's pictures the same way: one row that
// scrolls across, with the first click opening the viewer.
export function ImageStrip({ images, onOpen }: { images: Attachment[]; onOpen: (url: string, all: string[]) => void }) {
  if (!images.length) return null;
  const urls = images.flatMap((a) => (a.url ? [a.url] : []));
  return (
    <div class={"images" + (images.length === 1 ? " one" : "")}>
      {images.map((a) => (
        <button key={a.id} onClick={() => a.url && onOpen(a.url, urls)} aria-label={`Open ${a.name}`}>
          <img src={a.url} alt={a.name} loading="lazy" />
        </button>
      ))}
    </div>
  );
}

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
        <span class={"ref-text" + (post.title ? " ref-title" : "")}><span>{snippet(post)}</span></span>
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
  tags: Map<string, Tag>;
  onTag: (id: string) => void;
  selected: string;
  checked?: Set<string>;
  onToggle?: (id: string, shift: boolean) => void;
  profile: Profile;
  agents: Map<string, Agent>;
  deleted?: boolean;
  menuId?: string;
  onMenu?: (id: string, at: HTMLElement) => void;
  onSelect: OpenPost;
  onOpen: OpenPost;
  onFavorite: (post: Post) => void;
  onReply: (post: Post) => void;
  onRestore?: (post: Post) => void;
  onDeleteForever?: (post: Post) => void;
  renderContent: (post: Post, author: string) => ComponentChildren;
  renderRuns?: (post: Post) => ComponentChildren;
  renderReply?: (post: Post) => ComponentChildren;
  /** The words searched for, which an article's card shows in context. */
  terms: string[];
};

function Preview(props: Omit<TimelineProps, "posts"> & { post: Post; tabbable: boolean }) {
  const { post, selected, profile, agents, deleted, menuId, onMenu, onSelect, onOpen, onFavorite, onReply, onRestore, onDeleteForever, renderContent, renderRuns, renderReply, terms, tabbable } = props;
  const { title, author, replyTo, createdAt, pinned } = post;
  const checked = props.checked?.has(post.id);
  const who = author || profile.username || "You";
  const avatar = author ? agents.get(author)?.avatar : profile.avatar;
  const replies = post.replyTo ? plural(post.replies, "reply", "replies") : plural(post.replies, "comment", "comments");
  const commentLabel = post.replyTo ? "Reply" : "Comment";
  return (
    <article
      class={menuId === post.id ? "preview menu-open" : "preview"}
      aria-current={selected === post.id}
      data-checked={checked}
      onClick={checked !== undefined && props.onToggle ? (e) => {
        e.currentTarget.querySelector<HTMLElement>(".preview-date")?.focus({ preventScroll: true });
        props.onToggle!(post.id, e.shiftKey);
      } : undefined}
    >
      <div class="post-head">
        {checked !== undefined && <span class="preview-check" aria-hidden="true" />}
        <Avatar agent={!!author} name={who} avatar={avatar} size={28} />
        <strong class="author">{who}</strong>
        {pinned && <span class="preview-pin" aria-label="Pinned" title="Pinned"><PinIcon size={13} /></span>}
        <a
          class="preview-date"
          href={`tori://post/${post.id}`}
          aria-pressed={checked}
          aria-describedby={`preview-${post.id}`}
          tabIndex={tabbable ? 0 : -1}
          title={new Date(createdAt).toLocaleString()}
          onClick={(e) => {
            e.preventDefault();
            e.stopPropagation();
            e.currentTarget.focus({ preventScroll: true });
            if (props.onToggle && (checked !== undefined || e.metaKey)) props.onToggle(post.id, e.shiftKey);
            else onSelect(post.id);
          }}
          onKeyDown={checked !== undefined && props.onToggle ? (e) => {
            if (e.key === " ") {
              e.preventDefault();
              props.onToggle!(post.id, e.shiftKey);
            }
          } : undefined}
        >
          <time dateTime={new Date(createdAt).toISOString()}>
            {dayLabel(createdAt)} · {clock(createdAt)}
          </time>
        </a>
      </div>
      <div class="preview-details" inert={checked !== undefined}>
        {replyTo && <ReferenceCard post={post.ref} replying onOpen={onOpen} />}
        <div class="preview-body" id={`preview-${post.id}`}>
          {title ? (
            <ArticleCard
              post={post}
              terms={terms}
              onClick={(e) => {
                e.preventDefault();
                e.stopPropagation();
                if (props.onToggle && e.metaKey) props.onToggle(post.id, e.shiftKey);
                else onSelect(post.id);
              }}
            />
          ) : renderContent(post, who)}
        </div>
        <LinkedPosts post={post} onOpen={onOpen} />
        <PostTags ids={post.tags} tags={props.tags} onTag={props.onTag} />
        <div class="meta">
          {deleted ? (
            post.replies ? (
              <span class="stat" title={replies}>
                <ReplyIcon size={15} />
                {post.replies}
              </span>
            ) : null
          ) : (
            <>
              <Heart post={post} onClick={() => onFavorite(post)} />
              <button
                type="button"
                class="act stat"
                aria-label={post.replies ? `${commentLabel} · ${replies}` : commentLabel}
                title={post.replies ? `${commentLabel} · ${replies}` : commentLabel}
                onClick={() => onReply(post)}
              >
                <ReplyIcon size={15} />
                {post.replies ? post.replies : null}
              </button>
            </>
          )}
          {deleted ? (
            <span class="acts trash-acts">
              {onRestore ? (
                <button type="button" class="act" title="Put back in the timeline" onClick={() => onRestore(post)}>
                  <Glyph d={RESTORE_ICON} />
                  Restore
                </button>
              ) : null}
              {onDeleteForever ? (
                <button type="button" class="act danger" title="Delete forever" onClick={() => onDeleteForever(post)}>
                  Delete Forever
                </button>
              ) : null}
            </span>
          ) : onMenu ? (
            <span class="acts">
              <button
                type="button"
                class="act"
                aria-label="More actions"
                title="More actions"
                aria-haspopup="menu"
                aria-expanded={menuId === post.id}
                onClick={(e) => {
                  e.stopPropagation();
                  onMenu(post.id, e.currentTarget);
                }}
              >
                <MoreIcon />
              </button>
            </span>
          ) : null}
        </div>
        {deleted ? null : renderRuns?.(post)}
        {deleted ? null : renderReply?.(post)}
      </div>
    </article>
  );
}

export function Timeline({ posts, ...props }: TimelineProps) {
  return (
    <div onKeyDown={(e) => {
      const row = e.target as HTMLElement;
      if (!row.matches(".preview-date")) return;
      const step = e.key === "ArrowDown" ? 1 : e.key === "ArrowUp" ? -1 : 0;
      if (!step || e.metaKey || e.ctrlKey || e.altKey) return;
      e.preventDefault();
      const rows = Array.from(e.currentTarget.querySelectorAll<HTMLElement>(".preview-date"));
      const next = rows[rows.indexOf(row) + step];
      // Arrows move between rows; Enter or a click opens one.
      next?.closest(".preview")?.scrollIntoView({ block: "nearest" });
      next?.focus({ preventScroll: true });
    }}>
      {posts.map((post) => (
        <Preview key={post.id} post={post} {...props} tabbable={(props.selected || posts[0]?.id) === post.id} />
      ))}
    </div>
  );
}
