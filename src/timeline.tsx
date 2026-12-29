import type { ComponentChildren } from "preact";
import { useLayoutEffect, useMemo, useRef, useState } from "preact/hooks";
import { ArticleCard, readTime } from "./article";
import { PostTags } from "./tags";
import { Avatar } from "./avatar";
import { Glyph, snippet } from "./composer";
import { AnswerIcon, MoreIcon, PinIcon, ReplyIcon } from "./icons";
import { postLinks } from "./markdown";
import { learn, sized, useLearned } from "./media";
import { Heart } from "./thread";
import type { MediaItem } from "./lightbox";
import type { AgentConfig, Attachment, Post, Profile, Tag } from "./mygo";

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

/** A compact age, as on the iPhone: minutes and hours under a day, 1d through
 * 7d for the week, then the date itself. */
export function timeLabel(ms: number, now = Date.now()) {
  const seconds = Math.max(0, Math.floor((now - ms) / 1000));
  if (seconds < 60) return "now";
  if (seconds < 3600) return `${Math.floor(seconds / 60)}m`;
  if (seconds < 86400) return `${Math.floor(seconds / 3600)}h`;
  if (seconds <= 7 * 86400) return `${Math.floor(seconds / 86400)}d`;
  const d = new Date(ms);
  return `${d.getFullYear()}/${pad(d.getMonth() + 1)}/${pad(d.getDate())}`;
}

/** What a post in a timeline is headed with: its agent, or for your own
 * replies what they are, or your name. */
export function headline(post: Pick<Post, "author" | "replyTo" | "ref">, username: string) {
  if (post.author) return `@${post.author}`;
  if (post.replyTo) return post.ref && !post.ref.replyTo ? "Comment" : "Reply";
  return username || "You";
}

type OpenPost = (id: string) => void;

const clamp = (n: number, min: number, max: number) => Math.min(Math.max(n, min), max);

