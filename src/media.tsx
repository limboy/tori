// Pictures and videos in an article. They are the post's attachments, and
// its text places them, by id:
//
//   ![A caption](tori://file/a_…)      one picture or video, in its own paragraph
//
//   :::gallery                         a set, read across as a strip
//   tori://file/a_…
//   ![A caption](tori://file/a_…)
//   :::
//
//   :::collage layout="1-3"            a set as proportional rows: 1 to 3 to a
//   …                                  row, the last count repeating
//   :::
//
// Each shows at the size its shape suits: a landscape as wide as the text,
// a portrait narrowed so it stands no taller than most of the window.
import { useEffect, useState } from "preact/hooks";
import { Files, type Attachment } from "./mygo";
import { isVideo, sizeLabel } from "./composer";
import type { MediaItem } from "./lightbox";
import { Video } from "./video";

export const FILE_REF = "tori://file/";
const ID = "a_[0-9a-zA-Z][0-9a-zA-Z_-]{0,60}[0-9a-zA-Z]";

/** One picture or video, as the text names it. */
export type Ref = { id: string; caption: string };

/** What the editor writes while a file is still being added. */
export const UPLOADING = /^!\[Adding…#\d+\]\(\)$/;
export const uploadToken = (n: number) => `![Adding…#${n}]()`;

const MEDIA_LINE = new RegExp(String.raw`^!\[([^\]\n]*)\]\(${FILE_REF.replace(/\//g, "\\/")}(${ID})\)$`);
const BARE_LINE = new RegExp(String.raw`^${FILE_REF.replace(/\//g, "\\/")}(${ID})$`);
const SET_OPEN = /^:::\s*(gallery|collage)(?:\s+layout="([^"\n]*)")?\s*$/;
const SET_CLOSE = /^:::\s*$/;

/** A line that is only a picture or video: written out, or bare in a set. */
export function refOf(line: string, inSet = false): Ref | null {
  const t = line.trim().replace(/^[-*]\s+/, "");
  const m = MEDIA_LINE.exec(t);
  if (m) return { id: m[2]!, caption: m[1]!.trim() };
  const b = inSet ? BARE_LINE.exec(t) : null;
  return b ? { id: b[1]!, caption: "" } : null;
}

/** The opening line of a set: a strip, or rows of so many to a row. */
export function setOpen(line: string): { rows: number[] | null } | null {
  const m = SET_OPEN.exec(line.trim());
  if (!m) return null;
  if (m[1] === "gallery") return { rows: null };
  return { rows: /^[123](-[123])*$/.test(m[2] ?? "") ? m[2]!.split("-").map(Number) : [1, 3] };
}
export const setClose = (line: string) => SET_CLOSE.test(line.trim());

/** The files an article's text places, each once, in order. Code is code. */
export function mediaRefs(src: string): string[] {
  const out: string[] = [];
  if (!src.includes(FILE_REF)) return out;
  let code = false;
  let inSet = false;
  for (const line of src.split("\n")) {
    if (line.trim().startsWith("```")) code = !code;
    if (code) continue;
    if (setOpen(line)) inSet = true;
    else if (inSet && setClose(line)) inSet = false;
    const r = refOf(line, inSet);
    if (r && !out.includes(r.id)) out.push(r.id);
  }
  return out;
}

/** An article's text without its pictures, sets and set marks: what is read. */
export const withoutMedia = (src: string) =>
  src
    .split("\n")
    .filter((l) => !refOf(l, true) && !setOpen(l) && !setClose(l) && !UPLOADING.test(l.trim()))
    .join("\n");

/** What showing media needs from the page around it. */
export type MediaHost = {
  files: Map<string, Attachment>;
  /** Opens a picture in the viewer, among the others of the text. */
  onOpenImage?: (url: string, source?: HTMLElement | null) => void;
  /** Opens a video in the viewer, zooming out from its thumbnail. */
  onOpenVideo?: (item: MediaItem) => void;
  /** Keeps a size learned as a file loads, for laying it out next time. */
  onSize?: (id: string, w: number, h: number) => void;
};

/** The tallest one picture or video stands, in CSS pixels. */
const TALL = 560;

// Sizes learned as files load, before the post they are on is read again:
// a set lays itself out by them as soon as they are known.
const learned = new Map<string, { w: number; h: number }>();
const listeners = new Set<() => void>();
export function learn(id: string, w: number, h: number) {
  if (learned.has(id)) return;
  learned.set(id, { w, h });
  listeners.forEach((f) => f());
}
/** Renders again when a size is learned. */
export function useLearned() {
  const [, bump] = useState(0);
  useEffect(() => {
    const f = () => bump((n) => n + 1);
    listeners.add(f);
    return () => void listeners.delete(f);
  }, []);
}

