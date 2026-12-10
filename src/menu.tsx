import type { ComponentChildren } from "preact";
import { useEffect, useLayoutEffect, useRef, useState } from "preact/hooks";

/** A popup menu kept inside the window. It opens at a point (a right-click),
 * or under the button it belongs to, its right edge lined up with the button's,
 * flipping above it near the bottom. It closes on Escape, a click elsewhere,
 * scrolling, resizing or leaving the window. */
export function Menu(props: {
  label: string;
  at: { x: number; y: number } | HTMLElement;
  onClose: () => void;
  children: ComponentChildren;
}) {
  const ref = useRef<HTMLDivElement>(null);
  const { at } = props;
  const anchor = at instanceof HTMLElement ? at : null;
  const x = anchor ? 0 : (at as { x: number }).x;
  const y = anchor ? 0 : (at as { y: number }).y;
  // Placed off screen until measured, so it never shows in the wrong spot.
  const [pos, setPos] = useState(() => (anchor ? { left: -9999, top: -9999 } : { left: x, top: y }));

  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    const { width, height } = el.getBoundingClientRect();
    const pad = 8;
    let left: number, top: number;
    if (anchor) {
      const r = anchor.getBoundingClientRect();
      left = Math.min(Math.max(pad, r.right - width), innerWidth - width - pad);
      top = r.bottom + 4 + height + pad > innerHeight ? Math.max(pad, r.top - 4 - height) : r.bottom + 4;
    } else {
      left = x + width + pad > innerWidth ? Math.max(pad, x - width) : x;
      top = y + height + pad > innerHeight ? Math.max(pad, y - height) : y;
    }
    setPos({ left, top });
    el.querySelector<HTMLButtonElement>("button:not(:disabled)")?.focus();
  }, [anchor, x, y]);

  // The button went away (its post was deleted, or the view changed): so does the menu.
  useEffect(() => {
    if (anchor && !anchor.isConnected) props.onClose();
  });

  useEffect(() => {
    // A press on the menu's own button is left to the button, which toggles it.
    const away = (e: Event) => {
      const t = e.target as Node;
      if (ref.current?.contains(t) || anchor?.contains(t)) return;
      props.onClose();
    };
    const close = () => props.onClose();
    document.addEventListener("mousedown", away, true);
    document.addEventListener("contextmenu", away, true);
    document.addEventListener("scroll", close, true);
    window.addEventListener("resize", close);
    window.addEventListener("blur", close);
    return () => {
      document.removeEventListener("mousedown", away, true);
      document.removeEventListener("contextmenu", away, true);
      document.removeEventListener("scroll", close, true);
      window.removeEventListener("resize", close);
      window.removeEventListener("blur", close);
    };
  }, [props.onClose, anchor]);

  const keys = (e: KeyboardEvent) => {
    if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      props.onClose();
      anchor?.focus();
    } else if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      const items = [...(ref.current?.querySelectorAll<HTMLButtonElement>("button:not(:disabled)") ?? [])];
      const i = items.indexOf(document.activeElement as HTMLButtonElement);
      const n = items.length;
      items[(i + (e.key === "ArrowDown" ? 1 : -1) + n) % n]?.focus();
    } else if (e.key === "Tab") {
      props.onClose();
    }
  };

  return (
    <div class="menu" role="menu" aria-label={props.label} ref={ref} style={{ left: `${pos.left}px`, top: `${pos.top}px` }} onKeyDown={keys}>
      {props.children}
    </div>
  );
}
