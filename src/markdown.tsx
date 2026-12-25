// A small Markdown renderer for posts: paragraphs, > quotes, - and 1. lists
// with - [ ] tasks, ``` code blocks, and inline **bold**, *italic*, `code`
// and links, among them links to posts, tori://post/<id>. Articles also have
// # headings and --- rules. It builds elements, never HTML strings, so a
// post can't inject markup. Articles place their pictures and videos too,
// alone or in sets (see media.tsx).
import type { ComponentChildren } from "preact";
import { useState } from "preact/hooks";
import { MediaFigure, MediaSet, UPLOADING, Uploading, refOf, setClose, setOpen, type MediaHost, type Ref } from "./media";

/** A list item; a task's has done, and the line of the body it is on. */
type Item = { text: string; done?: boolean; line: number; children: ListBlock[] };
/** A list and the items in it, with any lists nested under its items. A
 * numbered list that doesn't start at 1 has the number it starts at. */
type ListBlock = { t: "ul" | "ol"; items: Item[]; start?: number };

type Block =
  | { t: "p"; text: string }
  | { t: "quote"; text: string }
  | ListBlock
  | { t: "code"; text: string }
  | { t: "h"; level: 1 | 2 | 3; text: string }
  | { t: "hr" }
  | { t: "media"; ref: Ref }
  | { t: "set"; refs: Ref[]; rows: number[] | null }
  | { t: "uploading" };

/** How far a line is indented, with a tab counting as two spaces. */
export const indentWidth = (s: string) =>
  [...s].reduce((n, c) => n + (c === "\t" ? 2 : 1), 0);

export function parse(src: string, article = false): Block[] {
  const out: Block[] = [];
  let para: string[] | null = null;
  // The open lists, outermost first. Each knows the item that owns it.
  let lists: { indent: number; list: ListBlock; owner: Item | null; last: Item | null }[] = [];
  let code: string[] | null = null;
  // The set being read, with the lines in it that aren't pictures.
  let set: { refs: Ref[]; rows: number[] | null } | null = null;
  const endSet = () => {
    if (set) out.push({ t: "set", ...set });
    set = null;
  };
  const endPara = () => {
    if (para) out.push({ t: "p", text: para.join("\n") });
    para = null;
  };
  const endList = () => {
    lists = [];
  };
  const lines = src.split("\n");
  for (let n = 0; n < lines.length; n++) {
    const line = lines[n]!;
    if (code) {
      if (line.trim().startsWith("```")) {
        out.push({ t: "code", text: code.join("\n") });
        code = null;
      } else code.push(line);
      continue;
    }
    if (line.trim().startsWith("```")) {
      endPara();
      endList();
      code = [];
      continue;
    }
    if (article && set) {
      if (setClose(line)) endSet();
      else {
        const r = refOf(line, true);
        if (r) set.refs.push(r);
        else if (UPLOADING.test(line.trim())) {
          endSet();
          out.push({ t: "uploading" });
          set = { refs: [], rows: null };
        }
      }
      continue;
    }
    if (article) {
      const open = setOpen(line);
      const r = open ? null : refOf(line);
      if (open || r || UPLOADING.test(line.trim())) {
        endPara();
        endList();
        if (open) set = { refs: [], rows: open.rows };
        else out.push(r ? { t: "media", ref: r } : { t: "uploading" });
        continue;
      }
    }
    const h = article ? /^(#{1,3})\s+(.*)$/.exec(line) : null;
    if (h) {
      endPara();
      endList();
      out.push({ t: "h", level: h[1]!.length as 1 | 2 | 3, text: h[2]!.trim() });
      continue;
    }
    if (article && /^\s*([-*_])(\s*\1){2,}\s*$/.test(line)) {
      endPara();
      endList();
      out.push({ t: "hr" });
      continue;
    }
    const q = /^>\s?(.*)$/.exec(line);
    if (q) {
      endPara();
      endList();
      const last = out[out.length - 1];
      if (last && last.t === "quote") last.text += "\n" + q[1];
      else out.push({ t: "quote", text: q[1] ?? "" });
      continue;
    }
    const li = /^(\s*)(?:([-*•])|(\d+)[.)])\s+(.*)$/.exec(line);
    if (li) {
      endPara();
      const indent = indentWidth(li[1] ?? "");
      const t: "ul" | "ol" = li[2] ? "ul" : "ol";
      const text = li[4] ?? "";
      const task = /^\[([ xX])\](?:\s+(.*))?$/.exec(text);
      const item: Item = task
        ? { text: task[2] ?? "", done: task[1] !== " ", line: n, children: [] }
        : { text, line: n, children: [] };
      const newList = (): ListBlock => {
        const start = Number(li[3] ?? 1);
        return start === 1 ? { t, items: [item] } : { t, items: [item], start };
      };
      let top = lists[lists.length - 1];
      if (!top) {
        const list = newList();
        out.push(list);
        lists.push({ indent, list, owner: null, last: item });
      } else if (indent > top.indent) {
        // A deeper line nests its list under the item just above.
        const owner = top.last!;
        const list = newList();
        owner.children.push(list);
        lists.push({ indent, list, owner, last: item });
      } else {
        while (lists.length > 1 && indent < lists[lists.length - 1]!.indent) lists.pop();
        top = lists[lists.length - 1]!;
        if (indent > top.indent) {
          const owner = top.last!;
          const list = newList();
          owner.children.push(list);
          lists.push({ indent, list, owner, last: item });
        } else if (t !== top.list.t) {
          // A different marker starts a new list beside the old one.
          const list = newList();
          if (top.owner) top.owner.children.push(list);
          else out.push(list);
          lists[lists.length - 1] = { indent: top.indent, list, owner: top.owner, last: item };
        } else {
          top.list.items.push(item);
          top.last = item;
        }
      }
      continue;
    }
    if (!line.trim()) {
      endPara();
      endList();
      continue;
    }
    endList();
    (para ??= []).push(line);
  }
  if (code) out.push({ t: "code", text: (code as string[]).join("\n") });
  endSet();
  endPara();
  endList();
  return out;
}

