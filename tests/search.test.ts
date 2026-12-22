import { expect, test } from "bun:test";
import { around, matches, searchTerms } from "../src/search";

test("a search splits into words, with quoted ones kept together, as search.go does", () => {
  expect(searchTerms("  fence   strawberry ")).toEqual(["fence", "strawberry"]);
  expect(searchTerms("草莓\u3000围栏")).toEqual(["草莓", "围栏"]);
  expect(searchTerms("“strawberry bed” fence")).toEqual(["strawberry bed", "fence"]);
  expect(searchTerms('fence "strawberry b')).toEqual(["fence", "strawberry b"]);
  expect(searchTerms('"')).toEqual(['"']);
  expect(searchTerms("  ")).toEqual([]);
});

test("matches ignore ASCII case, and overlapping ones join", () => {
  expect(matches("Fence the fence", ["fence"])).toEqual([[0, 5], [10, 15]]);
  expect(matches("strawberry", ["straw", "awber", "y"])).toEqual([[0, 8], [9, 10]]);
  // Lowercasing İ in full would make it longer and shift what follows.
  expect(matches("İ fence", ["FENCE"])).toEqual([[2, 7]]);
  expect(matches("nothing", [])).toEqual([]);
});

test("a match deep in an article shows with the text around it", () => {
  const text = "word ".repeat(60) + "heron " + "word ".repeat(60);
  const shown = around(text, ["heron"]);
  expect(shown).toContain("heron");
  expect(shown.startsWith("…word")).toBe(true);
  expect(shown.endsWith("…")).toBe(true);
  expect(around("A heron stood still.", ["heron"])).toBe("A heron stood still.");
  expect(around(text, ["absent"])).toBe("");
});
