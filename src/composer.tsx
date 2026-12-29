import { useEffect, useId, useLayoutEffect, useRef, useState } from "preact/hooks";
import type { Ref } from "preact";
import { isCallError } from "mygo-runtime";
import { Files, Posts, type AgentConfig, type Attachment, type Post, type Tag } from "./mygo";
import { TagPicker, TagOptions, canCreate, matchTags, MAX_TAG_LEN } from "./tags";
import { composing } from "./keys";
import { growToText } from "./grow";
import { play } from "./motion";
import { applyEdit, continueLine, indentFor, markFor } from "./editing";
import { Avatar } from "./avatar";
import { ReplyIcon } from "./icons";

const MAX = 10000;
const LONG_PASTE = 2000;

/** The unsent post, kept across restarts, and the last one sent, for other windows. */
const DRAFT_KEY = "tori.draft";
const SENT_KEY = "tori.draft.sent";
const savedDraft = () => {
  try {
    return localStorage.getItem(DRAFT_KEY) ?? "";
  } catch {
    return "";
  }
};
const saveDraft = (text: string) => {
  try {
    if (text) localStorage.setItem(DRAFT_KEY, text);
    else localStorage.removeItem(DRAFT_KEY);
  } catch {
    // The draft is still in the box.
  }
};

type Pending = { key: string; name: string; preview?: string; video?: boolean; att?: Attachment; error?: string };
type Hash = { start: number; q: string; hi: number };
/** An @mention being typed: where its @ is, what follows, the highlighted agent. */
type At = { start: number; q: string; hi: number };

const message = (e: unknown) => (isCallError(e) || e instanceof Error ? e.message : String(e));

export function toBase64(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const r = new FileReader();
    r.onload = () => resolve(String(r.result).replace(/^data:[^,]*,/, ""));
    r.onerror = () => reject(r.error);
    r.readAsDataURL(file);
  });
}

export function sizeLabel(n: number) {
  return n >= 1e6 ? (n / 1e6).toFixed(1) + " MB" : Math.max(1, Math.round(n / 1e3)) + " KB";
}

/** What a new post answers: the post it replies to. */
export type Context = { post: Post };

const VIDEO_TYPES: Record<string, string> = { mp4: "video/mp4", m4v: "video/mp4", mov: "video/quicktime", webm: "video/webm" };
let probe: HTMLVideoElement | undefined;

/** isVideo says whether a file is a video the page can play inline. Videos
 * are stored as plain files; formats the web view can't play stay that way. */
export function isVideo(a: { kind?: string; mime: string; name: string }) {
  if (a.kind && a.kind !== "file") return false;
  const type = a.mime.startsWith("video/") ? a.mime : VIDEO_TYPES[a.name.split(".").pop()?.toLowerCase() ?? ""];
  if (!type) return false;
  probe ??= document.createElement("video");
  return probe.canPlayType(type) !== "";
}

/** A video's first frame stands in as its thumbnail: WebKit draws nothing
 * until playback unless the URL asks for a time. */
export const firstFrame = (url: string) => url + "#t=0.001";

/** A video's frame size, or null when it can't be read in a few seconds. */
export function videoSize(url: string): Promise<{ w: number; h: number } | null> {
  return new Promise((resolve) => {
    const v = document.createElement("video");
    const done = (size: { w: number; h: number } | null) => {
      clearTimeout(timer);
      v.removeAttribute("src");
      v.load();
      resolve(size);
    };
    const timer = setTimeout(() => done(null), 5000);
    v.preload = "metadata";
    v.muted = true;
    v.onloadedmetadata = () => done(v.videoWidth && v.videoHeight ? { w: v.videoWidth, h: v.videoHeight } : null);
    v.onerror = () => done(null);
    v.src = url;
  });
}

