// Articles: posts with a title, for writing at length, with pictures and
// videos placed in the text. The editor publishes both new articles and
// edits as you type, and deletes an article once its title and text are clear.
import type { TargetedMouseEvent } from "preact";
import { useEffect, useLayoutEffect, useRef, useState } from "preact/hooks";
import { isCallError } from "mygo-runtime";
import { Files, Posts, type Attachment, type Post, type Tag } from "./mygo";
import { TagPicker } from "./tags";
import { composing } from "./keys";
import { applyEdit, continueLine, indentFor, markFor } from "./editing";
import { around, matches } from "./search";
import { isVideo, toBase64 } from "./composer";
import { useSmallCaret } from "./caret";
import { growToText } from "./grow";
import { Markdown } from "./markdown";
import { FILE_REF, coverOf, insertBlock, measure, mediaRefs, uploadToken, withoutMedia, type Edit } from "./media";
import type { MediaItem } from "./lightbox";

const MAX_BODY = 100000;
const MAX_TITLE = 200;
const SAVE_AFTER = 700;
// Room kept below the caret while writing, matching .writer-inner's bottom
// padding; at the end the page just scrolls to it.
const CARET_ROOM = 40;
const ARTICLE_DRAFT_KEY = "tori.article.draft";

export const articleDraftKey = (postId?: string) => (postId ? `tori.article.edit.${postId}` : ARTICLE_DRAFT_KEY);
export const hasDraftContent = (text: ArticleText) => !!(text.title.trim() || text.body.trim());
export const normalizeTitle = (value: string) => value.replace(/\r?\n+/g, " ").slice(0, MAX_TITLE);

export function loadArticleDraft(postId?: string): ArticleText | null {
  try {
    const raw = localStorage.getItem(articleDraftKey(postId));
    if (!raw) return null;
    const parsed = JSON.parse(raw) as Partial<ArticleText> | null;
    if (!parsed || typeof parsed !== "object") return null;
    const draft: ArticleText = {
      title: typeof parsed.title === "string" ? parsed.title : "",
      body: typeof parsed.body === "string" ? parsed.body : "",
      tags: Array.isArray(parsed.tags) ? parsed.tags.filter((id): id is string => typeof id === "string") : [],
    };
    return hasDraftContent(draft) ? draft : null;
  } catch {
    return null;
  }
}

export function saveArticleDraft(postId: string | undefined, text: ArticleText) {
  try {
    const key = articleDraftKey(postId);
    if (hasDraftContent(text)) localStorage.setItem(key, JSON.stringify(text));
    else localStorage.removeItem(key);
  } catch {
    // The draft is still open in the editor.
  }
}

export function clearArticleDraft(postId?: string) {
  try {
    localStorage.removeItem(articleDraftKey(postId));
  } catch {
    // Ignore storage errors.
  }
}

const sameTags = (a: string[], b: string[]) => a.length === b.length && a.every((id, i) => id === b[i]);

export type ArticleClose = {
  kind: "saved" | "empty" | "deleted" | "draft" | "discarded" | "cancelled";
  postId?: string;
  isNew: boolean;
  text?: ArticleText;
  failed?: boolean;
  reverted?: boolean;
};

const message = (e: unknown) => (isCallError(e) || e instanceof Error ? e.message : String(e));

export const ARTICLE_ICON = "M4 2.5h5.5L12.5 5.5v8H4zM9.5 2.5v3h3M6.2 8.5h4.2M6.2 11h4.2";

// Pictures and marks such as ## or - aren't words to read.
const words = (s: string) => withoutMedia(s).match(/\S*[\p{L}\p{N}]\S*/gu)?.length ?? 0;

/** Minutes to read a text, at about 220 words a minute. */
export const readTime = (body: string) => `${Math.max(1, Math.ceil(words(body) / 220))} min read`;

