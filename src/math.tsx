// TeX math in posts, set by KaTeX. KaTeX escapes the text it is given, and
// with trust off (the default) refuses the commands that make links or raw
// HTML, so its markup is safe to put on the page.
import katex from "katex";
import "katex/dist/katex.min.css";
import { useMemo } from "preact/hooks";

/** A formula as HTML, or null when it isn't TeX that KaTeX can read. */
export function mathHTML(tex: string, display = false): string | null {
  try {
    // strict is about TeX's own rules, such as no Chinese outside \text.
    return katex.renderToString(tex, { displayMode: display, strict: "ignore", maxSize: 20 });
  } catch {
    return null;
  }
}

/** A formula, or what was written, src, when it can't be read. */
export function Tex({ tex, src, display }: { tex: string; src: string; display?: boolean }) {
  const html = useMemo(() => mathHTML(tex, display), [tex, display]);
  if (html === null) return <>{src}</>;
  return <span class={display ? "math display" : "math"} dangerouslySetInnerHTML={{ __html: html }} />;
}