/** A line of a post's text for a one-line preview, without Markdown marks. */
export function snippet(p: Post) {
  if (p.title) return p.title;
  const text = p.body
    .replace(/```[\s\S]*?(```|$)/g, " code ")
    .replace(/^\s*(>|[-*]|\d+\.)\s?/gm, "")
    .replace(/^\[ \]\s*/gm, "☐ ")
    .replace(/^\[[xX]\]\s*/gm, "☑ ")
    .replace(/[*`]/g, "")
    .replace(/\[([^\]]*)\]\([^)]*\)/g, "$1")
    // A link to a post shows as a card, not as its address.
    .replace(/tori:\/\/post\/p_[0-9a-zA-Z_-]*[0-9a-zA-Z]/g, "")
    .trim();
  if (text) return text;
  const n = p.attachments.length;
  if (!n) return p.body.includes("tori://post/") ? "A link to another post" : "";
  if (p.attachments.every((a) => a.kind === "image")) return n === 1 ? "Photo" : `${n} photos`;
  if (p.attachments.every((a) => isVideo(a))) return n === 1 ? "Video" : `${n} videos`;
  return n === 1 ? p.attachments[0]!.name : `${n} attachments`;
}

export function Glyph(props: { d: string; size?: number }) {
  const n = props.size ?? 15;
  return (
    <svg width={n} height={n} viewBox="0 0 16 16" aria-hidden="true">
      <path d={props.d} stroke="currentColor" stroke-width="1.4" fill="none" stroke-linejoin="round" stroke-linecap="round" />
    </svg>
  );
}

/** The composer writes new posts and, given `editing`, is a post's edit
 * form too, in the post's place: the same text, tags and attachments. */
export function Composer(props: {
  tags: Tag[];
  /** The tag being viewed: new posts get it. */
  viewTag?: Tag;
  inputRef?: Ref<HTMLTextAreaElement>;
  onPosted?: (p: Post) => void;
  onDraftChange?: (dirty: boolean) => void;
  onCreateTag: (name: string) => Promise<Tag>;
  /** The post being edited. */
  editing?: Post;
  onSaved?: (p: Post) => void;
  onCancel?: () => void;
  /** The post the next post replies to. */
  context?: Context | null;
  /** Takes the context away, once posted or on cancel; without it, the context stays (a thread's). */
  onClearContext?: (posted: boolean) => void;
  /** The agents a post can mention, @name. */
  agents?: AgentConfig[];
}) {
  const { tags, viewTag, editing, context } = props;
  const id = useId();
  const inputID = editing ? `edit-${editing.id}` : context ? `reply-${id}` : "draft";
  const comment = context && !context.post.replyTo;
  const action = comment ? "Comment" : context ? "Reply" : "Post";
  // New posts, unlike edits and replies, have one draft, which is kept.
  const kept = !editing && !context;
  const [draft, setDraft] = useState(() => editing?.body ?? (kept ? savedDraft() : ""));
  const [chosen, setChosen] = useState<string[]>(editing ? editing.tags : viewTag ? [viewTag.id] : []);
  const [files, setFiles] = useState<Pending[]>(() =>
    (editing?.attachments ?? []).map((a) => {
      const video = !!a.url && isVideo(a);
      return { key: a.id, name: a.name, preview: a.kind === "image" || video ? a.url : undefined, video, att: a };
    }),
  );
  const [hash, setHash] = useState<Hash | null>(null);
  const [at, setAt] = useState<At | null>(null);
  const [menu, setMenu] = useState(false);
  const [creatingTag, setCreatingTag] = useState(false);
  const [sending, setSending] = useState(false);
  const [error, setError] = useState("");
  const [drop, setDrop] = useState(false);
  const ta = useRef<HTMLTextAreaElement | null>(null);
  const fileInput = useRef<HTMLInputElement>(null);
  const sendIcon = useRef<SVGSVGElement>(null);
  const caret = useRef<[number, number] | null>(null);

  const dirty = !!(draft || chosen.length || files.length);
  useLayoutEffect(() => {
    props.onDraftChange?.(dirty);
  }, [dirty, context?.post.id]);

  // Before the page paints, so quitting right after a key press loses nothing.
  useLayoutEffect(() => {
    if (kept) saveDraft(draft);
  }, [kept, draft]);
  // A window opened with the same draft lets go of it once another posts it.
  useEffect(() => {
    if (!kept) return;
    const sent = (e: StorageEvent) => {
      if (e.key === SENT_KEY && e.newValue) setDraft((d) => (d === e.newValue ? "" : d));
    };
    window.addEventListener("storage", sent);
    return () => window.removeEventListener("storage", sent);
  }, [kept]);

  // Writing in a tag's view files the post there.
  useEffect(() => {
    if (!editing) setChosen(viewTag ? [viewTag.id] : []);
  }, [viewTag?.id]);
  // The edit form opens with the caret after the text.
  useEffect(() => {
    const el = ta.current;
    if (!editing || !el) return;
    el.focus();
    el.setSelectionRange(el.value.length, el.value.length);
  }, []);
  // Drop tags that were deleted.
  useEffect(() => setChosen((c) => c.filter((id) => tags.some((t) => t.id === id))), [tags]);

  // Grow with the text, up to 40% of the window.
  useLayoutEffect(() => {
    const el = ta.current;
    if (!el) return;
    growToText(el);
    if (caret.current) el.setSelectionRange(...caret.current);
    caret.current = null;
  }, [draft]);

  const hashItems = hash ? matchTags(tags, hash.q).slice(0, 8) : [];
  const hashCreate = hash && canCreate(tags, hash.q) ? hash.q : undefined;
  const hashTotal = hashItems.length + (hashCreate ? 1 : 0);
  const atItems = at ? (props.agents ?? []).filter((a) => a.name.startsWith(at.q.toLowerCase())).slice(0, 8) : [];
  const busy = creatingTag || files.some((f) => !f.att && !f.error);
  const ready = files.filter((f) => f.att);
  const empty = !draft.trim() && ready.length === 0;
  const over = draft.length > MAX;

  const detect = (el: HTMLTextAreaElement) => {
    const before = el.value.slice(0, el.selectionStart);
    const m = /(^|\s)#([^\s#]*)$/.exec(before);
    if (m && [...m[2]!].length <= MAX_TAG_LEN) {
      const start = before.length - m[2]!.length - 1;
      setHash((h) => ({ start, q: m[2]!, hi: h && h.start === start && h.q === m[2] ? h.hi : 0 }));
      setMenu(false);
    } else setHash(null);
    const a = props.agents?.length ? /(^|[\s(])@([a-zA-Z0-9_-]{0,32})$/.exec(before) : null;
    if (a) {
      const start = before.length - a[2]!.length - 1;
      setAt((x) => ({ start, q: a[2]!, hi: x && x.start === start ? x.hi : 0 }));
    } else setAt(null);
  };

  // Picking an agent writes its name in full, then a space.
  const finishAt = (name: string) => {
    const el = ta.current;
    if (!el || !at) return;
    const before = draft.slice(0, at.start) + "@" + name + " ";
    const after = draft.slice(el.selectionStart).replace(/^[a-zA-Z0-9_-]*\s?/, "");
    setDraft(before + after);
    setAt(null);
    requestAnimationFrame(() => {
      el.focus();
      el.setSelectionRange(before.length, before.length);
    });
  };

  const addTag = (id: string) => setChosen((c) => (c.includes(id) ? c : [...c, id]));

  const finishHash = (id: string) => {
    const el = ta.current;
    if (!el || !hash) return;
    // Creating a tag is async. The caret can move while we wait.
    const end = hash.start + 1 + hash.q.length;
    if (el.value.slice(hash.start, end) !== "#" + hash.q) return;
    let before = el.value.slice(0, hash.start);
    let after = el.value.slice(end);
    if (before.endsWith(" ") && (after.startsWith(" ") || after === "")) before = before.slice(0, -1);
    if (after.startsWith(" ") && before === "") after = after.slice(1);
    const next = before + after;
    setDraft(next);
    setHash(null);
    addTag(id);
    requestAnimationFrame(() => {
      el.focus();
      el.setSelectionRange(before.length, before.length);
    });
  };

  const createFromHash = async (name: string) => {
    if (creatingTag) return;
    setCreatingTag(true);
    try {
      const t = await props.onCreateTag(name);
      finishHash(t.id);
    } catch (e) {
      setError(message(e));
    } finally {
      setCreatingTag(false);
    }
  };

  const upload = async (list: Iterable<File>) => {
    for (const file of list) {
      const key = Math.random().toString(36).slice(2);
      const video = isVideo({ mime: file.type, name: file.name });
      const preview = file.type.startsWith("image/") || video ? URL.createObjectURL(file) : undefined;
      setFiles((fs) => [...fs, { key, name: file.name || "Pasted image", preview, video }]);
      // A video's size, read while it uploads, lets its post lay it out before it loads.
      const size = video && preview ? videoSize(preview) : null;
      try {
        const name = file.name || `Pasted image.${(file.type.split("/")[1] || "png").replace("jpeg", "jpg")}`;
        const att = await Files.add(name, file.type, await toBase64(file));
        const s = await size;
        if (s) {
          await Files.setSize(att.id, s.w, s.h).catch(() => {});
          att.width = s.w;
          att.height = s.h;
        }
        setFiles((fs) => fs.map((f) => (f.key === key ? { ...f, att } : f)));
      } catch (e) {
        setFiles((fs) => fs.map((f) => (f.key === key ? { ...f, error: message(e) } : f)));
      }
    }
  };

  // Files added here, not yet on any post: what Discard can remove.
  const isNew = (p: Pending) => !editing?.attachments.some((a) => a.id === p.att?.id);
  const forget = (p: Pending) => {
    if (p.preview?.startsWith("blob:")) URL.revokeObjectURL(p.preview);
    if (p.att && isNew(p)) Files.discard(p.att.id).catch(() => {});
  };

  // Taking a post's own attachment out keeps it until the edit is saved.
  const remove = (p: Pending) => {
    setFiles((fs) => fs.filter((f) => f.key !== p.key));
    forget(p);
  };

  const cancel = () => {
    files.forEach(forget);
    props.onCancel?.();
  };

  const send = async () => {
    if (empty || over || busy || sending) return;
    setSending(true);
    setError("");
    const input = {
      title: editing?.title ?? "",
      body: draft,
      tags: chosen,
      attachments: ready.map((f) => f.att!.id),
      replyTo: !editing && context ? context.post.id : "",
    };
    try {
      if (editing) {
        const post = await Posts.update(editing.id, input);
        files.forEach((f) => f.preview?.startsWith("blob:") && URL.revokeObjectURL(f.preview));
        props.onSaved?.(post);
        return;
      }
      const post = await Posts.create(input);
      // The arrow leaves with the post, and the next one comes up from below.
      play(sendIcon.current, [
        { transform: "none", opacity: 1 },
        { transform: "translateY(-22px)", opacity: 0, offset: 0.45 },
        { transform: "translateY(22px)", opacity: 0, offset: 0.46 },
        { transform: "none", opacity: 1 },
      ], 420, "cubic-bezier(0.3, 0.7, 0.3, 1)");
      if (kept && draft) {
        try {
          localStorage.setItem(SENT_KEY, draft);
          localStorage.removeItem(SENT_KEY);
        } catch {
          // Only other windows miss out.
        }
      }
      files.forEach((f) => f.preview?.startsWith("blob:") && URL.revokeObjectURL(f.preview));
      setDraft("");
      setFiles([]);
      setHash(null);
      setAt(null);
      setChosen(viewTag ? [viewTag.id] : []);
      props.onClearContext?.(true);
      props.onPosted?.(post);
    } catch (e) {
      setError(message(e));
    } finally {
      setSending(false);
      ta.current?.focus();
    }
  };

  const onKeyDown = (e: KeyboardEvent) => {
    if (composing(e)) return;
    if (at && atItems.length) {
      if (e.key === "ArrowDown" || e.key === "ArrowUp") {
        e.preventDefault();
        const d = e.key === "ArrowDown" ? 1 : -1;
        setAt({ ...at, hi: (at.hi + d + atItems.length) % atItems.length });
        return;
      }
      if (e.key === "Enter" || e.key === "Tab") {
        e.preventDefault();
        finishAt(atItems[Math.min(at.hi, atItems.length - 1)]!.name);
        return;
      }
      if (e.key === "Escape") {
        e.preventDefault();
        setAt(null);
        return;
      }
    }
    if (hash && hashTotal) {
      if (e.key === "ArrowDown" || e.key === "ArrowUp") {
        e.preventDefault();
        const d = e.key === "ArrowDown" ? 1 : -1;
        setHash({ ...hash, hi: (hash.hi + d + hashTotal) % hashTotal });
        return;
      }
      if (e.key === "Enter" || e.key === "Tab") {
        e.preventDefault();
        const t = hashItems[hash.hi];
        if (t) finishHash(t.id);
        else if (hashCreate) createFromHash(hashCreate);
        return;
      }
    }
    if (e.key === "Escape" && (hash || menu)) {
      e.preventDefault();
      setHash(null);
      setMenu(false);
      return;
    }
    if (e.key === "Escape" && editing) {
      e.preventDefault();
      cancel();
      return;
    }
    if (e.key === "Escape" && context && props.onClearContext) {
      e.preventDefault();
      props.onClearContext(false);
      return;
    }
    if (e.key === "Enter" && !e.shiftKey) {
      e.preventDefault();
      send();
      return;
    }
    const el = e.currentTarget as HTMLTextAreaElement;
    const edit =
      e.key === "Enter"
        ? el.selectionStart === el.selectionEnd ? continueLine(el.value, el.selectionStart) : null
        : (indentFor(e) ?? markFor(e))?.(el.value, el.selectionStart, el.selectionEnd);
    if (!edit) return;
    e.preventDefault();
    if (edit.text === el.value) return;
    // The caret is set again once the new text is on the page.
    caret.current = [edit.start, edit.end];
    applyEdit(el, edit);
  };

  const onPaste = (e: ClipboardEvent) => {
    const cd = e.clipboardData;
    if (!cd) return;
    const pasted = Array.from(cd.files);
    if (pasted.length) {
      e.preventDefault();
      upload(pasted);
      return;
    }
    const text = cd.getData("text/plain");
    if (text.length > LONG_PASTE) {
      e.preventDefault();
      const key = Math.random().toString(36).slice(2);
      setFiles((fs) => [...fs, { key, name: "Pasted text" }]);
      Files.addText(text)
        .then((att) => setFiles((fs) => fs.map((f) => (f.key === key ? { ...f, att } : f))))
        .catch((err) => setFiles((fs) => fs.map((f) => (f.key === key ? { ...f, error: message(err) } : f))));
    }
  };

  const box = (
    <div class={"composer-box" + (editing ? " editing" : "")}>
      {at && atItems.length ? (
        <div class={editing ? "pop below" : "pop above"}>
          <div class="pop-hint">Ask an agent to reply</div>
          <div role="listbox" aria-label="Agents">
            {atItems.map((a, i) => (
              <button
                key={a.name}
                role="option"
                aria-selected={i === at.hi}
                class={"opt" + (i === at.hi ? " hi" : "")}
                onMouseDown={(e) => e.preventDefault()}
                onMouseEnter={() => setAt({ ...at, hi: i })}
                onClick={() => finishAt(a.name)}
              >
                <Avatar agent name={a.name} avatar={a.avatar} size={26} />
                <span class="name">
                  @{a.name}
                  {a.description ? <span class="opt-desc"> {a.description}</span> : null}
                </span>
              </button>
            ))}
          </div>
        </div>
      ) : null}
      {hash && (hashItems.length || hashCreate) ? (
        <div class={editing ? "pop below" : "pop above"}>
          <div class="pop-hint">{hash.q ? "Enter adds the highlighted tag" : "Pick a tag, or keep typing"}</div>
          <TagOptions
            items={hashItems}
            selected={chosen}
            hi={hash.hi}
            create={hashCreate}
            onPick={finishHash}
            onCreate={createFromHash}
            onHover={(i) => setHash({ ...hash, hi: i })}
          />
        </div>
      ) : null}
      <div
        class={"composer" + (drop ? " drop" : "")}
        onDragOver={(e) => {
          if (e.dataTransfer?.types.includes("Files")) {
            e.preventDefault();
            setDrop(true);
          }
        }}
        onDragLeave={() => setDrop(false)}
        onDrop={(e) => {
          setDrop(false);
          if (e.dataTransfer?.files.length) {
            e.preventDefault();
            upload(Array.from(e.dataTransfer.files));
          }
        }}
      >
        {context && !editing && (!comment || props.onClearContext) ? (
          <div class="context">
            <span class="what">
              <ReplyIcon size={15} />
              {comment ? "Commenting on" : "Replying to"}
            </span>
            <span class="snip">{snippet(context.post)}</span>
            {props.onClearContext ? (
              <button class="x" aria-label={comment ? "Cancel comment" : "Don’t reply"} title="Cancel (Esc)" onClick={() => props.onClearContext?.(false)}>
                <svg width="9" height="9" viewBox="0 0 10 10" aria-hidden="true">
                  <path d="M2 2l6 6M8 2l-6 6" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" />
                </svg>
              </button>
            ) : null}
          </div>
        ) : null}
        {files.length ? (
          <div class="attachments">
            {files.map((f) => (
              <div key={f.key} class={"att" + (f.preview ? " img" : "") + (f.att || f.error ? "" : " busy")} title={f.error || f.name}>
                {f.preview && f.video ? (
                  <video
                    src={firstFrame(f.preview)}
                    muted
                    preload="metadata"
                    onError={() => setFiles((fs) => fs.map((x) => (x.key === f.key ? { ...x, preview: undefined, video: false } : x)))}
                  />
                ) : f.preview ? (
                  <img src={f.preview} alt="" />
                ) : null}
                <span style={{ minWidth: 0 }}>
                  <span class="file-name" style={{ fontSize: "13px" }}><span>{f.name}</span></span>
                  <span class={f.error ? "err" : "file-meta"}>
                    {f.error ? "Couldn’t attach" : f.att ? (f.att.kind === "text" ? `${(f.att.text ?? "").split("\n").length} lines` : sizeLabel(f.att.size)) : "Adding…"}
                  </span>
                </span>
                <button class="x" aria-label={`Remove ${f.name}`} onClick={() => remove(f)}>
                  <svg width="9" height="9" viewBox="0 0 10 10" aria-hidden="true">
                    <path d="M2 2l6 6M8 2l-6 6" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" />
                  </svg>
                </button>
              </div>
            ))}
          </div>
        ) : null}
        <label for={inputID} class="sr">
          {editing ? "Edit post" : context ? action : "New post"}
        </label>
        <textarea
          id={inputID}
          ref={(el) => {
            ta.current = el;
            const r = props.inputRef as { current: HTMLTextAreaElement | null } | null;
            if (r && typeof r === "object") r.current = el;
          }}
          rows={1}
          placeholder={
            editing
              ? "Write something, or keep an attachment"
              : comment
                ? "Write a comment…"
                : context
                  ? context.post.author
                    ? `Reply to @${context.post.author}…`
                    : "Write your reply…"
                  : viewTag
                    ? `Post to ${viewTag.name}…`
                    : "What’s on your mind?"
          }
          value={draft}
          onInput={(e) => {
            setDraft(e.currentTarget.value);
            setError("");
            detect(e.currentTarget);
          }}
          onKeyDown={onKeyDown}
          onKeyUp={(e) => (e.key === "ArrowLeft" || e.key === "ArrowRight") && detect(e.currentTarget)}
          onClick={(e) => detect(e.currentTarget)}
          onBlur={() =>
            setTimeout(() => {
              setHash(null);
              setAt(null);
            }, 120)
          }
          onPaste={onPaste}
        />
        <div class="tools">
          <button class="tool square" title="Add photos or files" aria-label="Add photos or files" onClick={() => fileInput.current?.click()}>
            <svg width="16" height="16" viewBox="0 0 16 16" aria-hidden="true">
              <path d="M8 3v10M3 8h10" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" />
            </svg>
          </button>
          <input
            ref={fileInput}
            type="file"
            multiple
            hidden
            onChange={(e) => {
              const list = Array.from(e.currentTarget.files ?? []);
              e.currentTarget.value = "";
              upload(list);
            }}
          />
          <TagPicker
            tags={tags}
            selected={chosen}
            open={menu}
            onOpen={setMenu}
            onToggle={(id) => setChosen((c) => (c.includes(id) ? c.filter((x) => x !== id) : [...c, id]))}
            onCreate={(name) => props.onCreateTag(name).then((t) => addTag(t.id), (e) => setError(message(e)))}
          />
          {error ? <span class="err">{error}</span> : null}
          {draft.length > MAX * 0.9 ? <span class={"counter" + (over ? " over" : "")}>{draft.length} / {MAX}</span> : null}
          {editing ? (
            <span class="edit-actions">
              <button class="tool" title="Cancel (Esc)" onClick={cancel}>
                Cancel
              </button>
              <button class="tool primary" title="Save (Enter)" disabled={empty || over || busy || sending} onClick={send}>
                Save
              </button>
            </span>
          ) : (
            <button
              class="send"
              aria-label={action}
              title={action + " (Enter)"}
              disabled={empty || over || busy || sending}
              onClick={send}
            >
              <svg ref={sendIcon} width="16" height="16" viewBox="0 0 16 16" aria-hidden="true">
                <path d="M8 13V3M3.5 7.5L8 3l4.5 4.5" stroke="currentColor" stroke-width="1.9" fill="none" stroke-linecap="round" stroke-linejoin="round" />
              </svg>
            </button>
          )}
        </div>
      </div>
    </div>
  );
  return editing ? box : <div class="composer-wrap">{box}</div>;
}