/** What a line of Markdown says: links as their label, no emphasis or code marks. */
const unmark = (s: string) => s.replace(/\[([^\]]*)\]\([^)]*\)/g, "$1").replace(/[*`]/g, "");

/** What starts a list item, and its box if it is a task. */
const BULLET = /^([-*•]|\d+[.)])\s+(\[[ xX]\]\s*)?/;

/** All an article says on one line, without Markdown marks, to preview a match in. */
export function plain(body: string) {
  const lines = withoutMedia(body).split("\n").map((line) => {
    const t = line.trim();
    // Fences, rules and links that show as cards say nothing.
    if (/^(```.*|([-*_])(\s*\2){2,}|tori:\/\/post\/\S+)$/.test(t)) return "";
    return t.replace(/^(#{1,3}\s+|>\s?)/, "").replace(BULLET, "");
  });
  return unmark(lines.join(" ")).replace(/\s+/g, " ").trim();
}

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
    para.push(t.replace(BULLET, ""));
  }
  const text = unmark(para.join(" "));
  return text.length > max ? text.slice(0, max - 1).trimEnd() + "…" : text;
}

/** An article as it shows in a timeline: open it to read it. */
export function ArticleCard({
  post,
  terms,
  onClick,
}: {
  post: Post;
  terms: string[];
  onClick: (e: TargetedMouseEvent<HTMLAnchorElement>) => void;
}) {
  const opening = excerpt(post.body);
  // Found by words further in: show those instead of the opening.
  const seen = matches(post.title + "\n" + opening, terms).length > 0;
  const text = (!seen && around(plain(post.body), terms)) || opening;
  const cover = coverOf(post.body, post.attachments);
  return (
    <a class="article-card" href={`tori://post/${post.id}`} onClick={onClick}>
      <span class="article-main">
        <span class="article-title"><span>{post.title}</span></span>
        {text ? <span class="article-excerpt"><span>{text}</span></span> : null}
        <span class="article-kind">
          <svg width="11" height="11" viewBox="0 0 16 16" aria-hidden="true">
            <path d={ARTICLE_ICON} stroke="currentColor" stroke-width="1.5" fill="none" stroke-linejoin="round" stroke-linecap="round" />
          </svg>
          Article · {readTime(post.body)}
        </span>
      </span>
      {cover ? <img class="article-cover" src={cover.url} alt="" loading="lazy" decoding="async" /> : null}
    </a>
  );
}

/** What a new article holds, to bring it back after it was closed. */
export type ArticleText = { title: string; body: string; tags: string[] };

/** A file the editor can place: a picture, or a video the page can play. */
const isMedia = (f: File) => f.type.startsWith("image/") || isVideo({ mime: f.type, name: f.name });

const filesOf = (list: DataTransfer | null) => Array.from(list?.files ?? []).filter(isMedia);

