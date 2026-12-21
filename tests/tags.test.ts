import { expect, test } from "bun:test";
import { canCreate, matchTags, isNestedUnder, tagTree, treeOrder, siblingsOf } from "../src/tags";

const tags = ["Work/Ideas", "Homework", "Work", "Book club"].map((name) => ({
  id: name, name, icon: "💡", color: "#55555c", count: 0,
}));

test("a full name beats longer prefixes in the picker without changing the sidebar", () => {
  const original = [...tags];
  expect(matchTags(tags, "work").map((tag) => tag.name)).toEqual(["Work", "Work/Ideas", "Homework"]);
  expect(matchTags(tags, "")).toEqual(original);
});

test("nested paths use normalized spaces and enforce per-level limits", () => {
  expect(canCreate(tags, "work / ideas")).toBe(false);
  expect(canCreate(tags, "Work/Other")).toBe(true);
  expect(canCreate(tags, " book   CLUB ")).toBe(false);
  for (const path of ["work/", "/work", "a//b", "a/b/c/d/e/f", "a/" + "x".repeat(41)]) {
    expect(canCreate(tags, path)).toBe(false);
  }
  expect(canCreate(tags, "a/b/c/d/" + "x".repeat(40))).toBe(true);
  expect(matchTags(tags, "work / i")).toEqual([tags[0]!]);
  expect(isNestedUnder("Work/Ideas/Next", "work")).toBe(true);
  expect(isNestedUnder("Worker", "work")).toBe(false);
  expect(isNestedUnder("CAFÉ/Latte", "Café")).toBe(false);
});

test("moving siblings carries each branch with it", () => {
  const list = [...tags, { ...tags[0]!, id: "Next", name: "work/Ideas/Next" }, { ...tags[0]!, id: "Notes", name: "Work/Notes" }];
  const tree = tagTree(list);
  expect(treeOrder(tree)).toEqual(["Homework", "Work", "Work/Ideas", "Next", "Notes", "Book club"]);
  expect(siblingsOf(tree, "Notes")).toEqual({ parent: "Work", ids: ["Work/Ideas", "Notes"], index: 1 });
  expect(treeOrder(tree, "Work", ["Notes", "Work/Ideas"])).toEqual(["Homework", "Work", "Notes", "Work/Ideas", "Next", "Book club"]);
});