// The list and the reader show a post's pictures the same way: one keeps its
// own shape; several sit side by side at one height, in a row that scrolls
// across. The first click opens the viewer.
export function ImageStrip({ images, onOpen }: { images: Attachment[]; onOpen: (items: MediaItem[], at: number) => void }) {
  useLearned();
  const buttons = useRef(new Map<string, HTMLButtonElement>());
  const shown = images.filter((a) => a.url);
  if (!shown.length) return null;
  const ratio = (a: Attachment) => {
    const size = sized(a);
    return size ? size.w / size.h : 1.5;
  };
  const one = shown.length === 1;
  const height = ratio(shown[0]!) > 1 ? 192 : 256;
  const box = (a: Attachment) => {
    // A very long or wide picture is cropped, rather than shown as a sliver.
    const r = one ? clamp(ratio(a), 0.6, 3) : clamp(ratio(a), 0.5, 2);
    return one ? { width: `min(100%, ${Math.min(460, 400 * r)}px)`, aspectRatio: String(r) } : { width: `${height * r}px`, height: `${height}px` };
  };
  const openAt = (at: number) => {
    const items: MediaItem[] = shown.map((img) => ({
      kind: "image",
      url: img.url!,
      name: img.name,
      source: buttons.current.get(img.id) ?? null,
    }));
    onOpen(items, at);
  };
  return (
    <div class={"images" + (one ? " one" : "")}>
      {shown.map((a, i) => (
        <button
          key={a.id}
          ref={(el) => {
            if (el) buttons.current.set(a.id, el);
            else buttons.current.delete(a.id);
          }}
          style={box(a)}
          onClick={() => openAt(i)}
          aria-label={`Open ${a.name}`}
        >
          <img
            src={a.url}
            alt={a.name}
            loading="lazy"
            decoding="async"
            onLoad={(e) => {
              const { naturalWidth: w, naturalHeight: h } = e.currentTarget;
              if (w && h && !a.width) learn(a.id, w, h);
            }}
          />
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
          {timeLabel(post.createdAt)}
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
  /** The post just written, which slides in. */
  fresh?: string;
  onToggle?: (id: string, shift: boolean) => void;
  profile: Profile;
  agents: Map<string, AgentConfig>;
  deleted?: boolean;
  menuId?: string;
  onMenu?: (id: string, at: HTMLElement) => void;
  onSelect: OpenPost;
  onOpen: OpenPost;
  onFavorite: (post: Post) => void;
  onReply: (post: Post) => void;
  onRestore?: (post: Post) => void;
  onDeleteForever?: (post: Post) => void;
  /** Fold says how wide the column is, to cut a long post to. */
  renderContent: (post: Post, author: string, fold: "wide" | "narrow") => ComponentChildren;
  renderRuns?: (post: Post) => ComponentChildren;
  renderReply?: (post: Post) => ComponentChildren;
  /** The words searched for, which an article's card shows in context. */
  terms: string[];
};

function Preview(props: Omit<TimelineProps, "posts"> & { post: Post; tabbable: boolean; fold: "wide" | "narrow" }) {
  const { post, selected, profile, agents, deleted, menuId, onMenu, onSelect, onOpen, onFavorite, onReply, onRestore, onDeleteForever, renderContent, renderRuns, renderReply, terms, tabbable, fold } = props;
  const { title, author, replyTo, createdAt, pinned } = post;
  const checked = props.checked?.has(post.id);
  const who = author || profile.username || "You";
  const avatar = author ? agents.get(author)?.avatar : profile.avatar;
  const replies = post.replyTo ? plural(post.replies, "reply", "replies") : plural(post.replies, "comment", "comments");
  const commentLabel = post.replyTo ? "Reply" : "Comment";
  return (
    <article
      class={"preview" + (menuId === post.id ? " menu-open" : "") + (props.fresh === post.id ? " fresh" : "")}
      aria-current={selected === post.id}
      data-checked={checked}
      onClick={checked !== undefined && props.onToggle ? (e) => {
        e.currentTarget.querySelector<HTMLElement>(".preview-date")?.focus({ preventScroll: true });
        props.onToggle!(post.id, e.shiftKey);
      } : undefined}
    >
      <div class="post-head">
        {checked !== undefined && <span class="preview-check" aria-hidden="true" />}
        <Avatar agent={!!author} name={who} avatar={avatar} size={36} />
        <strong class="author">{headline(post, profile.username)}</strong>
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
            {timeLabel(createdAt)}
          </time>
        </a>
        {pinned && <span class="preview-pin" role="img" aria-label="Pinned" title="Pinned"><PinIcon size={12} /></span>}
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
          ) : renderContent(post, who, fold)}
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
              <Heart post={post} size={16} onClick={() => onFavorite(post)} />
              <button
                type="button"
                class="act stat"
                aria-label={post.replies ? `${commentLabel} · ${replies}` : commentLabel}
                title={post.replies ? `${commentLabel} · ${replies}` : commentLabel}
                onClick={() => onReply(post)}
              >
                {post.replyTo ? <AnswerIcon size={17} /> : <ReplyIcon size={16} />}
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
                <MoreIcon size={18} />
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

/** A list this wide, in CSS pixels, holds about twice a phone's text to a line. */
const WIDE = 600;

export function Timeline({ posts, ...props }: TimelineProps) {
  const list = useRef<HTMLDivElement>(null);
  const [wide, setWide] = useState(true);
  useLayoutEffect(() => {
    const el = list.current!;
    const measure = () => el.clientWidth && setWide(el.clientWidth >= WIDE);
    measure();
    const watch = new ResizeObserver(measure);
    watch.observe(el);
    return () => watch.disconnect();
  }, []);
  return (
    <div ref={list} class="rows" onKeyDown={(e) => {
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
        <Preview key={post.id} post={post} {...props} fold={wide ? "wide" : "narrow"} tabbable={(props.selected || posts[0]?.id) === post.id} />
      ))}
    </div>
  );
}
