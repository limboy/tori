import { useLayoutEffect, useRef } from "preact/hooks";
import { Glyph } from "./composer";

export type Pictures = { list: string[]; at: number };

/** The picture viewer, over the whole window. The arrows step through the
 * pictures it was opened among; Esc or a click anywhere else closes it. */
export function Lightbox({ list, at, onMove, onClose }: Pictures & { onMove: (at: number) => void; onClose: () => void }) {
  const ref = useRef<HTMLDivElement>(null);
  // Closing gives the keyboard back to what opened it.
  useLayoutEffect(() => {
    const from = document.activeElement;
    ref.current?.focus();
    return () => {
      if (from instanceof HTMLElement && from.isConnected) from.focus({ preventScroll: true });
    };
  }, []);
  const many = list.length > 1;
  const step = (by: number) => onMove((at + by + list.length) % list.length);
  const press = (f: () => void) => (e: Event) => {
    e.stopPropagation();
    f();
  };
  return (
    <div
      ref={ref}
      class="lightbox"
      role="dialog"
      aria-modal="true"
      aria-label={many ? `Image ${at + 1} of ${list.length}` : "Image"}
      tabIndex={-1}
      onClick={onClose}
      onKeyDown={(e) => {
        const by = e.key === "ArrowRight" ? 1 : e.key === "ArrowLeft" ? -1 : 0;
        if (e.key !== "Escape" && !(by && many)) return;
        e.preventDefault();
        if (by) step(by);
        else onClose();
      }}
    >
      <img key={list[at]} src={list[at]} alt="" />
      <button class="lightbox-btn close" aria-label="Close" title="Close (Esc)" onClick={press(onClose)}>
        <Glyph d="M4 4l8 8M12 4l-8 8" size={16} />
      </button>
      {many ? (
        <>
          <button class="lightbox-btn prev" aria-label="Previous image" title="Previous (←)" onClick={press(() => step(-1))}>
            <Glyph d="M10 3L5 8l5 5" size={18} />
          </button>
          <button class="lightbox-btn next" aria-label="Next image" title="Next (→)" onClick={press(() => step(1))}>
            <Glyph d="M6 3l5 5-5 5" size={18} />
          </button>
          <span class="lightbox-count">
            {at + 1} / {list.length}
          </span>
        </>
      ) : null}
    </div>
  );
}
