import { expect, test } from "bun:test";
import { excerpt } from "../src/article";
import { cardsOf } from "../src/timeline";

test("linked posts get one card each in order, excluding self references and code", () => {
  const body = [
    "tori://post/p_first",
    "[again](tori://post/p_first)",
    "tori://post/p_self",
    "`tori://post/p_inline`",
    "```",
    "tori://post/p_example",
    "```",
    "See [another post](tori://post/p_second)",
  ].join("\n");
  expect(cardsOf({ id: "p_self", body })).toEqual(["p_first", "p_second"]);
});

test("article previews use the opening paragraph and leave standalone links to their cards", () => {
  const body = [
    "## Introduction",
    "![Cover](tori://file/a_cover)",
    "tori://post/p_source",
    "",
    "**First** line",
    "and a [link](https://example.com).",
    "",
    "The next paragraph belongs in the reader.",
  ].join("\n");
  expect(excerpt(body)).toBe("First line and a link.");
  expect(cardsOf({ id: "p_article", body })).toEqual(["p_source"]);
  expect(excerpt("tori://post/p_source")).toBe("");
});
