import { useEffect, useRef } from "preact/hooks";
import type { RefObject } from "preact";

/**
 * WebKit sizes a textarea's caret to the line box, so a textarea with wide
 * line spacing draws a caret much taller than its letters. This hides the
 * native caret (caret-color: transparent in CSS) and draws one at the text's
 * height instead.
 *
 * The mirror holds the same text in the same typography with a zero-width
 * span at the caret; the span's box gives the caret's place and height.
 */
export function useSmallCaret(
  areaRef: RefObject<HTMLTextAreaElement | null>,
  wrapRef: RefObject<HTMLDivElement | null>,
  visible: boolean,
) {
  const mirrorRef = useRef<HTMLDivElement | null>(null);
  const caretRef = useRef<HTMLDivElement | null>(null);
  const nodes = useRef<{ mirror: HTMLDivElement; before: Text; mark: HTMLSpanElement; after: Text } | null>(null);
  const composing = useRef(false);
  const blinkTimer = useRef(0);
  const frame = useRef(0);

  const hide = () => {
    const caret = caretRef.current;
    if (caret) {
      caret.style.display = "none";
      caret.classList.remove("blink");
    }
    clearTimeout(blinkTimer.current);
  };

  const sync = () => {
    const el = areaRef.current;
    const wrap = wrapRef.current;
    const mirror = mirrorRef.current;
    const caret = caretRef.current;
    if (!el || !wrap || !mirror || !caret) return;
    if (document.activeElement !== el || (el.selectionStart !== el.selectionEnd && !composing.current)) {
      hide();
      return;
    }
    let n = nodes.current;
    if (!n || n.mirror !== mirror) {
      const before = document.createTextNode("");
      const mark = document.createElement("span");
      mark.textContent = "\u200b";
      const after = document.createTextNode("");
      mirror.replaceChildren(before, mark, after);
      n = { mirror, before, mark, after };
      nodes.current = n;
    }
    const text = el.value;
    const pos = el.selectionEnd;
    n.before.data = text.slice(0, pos);
    n.after.data = text.slice(pos);
    const box = n.mark.getBoundingClientRect();
    if (!box.height) {
      hide();
      return;
    }
    const wrapBox = wrap.getBoundingClientRect();
    caret.style.display = "block";
    caret.style.left = `${box.left - wrapBox.left - el.scrollLeft}px`;
    caret.style.top = `${box.top - wrapBox.top - el.scrollTop}px`;
    caret.style.height = `${box.height}px`;
    // Show the caret solid while it moves, then let it blink.
    caret.classList.remove("blink");
    clearTimeout(blinkTimer.current);
    blinkTimer.current = window.setTimeout(() => {
      if (caret.style.display !== "none") caret.classList.add("blink");
    }, 600);
  };

  const schedule = () => {
    if (frame.current) return;
    frame.current = requestAnimationFrame(() => {
      frame.current = 0;
      sync();
    });
  };

  useEffect(() => {
    const el = areaRef.current;
    if (!el || !visible) {
      hide();
      return;
    }
    const onComposeStart = () => {
      composing.current = true;
      sync();
    };
    const onComposeEnd = () => {
      composing.current = false;
      schedule();
    };
    const onBlur = () => hide();
    const onWindowBlur = () => hide();
    el.addEventListener("compositionstart", onComposeStart);
    el.addEventListener("compositionupdate", sync);
    el.addEventListener("compositionend", onComposeEnd);
    el.addEventListener("input", sync);
    el.addEventListener("select", sync);
    el.addEventListener("keydown", schedule);
    el.addEventListener("keyup", sync);
    el.addEventListener("mouseup", sync);
    el.addEventListener("scroll", sync);
    el.addEventListener("focus", sync);
    el.addEventListener("blur", onBlur);
    document.addEventListener("selectionchange", schedule);
    window.addEventListener("resize", schedule);
    window.addEventListener("blur", onWindowBlur);
    window.addEventListener("focus", schedule);
    const observer = typeof ResizeObserver === "undefined" ? null : new ResizeObserver(schedule);
    observer?.observe(el);
    return () => {
      el.removeEventListener("compositionstart", onComposeStart);
      el.removeEventListener("compositionupdate", sync);
      el.removeEventListener("compositionend", onComposeEnd);
      el.removeEventListener("input", sync);
      el.removeEventListener("select", sync);
      el.removeEventListener("keydown", schedule);
      el.removeEventListener("keyup", sync);
      el.removeEventListener("mouseup", sync);
      el.removeEventListener("scroll", sync);
      el.removeEventListener("focus", sync);
      el.removeEventListener("blur", onBlur);
      document.removeEventListener("selectionchange", schedule);
      window.removeEventListener("resize", schedule);
      window.removeEventListener("blur", onWindowBlur);
      window.removeEventListener("focus", schedule);
      observer?.disconnect();
      if (frame.current) cancelAnimationFrame(frame.current);
      frame.current = 0;
      composing.current = false;
      hide();
    };
  }, [visible]);

  return { mirrorRef, caretRef, sync };
}
