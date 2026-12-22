// Edits to a text field that ⌘Z can take back. Setting a field's value drops
// its undo history, so these type the change in instead.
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
  if (s.slice(0, start).split("\n").filter((l) => l.trim().startsWith("```")).length % 2) return null;
  if (!line.slice(m[0].length).trim()) return { text: s.slice(0, start) + s.slice(end), start, end: start };
  const mark = m[0].startsWith(">")
    ? "> "
    : `${m[1]}${m[2] ?? `${Number(m[3]) + 1}${m[4]}`}${m[5]}${m[6] ? "[ ] " : ""}`;
  const text = s.slice(0, at) + "\n" + mark + s.slice(at);
  const caret = at + 1 + mark.length;
  return { text, start: caret, end: caret };
}
