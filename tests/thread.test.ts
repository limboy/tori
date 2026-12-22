import { expect, test } from "bun:test";
import { commentGroups, timeAgo } from "../src/thread";

const post = (id: string, replyTo = "") => ({ id, replyTo });

test("each comment has a flat list of replies in time order, including replies to replies", () => {
  const root = post("root");
  const a = post("a", "root"), b = post("b", "root");
  const first = post("first", "a"), second = post("second", "a"), followUp = post("follow-up", "first");
  const other = post("other", "b");
  const posts = [root, a, first, b, second, other, followUp];
  expect(commentGroups(posts, root.id)).toEqual([
    { comment: a, replies: [first, second, followUp], showRef: false },
    { comment: b, replies: [other], showRef: false },
  ]);
  expect(followUp.replyTo).toBe(first.id);
});

test("a missing parent leaves a visible group even when the timestamps are out of order", () => {
  const a = post("a", "gone"), b = post("b", "a"), c = post("c", "b");
  expect(commentGroups([b, a, c], "root")).toEqual([{ comment: a, replies: [b, c], showRef: true }]);
});

test("old comments count in weeks, months and years rather than days", () => {
  const day = 86400000;
  const ago = (days: number) => timeAgo(0, days * day);
  const f = new Intl.RelativeTimeFormat(undefined, { numeric: "auto", style: "short" });
  expect(ago(6)).toBe(f.format(-6, "day"));
  expect(ago(20)).toBe(f.format(-2, "week"));
  expect(ago(30)).toBe(f.format(-1, "month"));
  expect(ago(364)).toBe(f.format(-11, "month"));
  expect(ago(365)).toBe(f.format(-1, "year"));
  expect(ago(800)).toBe(f.format(-2, "year"));
});