/**
 * The article editor, in place of the reader. Without `post` it writes a
 * new article; with it, it edits that article. Both publish as you type,
 * and an article whose title and text are both cleared is deleted.
 *
 * Pictures and videos dropped or pasted go where the caret is: one on a
 * line of its own, several as a gallery. Each is added as a file, then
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
  /** Opens media from the preview in the viewer, zooming out from its thumbnail. */
  onOpenMedia?: (items: MediaItem[], at: number) => void;
  onChange?: (text: ArticleText) => void;
  onSaved: (p: Post) => void;
  onDeleted: (id: string) => void;
  onClose: (outcome: ArticleClose) => void;
}) {
  const { post, tags } = props;
  const restored = useRef<{ draft: ArticleText | null } | null>(null);
  if (!restored.current) {
    const stored = loadArticleDraft(post?.id);
    const matchesPost = !!post && !!stored && stored.title === (post.title ?? "") && stored.body === post.body && sameTags(stored.tags, post.tags);
    if (matchesPost) clearArticleDraft(post.id);
    restored.current = { draft: matchesPost ? null : stored };
  }
  const initialDraft = props.seed ?? restored.current.draft;
  const [title, setTitle] = useState(initialDraft?.title ?? post?.title ?? "");
  const [body, setBody] = useState(initialDraft?.body ?? post?.body ?? "");
  const [chosen, setChosen] = useState<string[]>(initialDraft?.tags ?? post?.tags ?? []);
  const [menu, setMenu] = useState(false);
  const [error, setError] = useState("");
  const [closing, setClosing] = useState(false);
  const [preview, setPreview] = useState(false);
  const [dragging, setDragging] = useState(false);
  const [scrolled, setScrolled] = useState(false);
  // The files the text may place: the post's, and those added here.
  const [files, setFiles] = useState(() => new Map((post?.attachments ?? []).map((a) => [a.id, a])));
  const titleRef = useRef<HTMLTextAreaElement>(null);
  const bodyRef = useRef<HTMLTextAreaElement>(null);
  const bodyWrapRef = useRef<HTMLDivElement>(null);
  const pageRef = useRef<HTMLDivElement>(null);
  const caret = useSmallCaret(bodyRef, bodyWrapRef, !preview);
  const timer = useRef<number | undefined>(undefined);
  // The edit not saved yet, and the saves running in order.
  const initialOutcome: ArticleClose =
    initialDraft && !initialDraft.title.trim() && initialDraft.body.trim()
      ? { kind: "draft", postId: post?.id, isNew: !post, text: initialDraft }
      : { kind: post ? "saved" : "empty", postId: post?.id, isNew: !post };
  const initial = useRef({
    id: post?.id,
    title: post?.title ?? "",
    body: post?.body ?? "",
    tags: post?.tags ?? [],
    attachments: (post?.attachments ?? []).map((a) => a.id),
  });
  const pending = useRef(false);
  const cancelled = useRef(false);
  const didMutate = useRef(false);
  const saving = useRef<Promise<ArticleClose>>(Promise.resolve(initialOutcome));
  // The article once it is published; a new one has none until its title is set.
  const postId = useRef(post?.id);
  const wasNew = useRef(!post);
  const lastOutcome = useRef<ArticleClose>(initialOutcome);
  const latest = useRef({ title, body, chosen });
  latest.current = { title, body, chosen };
  // The post's files its text didn't place when it opened: kept, whatever the text does.
  const loose = useRef((post?.attachments ?? []).map((a) => a.id).filter((id) => !mediaRefs(post?.body ?? "").includes(id)));
  // What to select once text inserted programmatically is on the page.
  const selection = useRef<[number, number] | null>(null);
  const seq = useRef(0);
  const drags = useRef(0);

  const attachments = (text: string) => [...new Set([...mediaRefs(text), ...loose.current])];

  useEffect(() => {
    // A new article starts at its title; an article with one, at its text.
    (title ? bodyRef : titleRef).current?.focus();
    // If a draft with a title was restored (e.g., after quitting mid-debounce), publish it.
    if (restored.current?.draft?.title.trim()) {
      pending.current = true;
      timer.current = window.setTimeout(() => { void save(); }, SAVE_AFTER);
    }
  }, []);
  // Drop tags that were deleted.
  useEffect(() => setChosen((c) => c.filter((id) => tags.some((t) => t.id === id))), [tags]);

  // Keep the wrapping title fitted to its text as it changes or the pane resizes.
  useLayoutEffect(() => {
    const el = titleRef.current;
    if (el) growToText(el);
  }, [title]);
  useEffect(() => {
    const el = titleRef.current;
    if (!el || typeof ResizeObserver === "undefined") return;
    let width = el.getBoundingClientRect().width;
    const observer = new ResizeObserver((entries) => {
      const next = entries[0]?.contentRect.width ?? el.getBoundingClientRect().width;
      if (Math.abs(next - width) < 0.5) return;
      width = next;
      growToText(el);
    });
    observer.observe(el);
    return () => observer.disconnect();
  }, []);

  // The text grows the page, which scrolls, rather than scrolling itself.
  useLayoutEffect(() => {
    const el = bodyRef.current;
    if (!el) return;
    growToText(el, bodyWrapRef.current);
    const sel = selection.current;
    if (sel) {
      selection.current = null;
      el.focus();
      el.setSelectionRange(sel[0], sel[1]);
    }
    caret.sync();
    // Writing at the bottom keeps some room below the caret, as at the end.
    const page = pageRef.current;
    const mark = caret.caretRef.current;
    if (page && mark && document.activeElement === el && mark.style.display === "block") {
      const below = mark.getBoundingClientRect().bottom + CARET_ROOM - page.getBoundingClientRect().bottom;
      if (below > 0) page.scrollTop += below;
    }
  }, [body, preview]);

  const save = (): Promise<ArticleClose> => {
    clearTimeout(timer.current);
    pending.current = false;
    const { title, body, chosen } = latest.current;
    const run = saving.current.then(async (): Promise<ArticleClose> => {
      if (cancelled.current) return lastOutcome.current;
      if (title.length > MAX_TITLE) {
        setError(`Titles are ${MAX_TITLE} characters at most`);
        return { kind: "draft", postId: postId.current, isNew: wasNew.current, text: { title, body, tags: chosen }, failed: true };
      }
      if (body.length > MAX_BODY) {
        setError(`Articles are ${MAX_BODY} characters at most`);
        return { kind: "draft", postId: postId.current, isNew: wasNew.current, text: { title, body, tags: chosen }, failed: true };
      }
      if (!title.trim() && !body.trim()) {
        const id = postId.current;
        clearArticleDraft(id);
        clearArticleDraft(undefined);
        if (!id) {
          setError("");
          return { kind: "empty", isNew: wasNew.current };
        }
        try {
          await Posts.delete(id);
          didMutate.current = true;
          postId.current = undefined;
          loose.current = [];
          if (!latest.current.title.trim() && !latest.current.body.trim()) {
            latest.current = { ...latest.current, chosen: [] };
            setChosen([]);
          }
          setError("");
          props.onDeleted(id);
          return { kind: "deleted", postId: id, isNew: wasNew.current };
        } catch (e) {
          setError(message(e));
          return { kind: "draft", postId: id, isNew: wasNew.current, text: { title, body, tags: chosen }, failed: true };
        }
      }
      if (!title.trim()) {
        const draft = { title, body, tags: chosen };
        saveArticleDraft(postId.current, draft);
        setError("");
        return { kind: "draft", postId: postId.current, isNew: wasNew.current, text: draft };
      }
      try {
        const payload = { title, body, tags: chosen, attachments: attachments(body), replyTo: "" };
        const saved = postId.current ? await Posts.update(postId.current, payload) : await Posts.create(payload);
        didMutate.current = true;
        clearArticleDraft(postId.current);
        clearArticleDraft(undefined);
        postId.current = saved.id;
        setError("");
        props.onSaved(saved);
        return { kind: "saved", postId: saved.id, isNew: wasNew.current };
      } catch (e) {
        const draft = { title, body, tags: chosen };
        saveArticleDraft(postId.current, draft);
        setError(message(e));
        return { kind: "draft", postId: postId.current, isNew: wasNew.current, text: draft, failed: true };
      }
    });
    const tracked = run.then((outcome) => {
      lastOutcome.current = outcome;
      return outcome;
    });
    saving.current = tracked.catch(() => lastOutcome.current);
    return saving.current;
  };

  // Every change publishes a beat later, for new articles and edits alike.
  const changed = (next: Partial<ArticleText>) => {
    if (cancelled.current) return;
    setError("");
    const now = latest.current;
    const text = { title: next.title ?? now.title, body: next.body ?? now.body, tags: next.tags ?? now.chosen };
    // Persist unpublished drafts and title-less edits right away so nothing is lost on close/quit.
    if (!postId.current || !text.title.trim()) saveArticleDraft(postId.current, text);
    props.onChange?.(text);
    pending.current = true;
    clearTimeout(timer.current);
    timer.current = window.setTimeout(() => { void save(); }, SAVE_AFTER);
  };
  // Leaving saves what is left unless Discard or Cancel was pressed.
  useEffect(
    () => () => {
      clearTimeout(timer.current);
      if (pending.current && !cancelled.current) void save();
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
    const s = latest.current.body;
    const e = edit(s, el.selectionStart, el.selectionEnd);
    // A picture just added may not be on the page yet; then write it all.
    if (el.value !== s) return write(e.text, [e.start, e.end]);
    selection.current = [e.start, e.end];
    applyEdit(el, e);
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
      }
    }
  };

  const done = async () => {
    if (closing) return;
    const outcome = pending.current ? await save() : await saving.current;
    // Stay open on real save failures so the user can see and resolve them.
    if (outcome.kind === "draft" && outcome.failed) return;
    props.onClose(outcome);
  };

  const cancelOrDiscard = async () => {
    if (closing) return;
    setClosing(true);
    setError("");
    cancelled.current = true;
    pending.current = false;
    clearTimeout(timer.current);
    await saving.current;

    if (wasNew.current) {
      const createdId = postId.current;
      const snapshot: ArticleText = { title: latest.current.title, body: latest.current.body, tags: latest.current.chosen };
      clearArticleDraft(undefined);
      clearArticleDraft(createdId);
      if (createdId) {
        try {
          await Posts.delete(createdId);
          props.onDeleted(createdId);
        } catch (e) {
          cancelled.current = false;
          setClosing(false);
          setError(message(e));
          return;
        }
        props.onClose({ kind: "discarded", postId: createdId, isNew: true });
      } else {
        props.onClose({ kind: "discarded", isNew: true, text: hasDraftContent(snapshot) ? snapshot : undefined });
      }
      return;
    }

    const initialId = initial.current.id!;
    const hadDraft = !!loadArticleDraft(initialId);
    clearArticleDraft(initialId);
    if (didMutate.current) {
      try {
        if (postId.current && postId.current !== initialId) {
          await Posts.delete(postId.current);
          props.onDeleted(postId.current);
        }
        if (postId.current !== initialId) await Posts.restore(initialId);
        const restoredPost = await Posts.update(initialId, {
          title: initial.current.title,
          body: initial.current.body,
          tags: initial.current.tags,
          attachments: initial.current.attachments,
          replyTo: "",
        });
        props.onSaved(restoredPost);
      } catch (e) {
        cancelled.current = false;
        setClosing(false);
        setError(message(e));
        return;
      }
    }
    props.onClose({ kind: "cancelled", postId: initialId, isNew: false, reverted: didMutate.current || hadDraft });
  };

  // ⌘Return, Esc or ⌘[ leaves, from the title and the toolbar as well as the text.
  const leave = useRef(done);
  leave.current = done;
  const menuOpen = useRef(menu);
  menuOpen.current = menu;
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.defaultPrevented || composing(e) || menuOpen.current) return;
      const mod = e.metaKey || e.ctrlKey;
      if (e.key !== "Escape" && !(mod && (e.key === "Enter" || e.key === "["))) return;
      e.preventDefault();
      leave.current();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  // ⌘B, ⌘I and ⌘K in the text, as in most editors; Return carries a list on, and Tab indents.
  const onBodyKeyDown = (e: KeyboardEvent) => {
    if (composing(e)) return;
    const el = e.currentTarget as HTMLTextAreaElement;
    const next = e.key === "Enter" && !e.metaKey && !e.ctrlKey && !e.shiftKey && !e.altKey && el.selectionStart === el.selectionEnd
      ? continueLine(latest.current.body, el.selectionStart)
      : null;
    const edit = next ?? (indentFor(e) ?? markFor(e))?.(latest.current.body, el.selectionStart, el.selectionEnd);
    if (!edit) return;
    e.preventDefault();
    if (edit.text !== latest.current.body) apply(() => edit);
  };

  const toggleTag = (id: string) => {
    const next = chosen.includes(id) ? chosen.filter((x) => x !== id) : [...chosen, id];
    setChosen(next);
    changed({ tags: next });
  };

  const host = {
    files,
    onOpenImage: (url: string, source?: HTMLElement | null) => {
      const scope = source?.closest(".md");
      const imgs = mediaRefs(body)
        .map((id) => files.get(id))
        .filter((a): a is Attachment => !!a && a.kind === "image" && !!a.url);
      const items: MediaItem[] = imgs.map((a) => ({
        kind: "image",
        url: a.url!,
        name: a.name,
        source: scope?.querySelector<HTMLElement>(`[data-media-id="${CSS.escape(a.id)}"]`) ?? (a.url === url ? source : null),
      }));
      const at = Math.max(0, imgs.findIndex((a) => a.url === url));
      props.onOpenMedia?.(items.length ? items : [{ kind: "image", url, source }], at);
    },
    onOpenVideo: (item: MediaItem) => props.onOpenMedia?.([item], 0),
  };

  return (
    <div class="writer-shell" data-scrolled={scrolled || undefined}>
      <header class={props.headClass}>
        <button class="icon-btn reveal" aria-label="Show sidebar" title="Show sidebar (⌘\)" onClick={props.revealSidebar}>
          <svg width="18" height="18" viewBox="0 0 18 18" aria-hidden="true">
            <rect x="2" y="3" width="14" height="12" rx="2.5" stroke="currentColor" stroke-width="1.5" fill="none" />
            <path d="M7 3v12" stroke="currentColor" stroke-width="1.5" />
          </svg>
        </button>
        <button
          class={"ghost discard-btn" + (wasNew.current ? " danger" : "")}
          disabled={closing}
          title={wasNew.current ? "Discard article" : "Cancel changes"}
          onClick={cancelOrDiscard}
        >
          {wasNew.current ? "Discard" : "Cancel"}
        </button>
        <span class="writer-head-end">
          {error ? (
            <span class="writer-status err" role="alert" title={error}>
              {error}
            </span>
          ) : null}
          <span class="seg" role="tablist" aria-label="Write or preview">
            {([false, true] as const).map((p) => (
              <button key={String(p)} role="tab" aria-selected={preview === p} class={preview === p ? "on" : undefined} onClick={() => setPreview(p)}>
                {p ? "Preview" : "Write"}
              </button>
            ))}
          </span>
          <button class="ghost done-btn" disabled={closing} title="Done (Esc)" onClick={done}>
            Done
          </button>
        </span>
      </header>
      <div
        ref={pageRef}
        class={"feed writer" + (dragging ? " dragging" : "")}
        onScroll={(e) => setScrolled(e.currentTarget.scrollTop > 2)}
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
          <div class="writer-title-wrap">
            <label for="article-title" class="sr">
              Title
            </label>
            <textarea
              id="article-title"
              ref={titleRef}
              rows={1}
              class="writer-title"
              placeholder="Title"
              value={title}
              maxLength={MAX_TITLE}
              onInput={(e) => {
                const raw = e.currentTarget.value;
                const next = /[\r\n]/.test(raw) ? normalizeTitle(raw) : raw;
                if (next !== raw) e.currentTarget.value = next;
                setTitle(next);
                latest.current = { ...latest.current, title: next };
                changed({ title: next });
              }}
              onKeyDown={(e) => {
                if (e.metaKey || e.ctrlKey || e.altKey || composing(e)) return;
                // Tab goes on to the text too, past the tags.
                if (e.key === "Enter" || (e.key === "Tab" && !e.shiftKey && !preview)) {
                  e.preventDefault();
                  if (!preview) bodyRef.current?.focus();
                }
              }}
            />
          </div>
          <div class="writer-tags">
            <TagPicker
              tags={tags}
              selected={chosen}
              open={menu}
              onOpen={setMenu}
              onToggle={toggleTag}
              onCreate={(name) =>
                props.onCreateTag(name).then(
                  (t) => toggleTag(t.id),
                  (e) => setError(message(e)),
                )
              }
            />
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
              <div class="writer-body-wrap" ref={bodyWrapRef}>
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
                <div class="writer-mirror" ref={caret.mirrorRef} aria-hidden="true" />
                <div class="writer-caret" ref={caret.caretRef} aria-hidden="true" />
              </div>
            </>
          )}
        </div>
      </div>
    </div>
  );
}
