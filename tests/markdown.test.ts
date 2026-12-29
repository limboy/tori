import { expect, test } from "bun:test";
import { Markdown, foldOf, openTasks, parse } from "../src/markdown";
import { mathHTML } from "../src/math";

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

test("an item's text has its own element, apart from a list nested under it", () => {
  // WebKit doesn't paint search highlights in text that sits next to a block.
  const root = Markdown({ text: "- 几点感想：\n  - 多注意\n- last" }) as any;
  const items = root.props.children.flat()[0].props.children;
  expect(items[0].props.children[0].type).toBe("div");
  expect(items[0].props.children[0].props.children).toEqual(["几点感想："]);
  expect(items[1].props.children[0].props.children).toEqual(["last"]);
});

test("a numbered list keeps the number it starts at", () => {
  expect(parse("3. three\n4. four")).toMatchObject([{ t: "ol", start: 3 }]);
  expect(parse("1. one")[0]).not.toHaveProperty("start");
});

test("long posts are cut after about twelve lines, short ones never", () => {
  const cut = (body: string, wide = true) => foldOf(parse(body), wide);
  const items = (n: number) => Array.from({ length: n }, (_, i) => `- item ${i}`).join("\n");
  expect(cut(items(17))).toBeNull();
  expect(cut(items(18))).toEqual({ count: 12, lines: 1 });
  // Nested items count as they come.
  expect(cut("- a\n  - b\n" + items(16))).toEqual({ count: 12, lines: 1 });
  // One long paragraph is cut within it, sooner in a narrow column.
  expect(cut("x".repeat(84 * 17))).toBeNull();
  expect(cut("x".repeat(84 * 17), false)).toEqual({ count: 1, lines: 12 });
  expect(cut("short\n\n" + "x".repeat(84 * 20))).toEqual({ count: 2, lines: 11 });
  // A Chinese character is as wide as two Latin ones.
  expect(cut("字".repeat(42 * 18))).toEqual({ count: 1, lines: 12 });
});

/** An element as text, with its formulas as [their TeX]. */
const textOf = (node: any): string => {
  if (node === null || node === undefined || typeof node === "boolean") return "";
  if (Array.isArray(node)) return node.map(textOf).join("");
  if (typeof node !== "object") return String(node);
  if (typeof node.type === "function") return `[${node.props.tex}]`;
  return textOf(node.props.children);
};
const shown = (text: string) => textOf(Markdown({ text }));

test("a table is a row over a line of dashes, up to a line that isn't a row", () => {
  expect(parse("五项：\n| 维度 | 策略 |\n| :--- | ---: |\n| **1. 关系** | a \\| b |\n| only |\nafter")).toEqual([
    { t: "p", text: "五项：" },
    { t: "table", align: ["left", "right"], head: ["维度", "策略"], rows: [["**1. 关系**", "a | b"], ["only", ""]] },
    { t: "p", text: "after" },
  ]);
  expect(parse("a | b\n--- | :-:\n1 | 2\n- item | x")).toMatchObject([
    { t: "table", align: [undefined, "center"], rows: [["1", "2"]] },
    { t: "ul" },
  ]);
  // As many dashes as cells, and a | at all.
  expect(parse("| a | b |\n| --- |")).toMatchObject([{ t: "p" }]);
  expect(parse("this | that")).toMatchObject([{ t: "p" }]);
  expect(parse("```\n| a |\n| --- |\n```")).toMatchObject([{ t: "code" }]);
});

test("tasks after a table or a formula keep their line numbers", () => {
  const body = "| a |\n| --- |\n| b |\n- [ ] one\n$$\nx\n$$\n- [ ] two";
  const lines = parse(body).flatMap((b) => (b.t === "ul" ? b.items.map((it) => it.line) : []));
  expect(lines).toEqual([3, 7]);
});

test("a long table is cut after a row", () => {
  const rows = Array.from({ length: 20 }, (_, i) => `| ${i} | x |`).join("\n");
  const blocks = parse(`| a | b |\n| --- | --- |\n${rows}`);
  expect(foldOf(blocks, true)).toEqual({ count: 12, lines: 1 });
});

test("math on its own lines is a block", () => {
  expect(parse("so\n$$\na\n+ b\n$$\nand")).toMatchObject([{ t: "p" }, { t: "math", text: "a\n+ b" }, { t: "p" }]);
  expect(parse("$$x^2$$")).toMatchObject([{ t: "math", text: "x^2" }]);
  expect(parse("\\[\nx\n\\]")).toMatchObject([{ t: "math", text: "x" }]);
  expect(parse("$$ never closed\n\n$$")).toMatchObject([{ t: "p" }, { t: "p" }]);
});

test("math shows within text and bold, and prices stay prices", () => {
  expect(shown("**价值感公式：$\\text{可归因性} \\times \\text{自愿性}$。**")).toBe(
    "价值感公式：[\\text{可归因性} \\times \\text{自愿性}]。",
  );
  expect(shown("**$a*b$** and \\(c\\), $d$.")).toBe("[a*b] and [c], [d].");
  for (const s of ["from $5 to $10", "$5-$10", "$HOME/$PATH", "US$5 or A$6", "`$x$`".slice(1, -1) + "2"])
    expect(shown(s)).toBe(s);
  expect(shown("`$x$`")).toBe("$x$");
});

test("a line of many dollars is read quickly", () => {
  const start = performance.now();
  shown("**" + "$x$ ".repeat(2000));
  expect(performance.now() - start).toBeLessThan(1000);
});

test("math that can't be read is left as written, and can't make markup", () => {
  expect(mathHTML("\\frac{")).toBeNull();
  expect(mathHTML("\\text{<img src=x>}")).not.toContain("<img");
  expect(mathHTML("\\href{javascript:alert(1)}{x}") ?? "").not.toContain("href=");
});

test("a mermaid block is a diagram, any other a code block", () => {
  expect(parse("```mermaid\nflowchart LR\n  A --> B\n```\nafter")).toEqual([
    { t: "diagram", text: "flowchart LR\n  A --> B" },
    { t: "p", text: "after" },
  ]);
  expect(parse("``` Mermaid\npie\n```\n```ts\nx\n```\n```\ny\n```").map((b) => b.t)).toEqual(["diagram", "code", "code"]);
  // Still being written.
  expect(parse("```mermaid\npie")).toEqual([{ t: "diagram", text: "pie" }]);
});

test("a post isn't cut in a diagram that ends it, as that would hide nothing", () => {
  const diagram = "```mermaid\nflowchart LR\n  A --> B\n```";
  const items = (n: number) => Array.from({ length: n }, (_, i) => `- item ${i}`).join("\n");
  expect(foldOf(parse(`${items(8)}\n${diagram}`), true)).toBeNull();
  expect(foldOf(parse(`${items(8)}\n${diagram}\nafter`), true)).toEqual({ count: 9, lines: 4 });
  expect(foldOf(parse(`${items(14)}\n${diagram}`), true)).toEqual({ count: 12, lines: 1 });
});
