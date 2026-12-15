import { expect, test } from "bun:test";
import { commentGroups } from "../src/thread";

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