/** The agents a post can mention, @name, which show as mentions. */
let mentionable = new Set<string>();
export function setMentionable(names: string[]) {
  mentionable = new Set(names);
}

const INLINE =
  /(`[^`\n]+`|(?<![\w@./\\-])@[a-zA-Z0-9][a-zA-Z0-9_-]*|\*\*[^*\n]+\*\*|\*[^*\s][^*\n]*\*|\[[^\]\n]+\]\((?:https?:\/\/[^\s)]+|tori:\/\/post\/p_[0-9a-zA-Z][0-9a-zA-Z_-]{0,60}[0-9a-zA-Z])\)|https?:\/\/[^\s<]+[^\s<.,;:!?)\]'"]|tori:\/\/post\/p_[0-9a-zA-Z][0-9a-zA-Z_-]{0,60}[0-9a-zA-Z])/g;

/** A link to a post opens its thread here; the page never navigates to it. */
function postLink(href: string, label: ComponentChildren, onOpenPost?: (id: string) => void) {
  const id = href.slice("tori://post/".length);
  if (!onOpenPost) return label;
  return (
    <a
      href={href}
      class="post-link"
      title="Open the post"
      onClick={(e) => {
        e.preventDefault();
        onOpenPost(id);
      }}
    >
      {label}
    </a>
  );
}

function inlineOf(text: string, onOpenPost?: (id: string) => void, inList = false): ComponentChildren[] {
  const out: ComponentChildren[] = [];
  let last = 0;
  for (const m of text.matchAll(INLINE)) {
    const s = m[0];
    const i = m.index ?? 0;
    if (i > last) out.push(text.slice(last, i));
    if (s.startsWith("`")) out.push(<code>{s.slice(1, -1)}</code>);
    else if (s.startsWith("@")) {
      const name = s.slice(1).toLowerCase();
      out.push(mentionable.has(name) ? <span class="mention" title={`Agent @${name}`}>{s}</span> : s);
    } else if (s.startsWith("**")) out.push(<strong>{s.slice(2, -2)}</strong>);
    else if (s.startsWith("*")) out.push(<em>{s.slice(1, -1)}</em>);
    else if (s.startsWith("[")) {
      const lm = /^\[([^\]]+)\]\((.+)\)$/.exec(s);
      if (lm?.[2]?.startsWith("tori:")) out.push(postLink(lm[2], lm[1], onOpenPost));
      else if (inList) out.push(lm?.[1]);
      else
        out.push(
          <a href={lm?.[2]} target="_blank" rel="noreferrer">
            {lm?.[1]}
          </a>,
        );
    } else if (s.startsWith("tori:")) {
      // The card under the text shows which.
      out.push(postLink(s, "Post", onOpenPost));
    } else if (inList) {
      out.push(s);
    } else {
      const shown = s.replace(/^https?:\/\/(www\.)?/, "");
      out.push(
        <a href={s} target="_blank" rel="noreferrer" title={s}>
          {shown.length > 48 ? shown.slice(0, 46) + "…" : shown}
        </a>,
      );
    }
    last = i + s.length;
  }
  if (last < text.length) out.push(text.slice(last));
  return out;
}

