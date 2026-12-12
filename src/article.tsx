// Articles: posts with a title, for writing at length, with pictures and
// videos placed in the text. The editor writes a new one, published in one
// go (there are no drafts), or edits one, saving as you type; the card
// shows one in a timeline.
import { useEffect, useLayoutEffect, useRef, useState } from "preact/hooks";
import { isCallError } from "mygo-runtime";
import { Files, Posts, type Attachment, type Post, type Tag } from "./mygo";
import { TagMenu, Tile, composing } from "./tags";
import { isVideo, toBase64 } from "./composer";
import { Markdown } from "./markdown";
import { FILE_REF, coverOf, insertBlock, measure, mediaRefs, prefix, uploadToken, withoutMedia, wrap, wrapSet, type Edit } from "./media";

const MAX_BODY = 100000;
const MAX_TITLE = 200;
const SAVE_AFTER = 700;

const message = (e: unknown) => (isCallError(e) || e instanceof Error ? e.message : String(e));

export const ARTICLE_ICON = "M4 2.5h5.5L12.5 5.5v8H4zM9.5 2.5v3h3M6.2 8.5h4.2M6.2 11h4.2";

// Pictures and marks such as ## or - aren't words to read.
const words = (s: string) => withoutMedia(s).match(/\S*[\p{L}\p{N}]\S*/gu)?.length ?? 0;

/** Minutes to read a text, at about 220 words a minute. */
export const readTime = (body: string) => `${Math.max(1, Math.ceil(words(body) / 220))} min read`;

