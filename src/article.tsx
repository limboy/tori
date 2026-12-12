// Articles: posts with a title, for writing at length. The editor writes a
// new one, published in one go (there are no drafts), or edits one,
// saving as you type; the card shows one in a timeline.
import { useEffect, useLayoutEffect, useRef, useState } from "preact/hooks";
import { isCallError } from "mygo-runtime";
import { Posts, type Post, type Tag } from "./mygo";
import { TagMenu, Tile, composing } from "./tags";

const MAX_BODY = 100000;
const MAX_TITLE = 200;
const SAVE_AFTER = 700;

const message = (e: unknown) => (isCallError(e) || e instanceof Error ? e.message : String(e));

export const ARTICLE_ICON = "M4 2.5h5.5L12.5 5.5v8H4zM9.5 2.5v3h3M6.2 8.5h4.2M6.2 11h4.2";

const words = (s: string) => s.match(/\S+/g)?.length ?? 0;

/** Minutes to read a text, at about 220 words a minute. */
export const readTime = (body: string) => `${Math.max(1, Math.ceil(words(body) / 220))} min read`;

/** The first paragraph of an article, without Markdown marks, for its card. */
export function excerpt(body: string, max = 220) {
  let code = false;
  const para: string[] = [];
  for (const line of body.split("\n")) {
    if (line.trim().startsWith("```")) {
      code = !code;
      continue;
    }
    if (code) continue;
    const t = line.trim();
    if (!t) {
      if (para.length) break;
      continue;
    }
    // Headings, quotes, rules and links that show as cards aren't the opening.
    if (/^(#{1,3}\s|>|([-*_])(\s*\2){2,}$|tori:\/\/post\/\S+$)/.test(t)) {
      if (para.length) break;
      continue;
    }
    para.push(t.replace(/^([-*•]|\d+[.)])\s+(\[[ xX]\]\s*)?/, ""));
  }
  const text = para
    .join(" ")
    .replace(/\[([^\]]*)\]\([^)]*\)/g, "$1")
    .replace(/[*`]/g, "");
  return text.length > max ? text.slice(0, max - 1).trimEnd() + "…" : text;
}

/** An article as it shows in a timeline: open it to read it. */
export function ArticleCard({ post, onOpen }: { post: Post; onOpen: () => void }) {
  const text = excerpt(post.body);
  return (
    <button class="article-card" title="Read the article" onClick={onOpen}>
      <span class="article-kind">
        <svg width="13" height="13" viewBox="0 0 16 16" aria-hidden="true">
          <path d={ARTICLE_ICON} stroke="currentColor" stroke-width="1.5" fill="none" stroke-linejoin="round" stroke-linecap="round" />
        </svg>
        Article · {readTime(post.body)}
      </span>
      <span class="article-title">{post.title}</span>
      {text ? <span class="article-excerpt">{text}</span> : null}
    </button>
  );
}

/** What a new article holds, to bring it back after it was closed. */
export type ArticleText = { title: string; body: string; tags: string[] };

/**
 * The article editor, in place of the timeline. Without `post` it writes a
 * new article, which Publish posts and closing throws away; with it, it
 * edits that article and saves as you type.
 */
export function ArticleEditor(props: {
  tags: Tag[];
  post?: Post;
  /** What a new article starts with. */
  seed?: ArticleText;
  /** The header's class, for the sidebar's inset. */
  headClass: string;
  revealSidebar: () => void;
  onCreateTag: (name: string) => Promise<Tag>;
  onChange?: (text: ArticleText) => void;
  onPublished: (p: Post) => void;
  onSaved: (p: Post) => void;
  onClose: () => void;
}) {
  const { post, tags } = props;
  const [title, setTitle] = useState(post?.title ?? props.seed?.title ?? "");
  const [body, setBody] = useState(post?.body ?? props.seed?.body ?? "");
  const [chosen, setChosen] = useState<string[]>(post?.tags ?? props.seed?.tags ?? []);
  const [menu, setMenu] = useState(false);
  const [status, setStatus] = useState(post ? "Saved" : "");
  const [error, setError] = useState("");
  const [sending, setSending] = useState(false);
  const titleRef = useRef<HTMLInputElement>(null);
  const bodyRef = useRef<HTMLTextAreaElement>(null);
  const timer = useRef<number | undefined>(undefined);
  // The edit not saved yet, and the save under way.
  const pending = useRef(false);
  const saving = useRef<Promise<unknown> | null>(null);
  const latest = useRef({ title, body, chosen });
  latest.current = { title, body, chosen };

  const byId = new Map(tags.map((t) => [t.id, t]));
  const over = body.length > MAX_BODY || title.length > MAX_TITLE;
  const canPublish = !!title.trim() && !over && !sending;

  useEffect(() => {
    // A new article starts at its title; an article with one, at its text.
    (title ? bodyRef : titleRef).current?.focus();
  }, []);
  // Drop tags that were deleted.
  useEffect(() => setChosen((c) => c.filter((id) => tags.some((t) => t.id === id))), [tags]);

  // The text grows the page, which scrolls, rather than scrolling itself.
  useLayoutEffect(() => {
    const el = bodyRef.current;
    if (!el) return;
    el.style.height = "auto";
    el.style.height = el.scrollHeight + "px";
  }, [body]);

  const save = async () => {
    if (!post) return;
    clearTimeout(timer.current);
    pending.current = false;
    const { title, body, chosen } = latest.current;
    if (!title.trim()) {
      setStatus("");
      setError("An article needs a title");
      return;
    }
    setStatus("Saving…");
    const run = Posts.update(post.id, {
      title,
      body,
      tags: chosen,
      attachments: post.attachments.map((a) => a.id),
      replyTo: "",
    }).then(
      (p) => {
        if (!pending.current) setStatus("Saved");
        setError("");
        props.onSaved(p);
      },
      (e) => {
        setStatus("");
        setError(message(e));
      },
    );
    saving.current = run;
    await run;
  };

  // A published article saves a beat after each change.
  const changed = (next: Partial<ArticleText>) => {
    setError("");
    const text = { title: next.title ?? title, body: next.body ?? body, tags: next.tags ?? chosen };
    props.onChange?.(text);
    if (!post) return;
    pending.current = true;
    setStatus("Edited");
    clearTimeout(timer.current);
    timer.current = window.setTimeout(save, SAVE_AFTER);
  };
  // Leaving saves what is left.
  useEffect(
    () => () => {
      if (pending.current) save();
    },
    [],
  );

  const publish = async () => {
    if (!canPublish) return;
    setSending(true);
    setError("");
    try {
      const p = await Posts.create({ title, body, tags: chosen, attachments: [], replyTo: "" });
      props.onPublished(p);
    } catch (e) {
      setError(message(e));
      setSending(false);
    }
  };

  const done = async () => {
    if (pending.current) await save();
    else await saving.current;
    props.onClose();
  };

  const onKeyDown = (e: KeyboardEvent) => {
    if (composing(e)) return;
    if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) {
      e.preventDefault();
      post ? done() : publish();
    } else if (e.key === "Escape" && !menu) {
      e.preventDefault();
      post ? done() : props.onClose();
    }
  };

  const toggleTag = (id: string) => {
    const next = chosen.includes(id) ? chosen.filter((x) => x !== id) : [...chosen, id];
    setChosen(next);
    changed({ tags: next });
  };

  return (
    <>
      <header class={props.headClass}>
        <button class="icon-btn reveal" aria-label="Show sidebar" title="Show sidebar (⌘\)" onClick={props.revealSidebar}>
          <svg width="18" height="18" viewBox="0 0 18 18" aria-hidden="true">
            <rect x="2" y="3" width="14" height="12" rx="2.5" stroke="currentColor" stroke-width="1.5" fill="none" />
            <path d="M7 3v12" stroke="currentColor" stroke-width="1.5" />
          </svg>
        </button>
        <button class="ghost" title={post ? "Close (Esc)" : "Discard (Esc)"} onClick={post ? done : props.onClose}>
          {post ? "Close" : "Discard"}
        </button>
        <span class="sub">{post ? `Article · ${status}` : "New article"}</span>
        <span class="writer-actions">
          {error ? <span class="err">{error}</span> : null}
          {post ? (
            <button class="write-btn" title="Done (⌘↩)" onClick={done}>
              Done
            </button>
          ) : (
            <button class="write-btn" title="Publish (⌘↩)" disabled={!canPublish} onClick={publish}>
              Publish
            </button>
          )}
        </span>
      </header>
      <div class="feed writer" onKeyDown={onKeyDown}>
        <div class="writer-inner">
          <label for="article-title" class="sr">
            Title
          </label>
          <input
            id="article-title"
            ref={titleRef}
            class="writer-title"
            placeholder="Title"
            value={title}
            maxLength={MAX_TITLE}
            onInput={(e) => {
              setTitle(e.currentTarget.value);
              changed({ title: e.currentTarget.value });
            }}
            onKeyDown={(e) => {
              if (e.key === "Enter" && !e.metaKey && !e.ctrlKey && !composing(e)) {
                e.preventDefault();
                bodyRef.current?.focus();
              }
            }}
          />
          <div class="writer-tags">
            {chosen.map((id) => {
              const t = byId.get(id);
              if (!t) return null;
              return (
                <span key={id} class="chip">
                  <Tile tag={t} size={24} soft />
                  {t.name}
                  <button aria-label={`Remove tag ${t.name}`} onClick={() => toggleTag(id)}>
                    <svg width="9" height="9" viewBox="0 0 10 10" aria-hidden="true">
                      <path d="M2 2l6 6M8 2l-6 6" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" />
                    </svg>
                  </button>
                </span>
              );
            })}
            <span class="tag-anchor">
              <button class="tool dashed" aria-expanded={menu} onMouseDown={(e) => menu && e.stopPropagation()} onClick={() => setMenu(!menu)}>
                <svg width="13" height="13" viewBox="0 0 14 14" aria-hidden="true">
                  <path d="M5 1.5L3.5 12.5M10.5 1.5L9 12.5M1.5 4.5h11M1 9.5h11" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" />
                </svg>
                {chosen.length ? "Tag" : "Add tag"}
              </button>
              {menu ? (
                <TagMenu
                  class="below"
                  tags={tags}
                  selected={chosen}
                  onToggle={toggleTag}
                  onCreate={(name) =>
                    props.onCreateTag(name).then(
                      (t) => !chosen.includes(t.id) && toggleTag(t.id),
                      (e) => setError(message(e)),
                    )
                  }
                  onClose={() => setMenu(false)}
                />
              ) : null}
            </span>
          </div>
          <label for="article-body" class="sr">
            Article text
          </label>
          <textarea
            id="article-body"
            ref={bodyRef}
            class="writer-body"
            placeholder="Write. Enter starts a new line; ## for a heading, > for a quote, - for a list."
            value={body}
            onInput={(e) => {
              setBody(e.currentTarget.value);
              changed({ body: e.currentTarget.value });
            }}
          />
        </div>
      </div>
      <div class="writer-foot">
        <span class={over ? "err" : undefined}>
          {words(body)} {words(body) === 1 ? "word" : "words"} · {readTime(body)}
        </span>
        <span>{post ? "Changes save as you type" : "Publish (⌘↩) to post it · Discard (Esc) throws it away"}</span>
      </div>
    </>
  );
}
