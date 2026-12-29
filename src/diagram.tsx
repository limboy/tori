// Mermaid diagrams in posts, drawn as SVG by Pele. It escapes the text it is
// given, and makes no scripts or HTML of it, so its markup is safe to put on
// the page. Its colors are the --pele variables in style.css.
import { mount, type RenderResult } from "pele";
import { useLayoutEffect, useRef, useState } from "preact/hooks";
import { mathML } from "./math";

/** Web links open in the browser. Any other, such as one to a page beside
 * this one, would lead the window away from the app, so it isn't a link. */
function tameLinks(el: HTMLElement, { links }: RenderResult) {
  if (!links.length) return;
  for (const a of el.querySelectorAll("a")) {
    if (/^(https?|mailto|tel):/i.test(a.getAttribute("href") ?? "")) {
      a.setAttribute("target", "_blank");
      a.setAttribute("rel", "noreferrer");
    } else a.removeAttribute("href");
  }
}

/** A diagram, or its text as a code block, over what is wrong with it, when
 * it can't be drawn. It is drawn anew when the font or size of posts changes. */
export function Diagram({ text, links = true }: { text: string; links?: boolean }) {
  const ref = useRef<HTMLDivElement>(null);
  const [failed, setFailed] = useState<{ text: string; why: string } | null>(null);
  const broken = failed?.text === text;
  // Before the page is painted, so a post doesn't grow after it shows.
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    const options = () => ({
      fontSize: Math.round(parseFloat(getComputedStyle(el).fontSize)) || 14,
      links,
      // Nothing else in a post loads pictures from the web.
      images: false,
      math: mathML,
      onRender: (r: RenderResult) => tameLinks(el, r),
      onError: (e: unknown) => setFailed({ text, why: e instanceof Error ? e.message : String(e) }),
    });
    const diagram = mount(el, text, options());
    // applyLook in look.ts sets the font and size there.
    const look = new MutationObserver(() => diagram.update(text, options()));
    look.observe(document.documentElement, { attributeFilter: ["style"] });
    return () => {
      look.disconnect();
      diagram.destroy();
    };
  }, [text, links, broken]);
  if (broken)
    return (
      <>
        <pre>
          <code>{text}</code>
        </pre>
        <div key="error" class="diagram-error" title={failed.why}>
          Can’t draw this diagram: {failed.why.split("\n")[0]!.replace(/[:.]$/, "")}
        </div>
      </>
    );
  // Its own key, as Pele fills it: no other element may take its place.
  return <div key="diagram" ref={ref} class="diagram" />;
}