/** The first paragraph of an article, without Markdown marks, for its card. */
export function excerpt(body: string, max = 220) {
  let code = false;
  const para: string[] = [];
  for (const line of withoutMedia(body).split("\n")) {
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
  const cover = coverOf(post.body, post.attachments);
  return (
    <button class={"article-card" + (cover ? " with-cover" : "")} title="Read the article" onClick={onOpen}>
      {cover ? <img class="article-cover" src={cover.url} alt="" loading="lazy" decoding="async" /> : null}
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

/** A file the editor can place: a picture, or a video the page can play. */
const isMedia = (f: File) => f.type.startsWith("image/") || isVideo({ mime: f.type, name: f.name });

const filesOf = (list: DataTransfer | null) => Array.from(list?.files ?? []).filter(isMedia);

const ICONS = {
  heading: "M3.5 3v10M10.5 3v10M3.5 8h7",
  bold: "M4.5 2.8h4a2.6 2.6 0 0 1 0 5.2h-4zM4.5 8h4.7a2.6 2.6 0 0 1 0 5.2H4.5z",
  italic: "M7 2.8h5M4 13.2h5M9.6 2.8 6.4 13.2",
  link: "M6.8 9.2a3 3 0 0 0 4.2 0l2-2a3 3 0 0 0-4.2-4.2l-.7.7M9.2 6.8a3 3 0 0 0-4.2 0l-2 2a3 3 0 0 0 4.2 4.2l.7-.7",
  quote: "M3 4.5v7M6.5 5.5h6.5M6.5 8h6.5M6.5 10.5h4",
  list: "M6 4.5h7.5M6 8h7.5M6 11.5h7.5M2.8 4.5h.01M2.8 8h.01M2.8 11.5h.01",
  code: "M5.5 4.5 2 8l3.5 3.5M10.5 4.5 14 8l-3.5 3.5",
  media: "M2.5 3.5h11v9h-11zM2.5 10.5l3-3 2.5 2.5 2-2 3.5 3.5M10.3 6.3h.01",
  gallery: "M2 4h5v8H2zM9 4h5v8H9z",
  collage: "M2.5 2.5h11v5h-11zM2.5 9.5h3v4h-3zM6.5 9.5h3v4h-3zM10.5 9.5h3v4h-3z",
};

function Tool({ icon, label, onClick, disabled }: { icon: keyof typeof ICONS; label: string; onClick: () => void; disabled?: boolean }) {
  return (
    <button class="tool-btn" title={label} aria-label={label} disabled={disabled} onMouseDown={(e) => e.preventDefault()} onClick={onClick}>
      <svg width="15" height="15" viewBox="0 0 16 16" aria-hidden="true">
        <path d={ICONS[icon]} stroke="currentColor" stroke-width="1.5" fill="none" stroke-linecap="round" stroke-linejoin="round" />
      </svg>
    </button>
  );
}

/**
 * The article editor, in place of the timeline. Without `post` it writes a
 * new article, which Publish posts and closing throws away; with it, it
 * edits that article and saves as you type.
 *
 * Pictures and videos dropped, pasted or picked go where the caret is: one
 * on a line of its own, several as a gallery. Each is added as a file, then
 * written into the text as tori://file/<id>; saving keeps on the post the
 * files the text places, and any it had that its text never placed.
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
  /** Opens a picture of the preview in the viewer, among the others. */
  onOpenImage?: (url: string, all: string[]) => void;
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
  const [preview, setPreview] = useState(false);
  const [adding, setAdding] = useState(0);
  const [dragging, setDragging] = useState(false);
  // The files the text may place: the post's, and those added here.
  const [files, setFiles] = useState(() => new Map((post?.attachments ?? []).map((a) => [a.id, a])));
  const titleRef = useRef<HTMLInputElement>(null);
  const bodyRef = useRef<HTMLTextAreaElement>(null);
  const pickRef = useRef<HTMLInputElement>(null);
  const timer = useRef<number | undefined>(undefined);
  // The edit not saved yet, and the save under way.
  const pending = useRef(false);
  const saving = useRef<Promise<unknown> | null>(null);
  const latest = useRef({ title, body, chosen });
  latest.current = { title, body, chosen };
  // The post's files its text didn't place when it opened: kept, whatever the text does.
  const loose = useRef((post?.attachments ?? []).map((a) => a.id).filter((id) => !mediaRefs(post?.body ?? "").includes(id)));
  // What to select once the text a toolbar button wrote is on the page.
  const selection = useRef<[number, number] | null>(null);
  const seq = useRef(0);
  const drags = useRef(0);

  const byId = new Map(tags.map((t) => [t.id, t]));
  const over = body.length > MAX_BODY || title.length > MAX_TITLE;
  const canPublish = !!title.trim() && !over && !sending && !adding;
  const attachments = (text: string) => [...new Set([...mediaRefs(text), ...loose.current])];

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
    const sel = selection.current;
    if (sel) {
      selection.current = null;
      el.focus();
      el.setSelectionRange(sel[0], sel[1]);
    }
  }, [body, preview]);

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
      attachments: attachments(body),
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
    const now = latest.current;
    const text = { title: next.title ?? now.title, body: next.body ?? now.body, tags: next.tags ?? now.chosen };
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

  /** Writes the text, at once for what reads it next, and saves. */
  const write = (text: string, sel?: [number, number]) => {
    latest.current = { ...latest.current, body: text };
    if (sel) selection.current = sel;
    setBody(text);
    changed({ body: text });
  };
  const apply = (edit: (s: string, start: number, end: number) => Edit) => {
    const el = bodyRef.current;
    if (!el || preview) return;
    const e = edit(latest.current.body, el.selectionStart, el.selectionEnd);
    write(e.text, [e.start, e.end]);
  };

  /**
   * Adds pictures and videos where the caret is. Their placeholders go down
   * at once, while the caret still means something; each is swapped for
   * the file once it is added, or taken out if it can't be.
   */
  const addFiles = async (list: File[]) => {
    const media = list.filter(isMedia);
    if (!media.length) return;
    const tokens = media.map(() => uploadToken(++seq.current));
    const el = bodyRef.current;
    const text = latest.current.body;
    const at = el && !preview ? el.selectionEnd : text.length;
    const e = insertBlock(text, at, (inSet) =>
      tokens.length > 1 && !inSet ? `:::gallery\n${tokens.join("\n")}\n:::` : tokens.join(inSet ? "\n" : "\n\n"),
    );
    write(e.text, preview ? undefined : [e.start, e.end]);
    setAdding((n) => n + media.length);
    const swap = (token: string, ref: string) => {
      const now = latest.current.body;
      const next = ref ? now.replace(token, () => ref) : now.split("\n").filter((l) => l.trim() !== token).join("\n");
      if (next !== now) write(next);
    };
    for (let i = 0; i < media.length; i++) {
      const file = media[i]!;
      const token = tokens[i]!;
      try {
        const video = !file.type.startsWith("image/");
        const size = measure(file, video);
        const name = file.name || `Pasted image.${(file.type.split("/")[1] || "png").replace("jpeg", "jpg")}`;
        const a: Attachment = await Files.add(name, file.type, await toBase64(file));
        const s = await size;
        if (s) {
          await Files.setSize(a.id, s.w, s.h).catch(() => {});
          a.width = s.w;
          a.height = s.h;
        }
        setFiles((m) => new Map(m).set(a.id, a));
        swap(token, `![](${FILE_REF}${a.id})`);
      } catch (err) {
        swap(token, "");
        setError(message(err));
      } finally {
        setAdding((n) => n - 1);
      }
    }
  };

  const publish = async () => {
    if (!canPublish) return;
    setSending(true);
    setError("");
    try {
      const p = await Posts.create({ title, body, tags: chosen, attachments: attachments(body), replyTo: "" });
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

  // ⌘B, ⌘I and ⌘K in the text, as in most editors.
  const onBodyKeyDown = (e: KeyboardEvent) => {
    if (!(e.metaKey || e.ctrlKey) || e.shiftKey || e.altKey || composing(e)) return;
    const k = e.key.toLowerCase();
    const marks: Record<string, [string, string, string]> = {
      b: ["**", "**", "bold"],
      i: ["*", "*", "italic"],
      k: ["[", "](https://)", "link text"],
    };
    const m = marks[k];
    if (!m) return;
    e.preventDefault();
    apply((s, a, b) => wrap(s, a, b, ...m));
  };

  const toggleTag = (id: string) => {
    const next = chosen.includes(id) ? chosen.filter((x) => x !== id) : [...chosen, id];
    setChosen(next);
    changed({ tags: next });
  };

  const host = {
    files,
    onOpenImage: (url: string) => {
      const all = mediaRefs(body)
        .map((id) => files.get(id))
        .filter((a) => a?.kind === "image" && a.url)
        .map((a) => a!.url!);
      props.onOpenImage?.(url, all);
    },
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
        <span class="sub">{adding ? `Adding ${adding === 1 ? "a file" : `${adding} files`}…` : post ? `Article · ${status}` : "New article"}</span>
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
      <div class="writer-bar" role="toolbar" aria-label="Formatting">
        <span class="writer-tools">
          <Tool icon="heading" label="Heading" disabled={preview} onClick={() => apply((s, a, b) => prefix(s, a, b, "## "))} />
          <Tool icon="bold" label="Bold (⌘B)" disabled={preview} onClick={() => apply((s, a, b) => wrap(s, a, b, "**", "**", "bold"))} />
          <Tool icon="italic" label="Italic (⌘I)" disabled={preview} onClick={() => apply((s, a, b) => wrap(s, a, b, "*", "*", "italic"))} />
          <Tool icon="link" label="Link (⌘K)" disabled={preview} onClick={() => apply((s, a, b) => wrap(s, a, b, "[", "](https://)", "link text"))} />
          <Tool icon="quote" label="Quote" disabled={preview} onClick={() => apply((s, a, b) => prefix(s, a, b, "> "))} />
          <Tool icon="list" label="List" disabled={preview} onClick={() => apply((s, a, b) => prefix(s, a, b, "- "))} />
          <Tool icon="code" label="Code" disabled={preview} onClick={() => apply((s, a, b) => wrap(s, a, b, "`", "`", "code"))} />
          <span class="tool-sep" />
          <Tool icon="media" label="Add pictures or a video" onClick={() => pickRef.current?.click()} />
          <Tool icon="gallery" label="Gallery: a strip of pictures" disabled={preview} onClick={() => apply((s, a, b) => wrapSet(s, a, b, "gallery"))} />
          <Tool icon="collage" label="Collage: rows of pictures" disabled={preview} onClick={() => apply((s, a, b) => wrapSet(s, a, b, "collage"))} />
        </span>
        <span class="seg" role="tablist" aria-label="Write or preview">
          {([false, true] as const).map((p) => (
            <button key={String(p)} role="tab" aria-selected={preview === p} class={preview === p ? "on" : undefined} onClick={() => setPreview(p)}>
              {p ? "Preview" : "Write"}
            </button>
          ))}
        </span>
        <input
          ref={pickRef}
          type="file"
          accept="image/*,video/*"
          multiple
          hidden
          onChange={(e) => {
            const list = Array.from(e.currentTarget.files ?? []);
            e.currentTarget.value = "";
            addFiles(list);
          }}
        />
      </div>
      <div
        class={"feed writer" + (dragging ? " dragging" : "")}
        onKeyDown={onKeyDown}
        onDragEnter={(e) => {
          if (!e.dataTransfer?.types.includes("Files")) return;
          e.preventDefault();
          drags.current++;
          setDragging(true);
        }}
        onDragOver={(e) => e.dataTransfer?.types.includes("Files") && e.preventDefault()}
        onDragLeave={() => {
          if (--drags.current <= 0) {
            drags.current = 0;
            setDragging(false);
          }
        }}
        onDrop={(e) => {
          const list = filesOf(e.dataTransfer);
          drags.current = 0;
          setDragging(false);
          if (!e.dataTransfer?.files.length) return;
          e.preventDefault();
          addFiles(list);
        }}
      >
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
              latest.current = { ...latest.current, title: e.currentTarget.value };
              changed({ title: e.currentTarget.value });
            }}
            onKeyDown={(e) => {
              if (e.key === "Enter" && !e.metaKey && !e.ctrlKey && !composing(e)) {
                e.preventDefault();
                if (!preview) bodyRef.current?.focus();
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
          {preview ? (
            <div class="writer-preview">
              {body.trim() ? <Markdown text={body} article host={host} /> : <p class="writer-empty">Nothing written yet.</p>}
            </div>
          ) : (
            <>
              <label for="article-body" class="sr">
                Article text
              </label>
              <textarea
                id="article-body"
                ref={bodyRef}
                class="writer-body"
                placeholder="Write. ## for a heading, > for a quote, - for a list. Drop or paste pictures and videos anywhere."
                value={body}
                onKeyDown={onBodyKeyDown}
                onPaste={(e) => {
                  const list = filesOf(e.clipboardData);
                  if (!list.length) return;
                  e.preventDefault();
                  addFiles(list);
                }}
                onInput={(e) => write(e.currentTarget.value)}
              />
            </>
          )}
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
