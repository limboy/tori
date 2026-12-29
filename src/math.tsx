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

let probe: HTMLElement | undefined;

/** A formula in a diagram's label, at a font size, for Pele. It is MathML, as
 * WebKit misplaces KaTeX's HTML inside SVG. */
export function mathML(tex: string, size: number) {
  let html: string;
  try {
    html = katex.renderToString(tex, { displayMode: true, output: "mathml", strict: "ignore", maxSize: 20 });
  } catch {
    return null;
  }
  if (!probe) {
    probe = document.createElement("div");
    probe.style.cssText = "position:absolute;left:-9999px;visibility:hidden;white-space:nowrap";
    document.body.append(probe);
  }
  probe.style.fontSize = `${size}px`;
  probe.innerHTML = html;
  const math = probe.querySelector("math");
  if (!math) return null;
  const { width, height } = math.getBoundingClientRect();
  probe.textContent = "";
  return { html: math.outerHTML, width, height };
}
