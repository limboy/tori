import { expect, test } from "bun:test";
import { plain } from "../src/article";

test("the text a match is previewed in has no Markdown marks", () => {
  const body = "Intro with **bold** and [a link](https://example.com).\n\n> Putting them away.\n\n## Tags - later\n\n- one\n1. two\n- [ ] three\n\n---\n\n```js\nrun()\n```\n\n5 > 3 and C# stay";
  expect(plain(body)).toBe("Intro with bold and a link. Putting them away. Tags - later one two three run() 5 > 3 and C# stay");
});
