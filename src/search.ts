/** The words a search asks for, all of them, in any order; "words in quotes"
 * stay together. It splits a search as searchTerms in search.go does. */
export function searchTerms(search: string): string[] {
  const terms: string[] = [];
  let word = "";
  let quoted = false;
  const end = () => {
    if (word.trim()) terms.push(word.trim());
    word = "";
  };
  for (const c of search) {
    if (/["“”]/.test(c)) {
      end();
      quoted = !quoted;
    } else if (!quoted && /\s/.test(c)) end();
    else word += c;
  }
  end();
  return terms.length || !search.trim() ? terms : [search.trim()];
}

/** Lowercases only ASCII letters, as SQLite's LIKE compares them. The text
 * keeps its length, so places in it still hold. */
const fold = (s: string) => s.replace(/[A-Z]/g, (c) => c.toLowerCase());

/** Where the terms are in a text, as [start, end), in order and without overlaps. */
export function matches(text: string, terms: string[]): [number, number][] {
  const s = fold(text);
  const found: [number, number][] = [];
  for (const term of terms) {
    const t = fold(term);
    if (!t) continue;
    for (let i = s.indexOf(t); i >= 0; i = s.indexOf(t, i + t.length)) found.push([i, i + t.length]);
  }
  found.sort((a, b) => a[0] - b[0] || a[1] - b[1]);
  const out: [number, number][] = [];
  for (const m of found) {
    const last = out[out.length - 1];
    if (last && m[0] < last[1]) last[1] = Math.max(last[1], m[1]);
    else out.push(m);
  }
  return out;
}

/** The text around its first match, for a preview that would otherwise not
 * show why it was found; "" when nothing matches. */
export function around(text: string, terms: string[], max = 220) {
  const first = matches(text, terms)[0];
  if (!first) return "";
  let start = Math.max(0, first[0] - 60);
  // Start on a whole word when there is one close by.
  const space = start ? text.indexOf(" ", start) : -1;
  if (space >= 0 && space < first[0]) start = space + 1;
  const end = Math.min(text.length, start + max);
  return (start ? "…" : "") + text.slice(start, end).trim() + (end < text.length ? "…" : "");
}

const NAME = "search";
/** Where matches are marked: what a post says, not the controls around it. */
const TEXT = ".md, .article-title, .article-excerpt, .reader-title, .ref-text, .file-name";

/** Marks the terms in the posts on the page, with the CSS Custom Highlight
 * API: the elements stay as they are. Older web views show no marks. */
export function highlight(terms: string[]) {
  if (!("highlights" in CSS)) return;
  CSS.highlights.delete(NAME);
  if (!terms.length) return;
  const ranges: Range[] = [];
  for (const el of document.querySelectorAll(TEXT)) {
    if (el.closest(".composer")) continue;
    const walk = document.createTreeWalker(el, NodeFilter.SHOW_TEXT);
    for (let node = walk.nextNode(); node; node = walk.nextNode()) {
      for (const [start, end] of matches(node.nodeValue ?? "", terms)) {
        const r = document.createRange();
        r.setStart(node, start);
        r.setEnd(node, end);
        ranges.push(r);
      }
    }
  }
  if (ranges.length) CSS.highlights.set(NAME, new Highlight(...ranges));
}
