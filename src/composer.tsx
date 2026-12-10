import { useEffect, useLayoutEffect, useRef, useState } from "preact/hooks";
import type { Ref } from "preact";
import { isCallError } from "mygo-runtime";
import { Files, Posts, type Attachment, type Post, type Tag } from "./mygo";
import { TagMenu, TagOptions, Tile, canCreate, composing, matchTags } from "./tags";

const MAX = 10000;
const LONG_PASTE = 2000;

type Pending = { key: string; name: string; preview?: string; video?: boolean; att?: Attachment; error?: string };
type Hash = { start: number; q: string; hi: number };

const message = (e: unknown) => (isCallError(e) || e instanceof Error ? e.message : String(e));

function toBase64(file: File): Promise<string> {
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

/** What a new post answers: a reply to a post, or a retweet of it. */
export type Context = { kind: "reply" | "retweet"; post: Post };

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
  const text = p.body
    .replace(/```[\s\S]*?(```|$)/g, " code ")
    .replace(/^\s*(>|[-*]|\d+\.)\s?/gm, "")
    .replace(/^\[ \]\s*/gm, "☐ ")
    .replace(/^\[[xX]\]\s*/gm, "☑ ")
    .replace(/[*`]/g, "")
    .replace(/\[([^\]]*)\]\([^)]*\)/g, "$1")
    .trim();
  if (text) return text;
  const n = p.attachments.length;
  if (!n) return "";
  if (p.attachments.every((a) => a.kind === "image")) return n === 1 ? "Photo" : `${n} photos`;
  if (p.attachments.every((a) => isVideo(a))) return n === 1 ? "Video" : `${n} videos`;
  return n === 1 ? p.attachments[0]!.name : `${n} attachments`;
}

export const REPLY_ICON = "M6.5 3.5L3 7l3.5 3.5M3 7h6.5A3.5 3.5 0 0 1 13 10.5v2";
export const RETWEET_ICON = "M3.5 7V5.5A1.5 1.5 0 0 1 5 4h7.5M10.5 2l2 2-2 2M12.5 9v1.5A1.5 1.5 0 0 1 11 12H3.5M5.5 14l-2-2 2-2";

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
  onCreateTag: (name: string) => Promise<Tag>;
  /** The post being edited. */
  editing?: Post;
  onSaved?: (p: Post) => void;
  onCancel?: () => void;
  /** The post the next post replies to or retweets. */
  context?: Context | null;
  /** Takes the context away; without it, the context stays (a thread's). */
  onClearContext?: () => void;
}) {
  const { tags, viewTag, editing, context } = props;
  const [draft, setDraft] = useState(editing?.body ?? "");
  const [chosen, setChosen] = useState<string[]>(editing ? editing.tags : viewTag ? [viewTag.id] : []);
  const [files, setFiles] = useState<Pending[]>(() =>
    (editing?.attachments ?? []).map((a) => {
      const video = !!a.url && isVideo(a);
      return { key: a.id, name: a.name, preview: a.kind === "image" || video ? a.url : undefined, video, att: a };
    }),
  );
  const [hash, setHash] = useState<Hash | null>(null);
  const [menu, setMenu] = useState(false);
  const [sending, setSending] = useState(false);
  const [error, setError] = useState("");
  const [drop, setDrop] = useState(false);
  const ta = useRef<HTMLTextAreaElement | null>(null);
  const fileInput = useRef<HTMLInputElement>(null);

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
    el.style.height = "auto";
    el.style.height = el.scrollHeight + "px";
  }, [draft]);

  const byId = new Map(tags.map((t) => [t.id, t]));
  const hashItems = hash ? matchTags(tags, hash.q).slice(0, 8) : [];
  const hashCreate = hash && canCreate(tags, hash.q) ? hash.q : undefined;
  const hashTotal = hashItems.length + (hashCreate ? 1 : 0);
  const busy = files.some((f) => !f.att && !f.error);
  const ready = files.filter((f) => f.att);
  // A retweet may say nothing: it brings the post back to the top.
  const retweet = editing ? !!editing.repostOf && editing.repostOf !== "deleted" : context?.kind === "retweet";
  const empty = !draft.trim() && ready.length === 0 && !retweet;
  const over = draft.length > MAX;

  const detect = (el: HTMLTextAreaElement) => {
    const before = el.value.slice(0, el.selectionStart);
    const m = /(^|\s)#([^\s#]{0,204})$/.exec(before);
    if (m) {
      const start = before.length - m[2]!.length - 1;
      setHash((h) => ({ start, q: m[2]!, hi: h && h.start === start ? Math.min(h.hi, 50) : 0 }));
      setMenu(false);
    } else setHash(null);
  };

  const addTag = (id: string) => setChosen((c) => (c.includes(id) ? c : [...c, id]));

  const finishHash = (id: string) => {
    const el = ta.current;
    if (!el || !hash) return;
    const caret = el.selectionStart;
    let before = draft.slice(0, hash.start);
    let after = draft.slice(caret);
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
    try {
      const t = await props.onCreateTag(name);
      finishHash(t.id);
    } catch (e) {
      setError(message(e));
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
    body: draft,
    tags: chosen,
    attachments: ready.map((f) => f.att!.id),
    replyTo: !editing && context?.kind === "reply" ? context.post.id : "",
    repostOf: !editing && context?.kind === "retweet" ? context.post.id : "",
  };
    try {
      if (editing) {
        const post = await Posts.update(editing.id, input);
        files.forEach((f) => f.preview?.startsWith("blob:") && URL.revokeObjectURL(f.preview));
        props.onSaved?.(post);
        return;
      }
      const post = await Posts.create(input);
      files.forEach((f) => f.preview?.startsWith("blob:") && URL.revokeObjectURL(f.preview));
      setDraft("");
      setFiles([]);
      setHash(null);
      setChosen(viewTag ? [viewTag.id] : []);
      props.onClearContext?.();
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
      props.onClearContext();
      return;
    }
    if (e.key === "Enter" && !e.shiftKey) {
      e.preventDefault();
      send();
    }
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
      {hash && (hashItems.length || hashCreate) ? (
        <div class="pop above">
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
        {context && !editing ? (
          <div class="context">
            <span class="what">
              <Glyph d={context.kind === "reply" ? REPLY_ICON : RETWEET_ICON} size={13} />
              {context.kind === "reply" ? "Replying to" : "Retweeting"}
            </span>
            <span class="snip">{snippet(context.post)}</span>
            {props.onClearContext ? (
              <button class="x" aria-label={context.kind === "reply" ? "Don’t reply" : "Don’t retweet"} title="Cancel (Esc)" onClick={props.onClearContext}>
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
                  <span class="file-name" style={{ fontSize: "13px" }}>{f.name}</span>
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
        <label for={editing ? `edit-${editing.id}` : "draft"} class="sr">
          {editing ? "Edit post" : "New post"}
        </label>
        <textarea
          id={editing ? `edit-${editing.id}` : "draft"}
          ref={(el) => {
            ta.current = el;
            const r = props.inputRef as { current: HTMLTextAreaElement | null } | null;
            if (r && typeof r === "object") r.current = el;
          }}
          rows={1}
          placeholder={
            editing
              ? editing.repostOf && editing.repostOf !== "deleted"
                ? "Add a comment, or leave it empty for a plain retweet"
                : "Write something, or keep an attachment"
              : context?.kind === "reply"
                ? "Write your reply…"
                : context?.kind === "retweet"
                  ? "Add a comment, or press Enter to retweet"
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
          onBlur={() => setTimeout(() => setHash(null), 120)}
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
          {chosen.map((id) => {
            const t = byId.get(id);
            if (!t) return null;
            return (
              <span key={id} class="chip">
                <Tile tag={t} size={24} soft />
                {t.name}
                <button aria-label={`Remove tag ${t.name}`} onClick={() => setChosen((c) => c.filter((x) => x !== id))}>
                  <svg width="9" height="9" viewBox="0 0 10 10" aria-hidden="true">
                    <path d="M2 2l6 6M8 2l-6 6" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" />
                  </svg>
                </button>
              </span>
            );
          })}
          {/* The menu opens just above the button that opens it. */}
          <span class="tag-anchor">
            <button class="tool dashed" aria-expanded={menu} onMouseDown={(e) => menu && e.stopPropagation()} onClick={() => setMenu(!menu)}>
              <svg width="13" height="13" viewBox="0 0 14 14" aria-hidden="true">
                <path d="M5 1.5L3.5 12.5M10.5 1.5L9 12.5M1.5 4.5h11M1 9.5h11" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" />
              </svg>
              {chosen.length ? "Tag" : "Add tag"}
            </button>
            {menu ? (
              <TagMenu
                class="above"
                title="Tags for this post"
                tags={tags}
                selected={chosen}
                onToggle={(id) => setChosen((c) => (c.includes(id) ? c.filter((x) => x !== id) : [...c, id]))}
                onCreate={(name) => props.onCreateTag(name).then((t) => addTag(t.id), (e) => setError(message(e)))}
                onClose={() => setMenu(false)}
              />
            ) : null}
          </span>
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
              aria-label={context?.kind === "reply" ? "Reply" : context?.kind === "retweet" ? "Retweet" : "Post"}
              title={(context?.kind === "reply" ? "Reply" : context?.kind === "retweet" ? "Retweet" : "Post") + " (Enter)"}
              disabled={empty || over || busy || sending}
              onClick={send}
            >
              {context?.kind === "retweet" && !draft.trim() && !ready.length ? (
                <svg width="16" height="16" viewBox="0 0 16 16" aria-hidden="true">
                  <path d={RETWEET_ICON} stroke="currentColor" stroke-width="1.7" fill="none" stroke-linecap="round" stroke-linejoin="round" />
                </svg>
              ) : (
                <svg width="16" height="16" viewBox="0 0 16 16" aria-hidden="true">
                  <path d="M8 13V3M3.5 7.5L8 3l4.5 4.5" stroke="currentColor" stroke-width="1.9" fill="none" stroke-linecap="round" stroke-linejoin="round" />
                </svg>
              )}
            </button>
          )}
        </div>
      </div>
    </div>
  );
  return editing ? box : <div class="composer-wrap">{box}</div>;
}