export const sized = (a?: Attachment) => (a?.width && a.height ? { w: a.width, h: a.height } : a ? (learned.get(a.id) ?? null) : null);

/** A picture, sized from what is known of it until it loads. */
function Picture({ a, host, cls, style }: { a: Attachment; host: MediaHost; cls: string; style?: Record<string, string> }) {
  const size = sized(a);
  return (
    <button
      class={cls}
      style={style}
      data-media-id={a.id}
      aria-label={`Open ${a.name}`}
      onClick={(e) => a.url && host.onOpenImage?.(a.url, e.currentTarget)}
    >
      <img
        src={a.url}
        alt={a.name}
        width={size?.w}
        height={size?.h}
        loading="lazy"
        decoding="async"
        onLoad={(e) => {
          const { naturalWidth: w, naturalHeight: h } = e.currentTarget;
          if (!w || !h || (w === a.width && h === a.height)) return;
          if (!a.width) learn(a.id, w, h);
          host.onSize?.(a.id, w, h);
        }}
      />
    </button>
  );
}

const DOC = "M3.5 1.5h5.3L12.5 5.2v9.3h-9zM8.7 1.7v3.6h3.6";
const FILE_ICONS: [RegExp, string][] = [
  [/^audio\//, "M2 6.5v3M5 4v8M8 2v12M11 5v6M14 6.5v3"],
  [/^application\/pdf$/, "M4.5 1.5h7a1.5 1.5 0 0 1 1.5 1.5v10a1.5 1.5 0 0 1-1.5 1.5h-7A1.5 1.5 0 0 1 3 13V3a1.5 1.5 0 0 1 1.5-1.5zM5.3 6.5l1-2.5 1 2.5M9 4.3h1.7M9 6.3h1.7M5.3 12l1.900-2.800 1.400 1.600.8-.8 1.3 2z"],
  [/zip|compressed/, DOC + "M6.5 3v1M6.5 5.5v1M6.5 8v1M5.7 10.5h1.6v2h-1.6z"],
  [/^text\//, DOC + "M5.5 8h5M5.5 10h5M5.5 12h3"],
];

/** A file that is neither picture nor video: a row that opens it elsewhere. */
export function FileRow({ a, onError }: { a: Attachment; onError?: (e: unknown) => void }) {
  const icon = FILE_ICONS.find(([mime]) => mime.test(a.mime))?.[1] ?? DOC;
  return (
    <button class="file" title="Open with the default app" onClick={() => Files.open(a.id).catch((e) => onError?.(e))}>
      <span class="file-icon">
        <svg width="24" height="24" viewBox="0 0 16 16" aria-hidden="true">
          <path d={icon} stroke="currentColor" stroke-width="1.1" fill="none" stroke-linecap="round" stroke-linejoin="round" />
        </svg>
      </span>
      <span class="file-text">
        <FileName name={a.name} />
        <span class="file-meta">{sizeLabel(a.size)}</span>
      </span>
    </button>
  );
}

/** A file's name, shortened in the middle so its extension stays in sight. */
function FileName({ name }: { name: string }) {
  const at = name.length > 24 ? name.length - 10 : name.length;
  return (
    <span class="file-name" title={name}>
      <span>{name.slice(0, at)}</span>
      {at < name.length ? <span>{name.slice(at)}</span> : null}
    </span>
  );
}

/** A long pasted text, folded until clicked. */
export function PastedText({ a, open, onToggle }: { a: Attachment; open: boolean; onToggle: () => void }) {
  return (
    <button class={"file pasted" + (open ? " open" : "")} aria-expanded={open} onClick={onToggle}>
      <span class="pasted-head">
        <svg width="20" height="18" viewBox="0 0 20 18" aria-hidden="true">
          <path d="M1 2h18M1 6.7h12M1 11.3h18M1 16h12" stroke="currentColor" stroke-width="1.3" fill="none" stroke-linecap="round" />
        </svg>
        <span class="file-name"><span>{a.name}</span></span>
        <svg class="pasted-chevron" width="12" height="12" viewBox="0 0 16 16" aria-hidden="true">
          <path d="M3 5.5l5 5 5-5" stroke="currentColor" stroke-width="2" fill="none" stroke-linecap="round" stroke-linejoin="round" />
        </svg>
      </span>
      <span class="pasted-text">{a.text}</span>
    </button>
  );
}

const Missing = () => <p class="media-missing">A file that is no longer here</p>;

/** One picture or video in its own paragraph, with its caption under it. */
export function MediaFigure({ r, host }: { r: Ref; host: MediaHost }) {
  useLearned();
  const a = host.files.get(r.id);
  const [bad, setBad] = useState(false);
  if (!a?.url) return <Missing />;
  const video = isVideo(a) && !bad;
  if (a.kind !== "image" && !video) return <FileRow a={a} />;
  const size = sized(a);
  return (
    <figure class="media">
      {video ? (
        <Video
          src={a.url}
          name={r.caption || a.name}
          width={a.width}
          height={a.height}
          maxW={2000}
          maxH={TALL}
          onError={() => setBad(true)}
          onSize={(w, h) => host.onSize?.(a.id, w, h)}
          onOpen={host.onOpenVideo}
        />
      ) : (
        <Picture
          a={a}
          host={host}
          cls="media-pic"
          // A portrait gives way in width before it passes TALL.
          style={size ? { width: `min(100%, ${size.w}px, ${(TALL * size.w) / size.h}px)`, aspectRatio: `${size.w} / ${size.h}` } : undefined}
        />
      )}
      {r.caption ? <figcaption>{r.caption}</figcaption> : null}
    </figure>
  );
}

/** One picture of a set, its caption laid over its foot. */
function SetItem({ r, host, style }: { r: Ref; host: MediaHost; style?: Record<string, string> }) {
  const a = host.files.get(r.id);
  if (!a?.url) return null;
  if (a.kind !== "image") return null;
  return (
    <figure class="media-item" style={style}>
      <Picture a={a} host={host} cls="media-pic" />
      {r.caption ? <figcaption>{r.caption}</figcaption> : null}
    </figure>
  );
}

/**
 * A set of pictures: a strip that scrolls across, or with rows, proportional
 * rows clipped as one. Its videos and other files show after it, each as it
 * would alone; a set of one is just a picture.
 */
export function MediaSet({ refs, rows, host }: { refs: Ref[]; rows: number[] | null; host: MediaHost }) {
  useLearned();
  const pics = refs.filter((r) => host.files.get(r.id)?.kind === "image" && host.files.get(r.id)?.url);
  const rest = refs.filter((r) => !pics.includes(r));
  const after = rest.map((r, i) => <MediaFigure key={"r" + i} r={r} host={host} />);
  if (pics.length <= 1) return <>{[...pics.map((r, i) => <MediaFigure key={i} r={r} host={host} />), ...after]}</>;
  const ratio = (r: Ref) => {
    const s = sized(host.files.get(r.id));
    return s ? s.w / s.h : 1.5;
  };
  if (!rows) {
    // A row of portraits needs more height than one of landscapes to show anything.
    const portrait = ratio(pics[0]!) < 1;
    return (
      <>
        <div class={"media-strip" + (portrait ? " portrait" : "")}>
          {pics.map((r, i) => (
            <SetItem key={i} r={r} host={host} style={{ aspectRatio: String(ratio(r)) }} />
          ))}
        </div>
        {after}
      </>
    );
  }
  const lines: Ref[][] = [];
  for (let i = 0, n = 0; i < pics.length; n++) {
    const count = rows[Math.min(n, rows.length - 1)]!;
    lines.push(pics.slice(i, i + count));
    i += count;
  }
  return (
    <>
      <div class="media-collage">
        {lines.map((line, i) => (
          // Equal heights, each picture as wide as its proportions ask.
          <div key={i} class="media-row" style={{ gridTemplateColumns: line.map((r) => `${ratio(r)}fr`).join(" ") }}>
            {line.map((r, j) => (
              // A row of one stands no taller than a landscape would.
              <SetItem key={j} r={r} host={host} style={{ aspectRatio: String(line.length === 1 ? Math.max(ratio(r), 1.2) : ratio(r)) }} />
            ))}
          </div>
        ))}
      </div>
      {after}
    </>
  );
}

export const Uploading = () => <p class="media-uploading">Adding…</p>;

/** The first picture an article places, for its card. */
export function coverOf(body: string, files: Attachment[]) {
  for (const id of mediaRefs(body)) {
    const a = files.find((f) => f.id === id);
    if (a?.kind === "image" && a.url) return a;
  }
  return undefined;
}

/** The pictures an article shows, in order, for the viewer to step through. */
export function imagesOf(body: string, files: Attachment[]) {
  const out: string[] = [];
  for (const id of mediaRefs(body)) {
    const a = files.find((f) => f.id === id);
    if (a?.kind === "image" && a.url) out.push(a.url);
  }
  return out;
}

// ---- Editing ----

/** A change to the text, and what to select after it. */
export type Edit = { text: string; start: number; end: number };

const lineStart = (s: string, i: number) => s.lastIndexOf("\n", i - 1) + 1;
const lineEnd = (s: string, i: number) => {
  const n = s.indexOf("\n", i);
  return n < 0 ? s.length : n;
};

/** Marks around the selection, or around a placeholder that ends up selected. */
export function wrap(s: string, start: number, end: number, before: string, after: string, placeholder: string): Edit {
  const inner = s.slice(start, end) || placeholder;
  const text = s.slice(0, start) + before + inner + after + s.slice(end);
  return { text, start: start + before.length, end: start + before.length + inner.length };
}

/** A mark at the start of each line the selection touches; off again if all have it. */
export function prefix(s: string, start: number, end: number, mark: string): Edit {
  const a = lineStart(s, start);
  const b = lineEnd(s, Math.max(start, end - (end > start && s[end - 1] === "\n" ? 1 : 0)));
  const lines = s.slice(a, b).split("\n");
  const all = lines.every((l) => l.startsWith(mark));
  const next = lines.map((l) => (all ? l.slice(mark.length) : mark + l.replace(/^(#{1,3}\s|>\s?|[-*]\s)/, ""))).join("\n");
  const text = s.slice(0, a) + next + s.slice(b);
  return { text, start: a, end: a + next.length };
}

/** Whether a place in the text is inside a set, between its marks. */
export function insideSet(s: string, at: number) {
  let open = false;
  for (const line of s.slice(0, lineStart(s, at)).split("\n")) {
    if (setOpen(line)) open = true;
    else if (open && setClose(line)) open = false;
  }
  return open;
}

/**
 * A block of lines at a place in the text, on lines of its own: after the
 * line the place is on, with a blank line either side unless inside a set,
 * where its lines join the set's.
 */
export function insertBlock(s: string, at: number, block: (inSet: boolean) => string): Edit {
  const inSet = insideSet(s, at);
  const line = lineStart(s, at) === at && !s.slice(at, lineEnd(s, at)).trim() ? at : lineEnd(s, at);
  const head = s.slice(0, line).replace(/\n*$/, "");
  const tail = s.slice(line).replace(/^\n*/, "");
  const sep = inSet ? "\n" : "\n\n";
  const body = block(inSet);
  const pre = head ? head + sep : "";
  const text = pre + body + (tail ? sep + tail : inSet ? "" : "\n");
  const end = pre.length + body.length;
  return { text, start: end, end };
}

/** A set's lines around the ones the selection touches, or around an example. */
export function wrapSet(s: string, start: number, end: number, kind: "gallery" | "collage"): Edit {
  const open = kind === "gallery" ? ":::gallery" : ':::collage layout="1-3"';
  if (insideSet(s, start)) return { text: s, start, end };
  const a = lineStart(s, start);
  const b = lineEnd(s, end);
  const chosen = s.slice(a, b);
  if (!chosen.trim()) return insertBlock(s, start, () => `${open}\n\n:::`);
  const block = `${open}\n${chosen}\n:::`;
  const text = s.slice(0, a) + block + s.slice(b);
  return { text, start: a + block.length, end: a + block.length };
}

/** A picture's or video's size, read from the file before it is added. */
export function measure(file: File, video: boolean): Promise<{ w: number; h: number } | null> {
  const url = URL.createObjectURL(file);
  return new Promise<{ w: number; h: number } | null>((resolve) => {
    const timer = setTimeout(() => resolve(null), 5000);
    const done = (w: number, h: number) => {
      clearTimeout(timer);
      resolve(w && h ? { w, h } : null);
    };
    if (video) {
      const v = document.createElement("video");
      v.preload = "metadata";
      v.muted = true;
      v.onloadedmetadata = () => done(v.videoWidth, v.videoHeight);
      v.onerror = () => done(0, 0);
      v.src = url;
    } else {
      const img = new Image();
      img.onload = () => done(img.naturalWidth, img.naturalHeight);
      img.onerror = () => done(0, 0);
      img.src = url;
    }
  }).finally(() => URL.revokeObjectURL(url));
}
