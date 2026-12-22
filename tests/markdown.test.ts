import { expect, test } from "bun:test";
import { Markdown, openTasks, parse } from "../src/markdown";

test("indented list lines nest under the item above, by relative indent", () => {
  const blocks = parse("- one\n  - two\n    - three\n- back\n\n1. first\n    - child");
  expect(blocks).toEqual([
    {
      t: "ul",
      items: [
        {
          text: "one",
          line: 0,
          children: [
            {
              t: "ul",
              items: [
                { text: "two", line: 1, children: [{ t: "ul", items: [{ text: "three", line: 2, children: [] }] }] },
              ],
            },
          ],
        },
        { text: "back", line: 3, children: [] },
      ],
    },
    {
      t: "ol",
      items: [{ text: "first", line: 5, children: [{ t: "ul", items: [{ text: "child", line: 6, children: [] }] }] }],
    },
  ]);
});

test("a different marker at the same depth starts a separate list", () => {
  const blocks = parse("- one\n  - a\n  1. first\n- two");
  expect(blocks).toHaveLength(1);
  const list = blocks[0]!;
  if (list.t !== "ul") throw new Error("expected a bullet list");
  expect(list.items.map((it) => it.text)).toEqual(["one", "two"]);
  expect(list.items[0]!.children.map((c) => c.t)).toEqual(["ul", "ol"]);
});

test("open tasks includes nested task items", () => {
  const body = "- [ ] top\n  - [x] done\n  - [ ] child\n- [x] finished\n  - [ ] grandchild";
  expect(openTasks(body)).toBe(3);
});

test("an item's text has its own element when a list is nested under it", () => {
  // WebKit doesn't paint search highlights in text that sits next to a block.
  const root = Markdown({ text: "- 几点感想：\n  - 多注意\n- last" }) as any;
  const items = root.props.children[0].props.children;
  expect(items[0].props.children[0].type).toBe("div");
  expect(items[0].props.children[0].props.children).toEqual(["几点感想："]);
  expect(items[1].props.children[0]).toEqual(["last"]);
});
