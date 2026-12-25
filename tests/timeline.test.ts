import { expect, test } from "bun:test";
import { excerpt } from "../src/article";
import { cardsOf, headline, timeLabel } from "../src/timeline";
import type { Post } from "../src/mygo";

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

test("a post's age is compact for a week, then its date", () => {
  const now = new Date(2026, 6, 20, 12).getTime();
  const ago = (seconds: number) => timeLabel(now - seconds * 1000, now);
  const day = 86400;
  expect([-5, 0, 59, 60, 3599, 3600, day - 1, day, 7 * day].map(ago)).toEqual(["now", "now", "now", "1m", "59m", "1h", "23h", "1d", "7d"]);
  expect(ago(7 * day + 1)).toBe("2026/07/13");
});

test("posts are headed by their agent, what they are, or your name", () => {
  const root = { replyTo: "" } as Post, comment = { replyTo: "p_root" } as Post;
  expect(headline({ author: "pi", replyTo: "p_root", ref: root }, "Sam")).toBe("@pi");
  expect(headline({ replyTo: "p_root", ref: root }, "Sam")).toBe("Comment");
  expect(headline({ replyTo: "p_1", ref: comment }, "Sam")).toBe("Reply");
  expect(headline({ replyTo: "p_gone" }, "Sam")).toBe("Reply");
  expect(headline({ replyTo: "" }, "Sam")).toBe("Sam");
  expect(headline({ replyTo: "" }, "")).toBe("You");
});