const POST_LINK = /tori:\/\/post\/(p_[0-9a-zA-Z][0-9a-zA-Z_-]{0,60}[0-9a-zA-Z])/g;

/**
 * The posts a post's text links to, each once, in the order it first names
 * them. Links in code, a ``` block or a `span`, are code. It reads them as
 * postLinks in links.go does.
 */
export function postLinks(src: string) {
  const out: string[] = [];
  if (!src.includes("tori://post/")) return out;
  let code = false;
  for (const line of src.split("\n")) {
    if (line.trim().startsWith("```")) {
      code = !code;
      continue;
    }
    if (code || !line.includes("tori://post/")) continue;
    for (const m of line.replace(/`[^`\n]+`/g, "").matchAll(POST_LINK)) if (!out.includes(m[1]!)) out.push(m[1]!);
  }
  return out;
}

/**
 * A post's text with the lines that are only a link to one of ids made
 * blank, as those posts show as cards instead. Every other line keeps its
 * place, so tasks keep their line numbers.
 */
function withoutLinkLines(src: string, ids: string[]) {
  let code = false;
  return src
    .split("\n")
    .map((line) => {
      if (line.trim().startsWith("```")) code = !code;
      const m = code ? null : /^tori:\/\/post\/(\S+)$/.exec(line.trim());
      return m && ids.includes(m[1]!) ? "" : line;
    })
    .join("\n");
}

/** How many tasks a post's text has left to tick, as it shows them. */
export function openTasks(src: string) {
  const count = (list: ListBlock): number =>
    list.items.reduce((n, it) => n + (it.done === false ? 1 : 0) + it.children.reduce((m, c) => m + count(c), 0), 0);
  let n = 0;
  for (const b of parse(src)) if (b.t === "ul" || b.t === "ol") n += count(b);
  return n;
}

/** Where a long post is cut in a timeline: how many of its paragraphs and
 * list items show, and how many lines of the last one. */
export type Fold = { count: number; lines: number };

const FOLD_LINES = 12;
// Showing this little more isn't worth a click.
const FOLD_SLACK = 5;

/** About how many lines a text takes, where a Chinese character is as wide as two Latin ones. */
const linesOf = (text: string, width: number) =>
  text.split("\n").reduce((sum, line) => {
    let units = 0;
    for (const c of line) units += c.codePointAt(0)! >= 0x2e80 ? 2 : 1;
    return sum + Math.max(1, Math.ceil(units / width));
  }, 0);

/** Where to cut a post in a timeline, as the iPhone app does (BodyText.swift),
 * or null when it is short enough to show whole. */
export function foldOf(blocks: Block[], wide: boolean): Fold | null {
  const width = wide ? 84 : 42;
  const heights: number[] = [];
  const add = (list: ListBlock) => {
    for (const it of list.items) {
      heights.push(linesOf(it.text, width));
      it.children.forEach(add);
    }
  };
  for (const b of blocks) {
    if (b.t === "ul" || b.t === "ol") add(b);
    else heights.push("text" in b ? linesOf(b.text, width) : 1);
  }
  if (heights.reduce((a, b) => a + b, 0) <= FOLD_LINES + FOLD_SLACK) return null;
  let left = FOLD_LINES;
  let count = 0;
  for (const height of heights) {
    count++;
    if (height >= left) break;
    left -= height;
  }
  return { count, lines: Math.max(1, left) };
}

/**
 * Post text. With onToggle, tasks can be ticked: it gets the line of the
 * body the task is on and whether it is now done. onOpenPost opens the post
 * a post link names. A line that is only a link to one of cards is left
 * out: that post shows as a card under the text. An article's text also has
 * headings and rules. With fold, a long post is cut short, under a button
 * that calls onExpand: "wide" or "narrow", for the column it is in.
 */
