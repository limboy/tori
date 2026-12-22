import { expect, test } from "bun:test";
import { changeOf, continueLine } from "../src/editing";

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
