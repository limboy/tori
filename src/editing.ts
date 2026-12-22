// Edits to a text field that ⌘Z can take back. Setting a field's value drops
// its undo history, so these type the change in instead.
import { indentWidth } from "./markdown";
import { wrap, type Edit } from "./media";

/** Replaces part of a field's text as if it were typed; its input handler runs at once. */
export function replaceText(el: HTMLTextAreaElement, start: number, end: number, text: string) {
  el.focus();
  el.setSelectionRange(start, end);
  if (start === end && !text) return;
  if (document.execCommand(text ? "insertText" : "delete", false, text)) return;
  el.setRangeText(text, start, end, "end");
  el.dispatchEvent(new InputEvent("input", { bubbles: true }));
}

/** The part of a text an edit changes, and what it puts there. */
export function changeOf(before: string, after: string) {
  const most = Math.min(before.length, after.length);
  let start = 0;
  while (start < most && before[start] === after[start]) start++;
  let tail = 0;
  while (tail < most - start && before[before.length - 1 - tail] === after[after.length - 1 - tail]) tail++;
  return { start, end: before.length - tail, text: after.slice(start, after.length - tail) };
}

/** Makes an edit in a field, then selects what it asks for. */
export function applyEdit(el: HTMLTextAreaElement, edit: Edit) {
  const c = changeOf(el.value, edit.text);
  replaceText(el, c.start, c.end, c.text);
  el.setSelectionRange(edit.start, edit.end);
}

const MARKS: Record<string, [string, string, string]> = {
  b: ["**", "**", "bold"],
  i: ["*", "*", "italic"],
  k: ["[", "](https://)", "link text"],
};

/** The edit ⌘B, ⌘I or ⌘K makes, or null for any other key. */
export function markFor(e: KeyboardEvent) {
  if (!(e.metaKey || e.ctrlKey) || e.shiftKey || e.altKey) return null;
  const m = MARKS[e.key.toLowerCase()];
  return m ? (s: string, start: number, end: number) => wrap(s, start, end, ...m) : null;
}

/** Whether a line that starts at a place in a text is in a code block. */
const inCode = (s: string, start: number) =>
  s.slice(0, start).split("\n").filter((l) => l.trim().startsWith("```")).length % 2 === 1;

/**
 * What a new line does at a place in a list or a quote: it starts the next
 * item, numbered and with an empty checkbox as the one above; on an item
 * left empty, it ends the list. Null anywhere else, for a plain new line.
 */
export function continueLine(s: string, at: number): Edit | null {
  const start = s.lastIndexOf("\n", at - 1) + 1;
  const next = s.indexOf("\n", at);
  const end = next < 0 ? s.length : next;
  const line = s.slice(start, end);
  const m = /^(\s*)(?:([-*•])|(\d{1,9})([.)]))(\s+)(\[[ xX]\]\s+)?/.exec(line) ?? /^>\s?/.exec(line);
  if (!m || at < start + m[0].length) return null;
  // Lines of a code block are code.
  if (inCode(s, start)) return null;
  if (!line.slice(m[0].length).trim()) return { text: s.slice(0, start) + s.slice(end), start, end: start };
  const mark = m[0].startsWith(">")
    ? "> "
    : `${m[1]}${m[2] ?? `${Number(m[3]) + 1}${m[4]}`}${m[5]}${m[6] ? "[ ] " : ""}`;
  const text = s.slice(0, at) + "\n" + mark + s.slice(at);
  const caret = at + 1 + mark.length;
  return { text, start: caret, end: caret };
}

const STEP = 2;
const ITEM = /^\s*(?:[-*•]|\d+[.)])\s/;
const indentOf = (line: string) => /^\s*/.exec(line)![0];

/**
 * How far Tab, or with `back` Shift-Tab, moves the list item on a line: in
 * under the item above it, or out beside the item it is under. 0 when it
 * has nowhere to go.
 */
function nestBy(lines: string[], at: number, back: boolean) {
  const from = indentWidth(indentOf(lines[at]!));
  let child = from + STEP;
  // Only an unbroken run of items is one list.
  for (let i = at - 1; i >= 0 && ITEM.test(lines[i]!); i--) {
    const w = indentWidth(indentOf(lines[i]!));
    if (back) {
      if (w < from) return w - from;
    } else if (w > from) child = w;
    else return w === from ? child - from : 0;
  }
  return back ? -from : 0;
}

/**
 * What Tab does in a text, or Shift-Tab with `back`. In a list it nests the
 * items selected, with those under them, or moves them back out. Elsewhere
 * it indents: at the caret, or every line selected. Null when Shift-Tab has
 * no indent to take away outside a list, which leaves the field instead.
 */
export function indent(s: string, start: number, end: number, back: boolean): Edit | null {
  const lines = s.split("\n");
  const lineAt = (i: number) => s.slice(0, i).split("\n").length - 1;
  const first = lineAt(start);
  // A selection that ends where a line starts doesn't take that line in.
  let last = lineAt(end > start && s[end - 1] === "\n" ? end - 1 : end);
  const lineStart = s.lastIndexOf("\n", start - 1) + 1;
  const picked = lines.slice(first, last + 1);
  const list = !inCode(s, lineStart) && picked.every((l) => ITEM.test(l));

  if (!list && !back && start === end) {
    const at = start + STEP;
    return { text: s.slice(0, start) + " ".repeat(STEP) + s.slice(end), start: at, end: at };
  }
  const by = list ? nestBy(lines, first, back) : back ? -STEP : STEP;
  if (list) {
    const top = indentWidth(indentOf(lines[first]!));
    while (last + 1 < lines.length && ITEM.test(lines[last + 1]!) && indentWidth(indentOf(lines[last + 1]!)) > top) last++;
  }

  let [a, b] = [start, end];
  let pos = lineStart;
  for (let i = first; i <= last; i++) {
    const line = lines[i]!;
    const old = indentOf(line);
    if (by && line.trim()) {
      const next = " ".repeat(Math.max(0, indentWidth(old) + by));
      const grew = next.length - old.length;
      lines[i] = next + line.slice(old.length);
      // The selection stays on the same words, or at the start of its line.
      if (start > pos || (start === pos && start === end)) a = Math.max(a + grew, i === first ? pos : 0);
      if (end > pos || (end === pos && start === end)) b += grew;
    }
    pos += line.length + 1;
  }
  const text = lines.join("\n");
  if (text === s && back && !list) return null;
  return { text, start: a, end: Math.max(a, b) };
}

/** The edit Tab or Shift-Tab makes, or null for any other key. */
export function indentFor(e: KeyboardEvent) {
  if (e.key !== "Tab" || e.metaKey || e.ctrlKey || e.altKey) return null;
  return (s: string, start: number, end: number) => indent(s, start, end, e.shiftKey);
}
