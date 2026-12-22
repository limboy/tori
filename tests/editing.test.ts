import { expect, test } from "bun:test";
import { changeOf, continueLine, indent } from "../src/editing";

/** Presses Return where | is, and shows the caret as | in what comes out. */
const press = (s: string) => {
  const at = s.indexOf("|");
  const e = continueLine(s.replace("|", ""), at);
  return e && e.text.slice(0, e.start) + "|" + e.text.slice(e.start);
};

test("a new line carries a list or a quote on", () => {
  expect(press("- one|")).toBe("- one\n- |");
  expect(press("  * one|\n- two")).toBe("  * one\n  * |\n- two");
  expect(press("9. nine|")).toBe("9. nine\n10. |");
  expect(press("- [x] done|")).toBe("- [x] done\n- [ ] |");
  expect(press("- split| here")).toBe("- split\n- | here");
  expect(press("> said|")).toBe("> said\n> |");
});

test("a new line on an empty item ends the list", () => {
  expect(press("- one\n- |")).toBe("- one\n|");
  expect(press("- one\n- [ ] |\nafter")).toBe("- one\n|\nafter");
});

test("a new line is plain outside a list, before its marker, and in code", () => {
  expect(press("plain|")).toBeNull();
  expect(press("|- one")).toBeNull();
  expect(press("```\n- one|")).toBeNull();
  expect(press("```\na\n```\n- one|")).toBe("```\na\n```\n- one\n- |");
});

test("an edit changes only the part that differs", () => {
  expect(changeOf("a word b", "a **word** b")).toEqual({ start: 2, end: 6, text: "**word**" });
  expect(changeOf("aa", "aaa")).toEqual({ start: 2, end: 2, text: "a" });
  expect(changeOf("- a\n- ", "- a\n")).toEqual({ start: 4, end: 6, text: "" });
  expect(changeOf("same", "same")).toEqual({ start: 4, end: 4, text: "" });
});

/** Presses Tab, or Shift-Tab, where | is or on what is between two of them. */
const tab = (s: string, back = false) => {
  const at = s.indexOf("|");
  const to = s.lastIndexOf("|");
  const e = indent(s.replaceAll("|", ""), at, to > at ? to - 1 : at, back);
  if (!e) return null;
  const shown = e.text.slice(0, e.start) + "|" + e.text.slice(e.start, e.end);
  return shown + (e.end > e.start || to > at ? "|" : "") + e.text.slice(e.end);
};

test("Tab nests a list item under the one above, with what is under it", () => {
  expect(tab("- one\n- two|")).toBe("- one\n  - two|");
  expect(tab("- one\n- |")).toBe("- one\n  - |");
  expect(tab("- one\n|- two")).toBe("- one\n  |- two");
  expect(tab("1. 一\n2. 二|")).toBe("1. 一\n  2. 二|");
  expect(tab("- one\n- [ ] t|wo\n  - child\n- three")).toBe("- one\n  - [ ] t|wo\n    - child\n- three");
  // It lines up with the items already there.
  expect(tab("- one\n    - a\n    - b\n- two|")).toBe("- one\n    - a\n    - b\n    - two|");
});

test("Tab leaves an item that has none to go under", () => {
  expect(tab("- one|")).toBe("- one|");
  expect(tab("- one\n  - two|")).toBe("- one\n  - two|");
  expect(tab("- one\n\n- two|")).toBe("- one\n\n- two|");
});

test("Shift-Tab moves a list item back out", () => {
  expect(tab("- one\n  - two|", true)).toBe("- one\n- two|");
  expect(tab("- one\n    - tw|o\n      - child", true)).toBe("- one\n- tw|o\n  - child");
  expect(tab("- one\n\t- two|", true)).toBe("- one\n- two|");
  expect(tab("- one|", true)).toBe("- one|");
});

test("Tab moves every item selected", () => {
  expect(tab("- one\n|- two\n- three|\n- four")).toBe("- one\n|  - two\n  - three|\n- four");
  expect(tab("- one\n|- two\n|- three")).toBe("- one\n|  - two\n|- three");
  expect(tab("- one\n  - t|wo\n  - th|ree", true)).toBe("- one\n- t|wo\n- th|ree");
});

test("Tab indents elsewhere, and Shift-Tab takes it back or leaves", () => {
  expect(tab("|")).toBe("  |");
  expect(tab("some| text")).toBe("some  | text");
  expect(tab("|a\n\nb|")).toBe("|  a\n\n  b|");
  expect(tab("  a|", true)).toBe("a|");
  expect(tab(" | a", true)).toBe("|a");
  expect(tab("a|", true)).toBeNull();
  // In a code block a dash is code.
  expect(tab("```\n- a|")).toBe("```\n- a  |");
});
