// A small Markdown renderer for posts: paragraphs, > quotes, - and 1. lists,
// ``` code blocks, and inline **bold**, *italic*, `code` and links. It builds
// elements, never HTML strings, so a post can't inject markup.
import type { ComponentChildren } from "preact";

type Block =
  | { t: "p"; text: string }
  | { t: "quote"; text: string }
  | { t: "ul" | "ol"; items: string[] }
  | { t: "code"; text: string };

function parse(src: string): Block[] {
  const out: Block[] = [];
  let para: string[] | null = null;
  let list: { t: "ul" | "ol"; items: string[] } | null = null;
  let code: string[] | null = null;
  const endPara = () => {
    if (para) out.push({ t: "p", text: para.join("\n") });
    para = null;
  };
  const endList = () => {
    if (list) out.push(list);
    list = null;
  };
  for (const line of src.split("\n")) {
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
    const q = /^>\s?(.*)$/.exec(line);
    if (q) {
      endPara();
      endList();
      const last = out[out.length - 1];
      if (last && last.t === "quote") last.text += "\n" + q[1];
      else out.push({ t: "quote", text: q[1] ?? "" });
      continue;
    }
    const li = /^\s*(?:([-*•])|(\d+)[.)])\s+(.*)$/.exec(line);
    if (li) {
      endPara();
      const t = li[1] ? "ul" : "ol";
      if (!list || list.t !== t) {
        endList();
        list = { t, items: [] };
      }
      list.items.push(li[3] ?? "");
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
  endPara();
  endList();
  return out;
}

const INLINE = /(`[^`\n]+`|\*\*[^*\n]+\*\*|\*[^*\s][^*\n]*\*|\[[^\]\n]+\]\(https?:\/\/[^\s)]+\)|https?:\/\/[^\s<]+[^\s<.,;:!?)\]'"])/g;

function inline(text: string): ComponentChildren[] {
  const out: ComponentChildren[] = [];
  let last = 0;
  for (const m of text.matchAll(INLINE)) {
    const s = m[0];
    const i = m.index ?? 0;
    if (i > last) out.push(text.slice(last, i));
    if (s.startsWith("`")) out.push(<code>{s.slice(1, -1)}</code>);
    else if (s.startsWith("**")) out.push(<strong>{s.slice(2, -2)}</strong>);
    else if (s.startsWith("*")) out.push(<em>{s.slice(1, -1)}</em>);
    else if (s.startsWith("[")) {
      const lm = /^\[([^\]]+)\]\((.+)\)$/.exec(s);
      out.push(
        <a href={lm?.[2]} target="_blank" rel="noreferrer">
          {lm?.[1]}
        </a>,
      );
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

export function Markdown({ text }: { text: string }) {
  const blocks = parse(text);
  if (!blocks.length) return null;
  return (
    <div class="md">
      {blocks.map((b, i) => {
        switch (b.t) {
          case "p":
            return <p key={i}>{inline(b.text)}</p>;
          case "quote":
            return <blockquote key={i}>{inline(b.text)}</blockquote>;
          case "code":
            return (
              <pre key={i}>
                <code>{b.text}</code>
              </pre>
            );
          case "ul":
            return <ul key={i}>{b.items.map((it, j) => <li key={j}>{inline(it)}</li>)}</ul>;
          case "ol":
            return <ol key={i}>{b.items.map((it, j) => <li key={j}>{inline(it)}</li>)}</ol>;
        }
      })}
    </div>
  );
}