export function Markdown({
  text,
  onToggle,
  onOpenPost,
  cards,
  article,
  inList,
  host,
  fold,
  onExpand,
}: {
  text: string;
  onToggle?: (line: number, done: boolean) => void;
  onOpenPost?: (id: string) => void;
  cards?: string[];
  article?: boolean;
  /** The list leaves external links to the reader. */
  inList?: boolean;
  /** An article's attachments, which its text places. */
  host?: MediaHost;
  fold?: "wide" | "narrow";
  onExpand?: () => void;
}) {
  const media = host ?? { files: new Map() };
  const inline = (s: string) => inlineOf(s, onOpenPost, inList);
  const blocks = parse(cards?.length ? withoutLinkLines(text, cards) : text, article);
  if (!blocks.length) return null;
  const cut = fold ? foldOf(blocks, fold === "wide") : null;
  // The paragraphs and list items so far, to stop where the post is cut.
  let shown = 0;
  const past = () => !!cut && shown >= cut.count;
  /** What the next one takes to show only its first lines, if it is the last. */
  const clamp = (cls = "") => {
    const last = !!cut && ++shown === cut.count;
    return { class: (cls + (last ? " clamp" : "")).trim() || undefined, style: last ? { "--lines": String(cut.lines) } : undefined };
  };
  const list = (b: ListBlock, key: string | number): ComponentChildren => {
    if (past()) return null;
    const List = b.t;
    const tasks = b.items.every((it) => it.done !== undefined);
    return (
      <List
        key={key}
        class={tasks ? "tasks" : undefined}
        start={b.start}
        style={b.start === undefined ? undefined : { counterReset: `item ${b.start - 1}` }}
      >
        {b.items.map((it) => {
          if (past()) return null;
          // The text is in a box of its own: WebKit doesn't paint search
          // highlights in text next to a block, such as a nested list.
          const row = it.done === undefined ? (
            <div {...clamp()}>{inline(it.text)}</div>
          ) : (
            <div class="task-row">
              {inList && !onToggle ? (
                <span>{it.done ? "☑" : "☐"}</span>
              ) : (
                <input
                  type="checkbox"
                  checked={it.done}
                  disabled={!onToggle}
                  aria-label={it.text || "Task"}
                  onChange={(e) => onToggle?.(it.line, e.currentTarget.checked)}
                />
              )}
              <span {...clamp("task-text")}>{inline(it.text)}</span>
            </div>
          );
          return (
            <li key={it.line} class={it.done === undefined ? undefined : "task" + (it.done ? " done" : "")}>
              {row}
              {it.children.map((c, j) => list(c, `${it.line}-${j}`))}
            </li>
          );
        })}
      </List>
    );
  };
  return (
    <div class={"md" + (article ? " article" : "")}>
      {blocks.map((b, i) => {
        if (past()) return null;
        switch (b.t) {
          case "h": {
            // The article's title is its h1, so its headings start at h2.
            const H = (["h2", "h3", "h4"] as const)[b.level - 1]!;
            return <H key={i} {...clamp()}>{inline(b.text)}</H>;
          }
          case "hr":
            clamp();
            return <hr key={i} />;
          case "media":
            clamp();
            return <MediaFigure key={i} r={b.ref} host={media} />;
          case "set":
            clamp();
            return <MediaSet key={i} refs={b.refs} rows={b.rows} host={media} />;
          case "uploading":
            clamp();
            return <Uploading key={i} />;
          case "p":
            return <p key={i} {...clamp()}>{inline(b.text)}</p>;
          case "quote":
            return (
              <blockquote key={i}>
                <span {...clamp()}>{inline(b.text)}</span>
              </blockquote>
            );
          case "code":
            return (
              <pre key={i}>
                <code {...clamp()}>{b.text}</code>
              </pre>
            );
          case "ul":
          case "ol":
            return list(b, i);
        }
      })}
      {cut ? (
        <button type="button" class="show-more" onClick={onExpand}>
          Show More
        </button>
      ) : null}
    </div>
  );
}

/** Post text that opens in place, once its "Show More" is clicked. */
export function FoldingMarkdown({ fold, ...props }: Omit<Parameters<typeof Markdown>[0], "onExpand">) {
  const [expanded, setExpanded] = useState(false);
  return <Markdown {...props} fold={expanded ? undefined : fold} onExpand={() => setExpanded(true)} />;
}
