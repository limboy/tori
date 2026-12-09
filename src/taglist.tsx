// The sidebar's tags, which can be dragged into another order. A pressed
// row lifts once the pointer moves a little and follows it up and down the
// list, the others slide aside to make room, and on release it settles into
// its gap. Built on pointer events rather than HTML drag and drop, whose
// translucent snapshot and drop line can't be styled.
import type { RefObject } from "preact";
import { useEffect, useRef, useState } from "preact/hooks";
import type { Tag } from "./mygo";
import { Tile } from "./tags";

/** How far, in pixels, a press moves before it becomes a drag. */
const SLOP = 4;
/** How long the dropped row takes to settle, as in the CSS. */
const SETTLE_MS = 200;
/** How close to the sidebar's edge the pointer scrolls it, and how fast. */
const EDGE = 40;
const SPEED = 12;

type Drag = {
  id: string;
  from: number;
  /** The place the row would drop into. */
  over: number;
  /** How far the row is from its place. */
  dy: number;
  /** The distance from one row's top to the next's. */
  stride: number;
  /** Released: gliding into its place. */
  settling: boolean;
};

type Press = {
  id: string;
  index: number;
  startY: number;
  startScroll: number;
  lastY: number;
  dragging: boolean;
  /** How far up and down the row may go: to the first row and the last. */
  min: number;
  max: number;
  stride: number;
};

export function TagList(props: {
  tags: Tag[];
  view: string;
  onOpen: (id: string) => void;
  onMenu: (tag: Tag, x: number, y: number) => void;
  onReorder: (ids: string[]) => void;
  /** The sidebar, which scrolls while a row is dragged near its edges. */
  scroller: RefObject<HTMLElement | null>;
}) {
  const [drag, setDrag] = useState<Drag | null>(null);
  // The drag as last set, for handlers that outlive a render.
  const dragRef = useRef<Drag | null>(null);
  const put = (d: Drag | null) => {
    dragRef.current = d;
    setDrag(d);
  };
  // The frame the new order lands in, with no transitions, so nothing moves.
  const [frozen, setFrozen] = useState(false);
  const list = useRef<HTMLDivElement>(null);
  const press = useRef<Press | null>(null);
  const suppressClick = useRef(false);
  const frame = useRef(0);
  const settleTimer = useRef<number | undefined>(undefined);
  const stop = useRef<() => void>(() => {});
  const propsRef = useRef(props);
  propsRef.current = props;

  const scrollTop = () => props.scroller.current?.scrollTop ?? 0;

  // Where the row is and where it would drop, from the pointer and scroll.
  const update = () => {
    const p = press.current;
    if (!p?.dragging) return;
    const dy = Math.min(p.max, Math.max(p.min, p.lastY - p.startY + scrollTop() - p.startScroll));
    const n = propsRef.current.tags.length;
    const over = Math.min(n - 1, Math.max(0, p.index + Math.round(dy / p.stride)));
    put({ id: p.id, from: p.index, over, dy, stride: p.stride, settling: false });
  };

  // Near the sidebar's top or bottom edge, scroll it, faster the closer.
  const autoscroll = () => {
    const p = press.current;
    const el = propsRef.current.scroller.current;
    if (!p?.dragging || !el) return;
    const r = el.getBoundingClientRect();
    const up = r.top + EDGE - p.lastY;
    const down = p.lastY - (r.bottom - EDGE);
    const by = up > 0 ? -Math.ceil((SPEED * Math.min(up, EDGE)) / EDGE) : down > 0 ? Math.ceil((SPEED * Math.min(down, EDGE)) / EDGE) : 0;
    if (by) {
      const before = el.scrollTop;
      el.scrollTop += by;
      if (el.scrollTop !== before) update();
    }
    frame.current = requestAnimationFrame(autoscroll);
  };

  const begin = () => {
    const p = press.current!;
    const rows = [...(list.current?.querySelectorAll<HTMLElement>("[data-tag]") ?? [])];
    const tops = rows.map((r) => r.getBoundingClientRect().top);
    const mine = tops[p.index] ?? 0;
    p.stride = tops.length > 1 ? tops[1]! - tops[0]! : (rows[0]?.offsetHeight ?? 34);
    p.min = (tops[0] ?? mine) - mine;
    p.max = (tops[tops.length - 1] ?? mine) - mine;
    p.dragging = true;
    document.body.classList.add("sorting");
    frame.current = requestAnimationFrame(autoscroll);
  };

  // Released or cancelled: glide to the gap (or back home), then reorder.
  const finish = (cancel: boolean) => {
    stop.current();
    const p = press.current;
    press.current = null;
    if (!p?.dragging) return;
    suppressClick.current = true;
    setTimeout(() => (suppressClick.current = false), 0);
    const d = dragRef.current;
    if (!d) return;
    const over = cancel ? d.from : d.over;
    put({ ...d, over, dy: (over - d.from) * d.stride, settling: true });
    clearTimeout(settleTimer.current);
    settleTimer.current = window.setTimeout(() => {
      const done = dragRef.current;
      if (done && done.over !== done.from) {
        const ids = propsRef.current.tags.map((t) => t.id).filter((id) => id !== done.id);
        ids.splice(done.over, 0, done.id);
        propsRef.current.onReorder(ids);
      }
      put(null);
      setFrozen(true);
      requestAnimationFrame(() => requestAnimationFrame(() => setFrozen(false)));
    }, SETTLE_MS);
  };

  const onPointerDown = (e: PointerEvent, index: number, id: string) => {
    // The main button only; a control-click opens the context menu.
    if (e.button !== 0 || e.ctrlKey || dragRef.current) return;
    press.current = { id, index, startY: e.clientY, startScroll: scrollTop(), lastY: e.clientY, dragging: false, min: 0, max: 0, stride: 34 };
    const move = (ev: PointerEvent) => {
      const p = press.current;
      if (!p) return;
      p.lastY = ev.clientY;
      if (!p.dragging) {
        if (Math.abs(ev.clientY - p.startY) < SLOP) return;
        begin();
      }
      ev.preventDefault();
      update();
    };
    const up = () => finish(false);
    const key = (ev: KeyboardEvent) => {
      if (ev.key === "Escape" && press.current?.dragging) {
        ev.preventDefault();
        finish(true);
      }
    };
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", up);
    window.addEventListener("pointercancel", up);
    window.addEventListener("keydown", key, true);
    window.addEventListener("blur", up);
    stop.current = () => {
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", up);
      window.removeEventListener("pointercancel", up);
      window.removeEventListener("keydown", key, true);
      window.removeEventListener("blur", up);
      cancelAnimationFrame(frame.current);
      document.body.classList.remove("sorting");
      stop.current = () => {};
    };
  };

  // Another window changing the tags mid-drag leaves the drag nothing to drop into.
  useEffect(() => {
    if (!press.current && !dragRef.current) return;
    stop.current();
    press.current = null;
    clearTimeout(settleTimer.current);
    put(null);
  }, [props.tags.map((t) => t.id).join(",")]);

  useEffect(
    () => () => {
      stop.current();
      clearTimeout(settleTimer.current);
    },
    [],
  );

  // How far a row moves aside: rows between the dragged one's place and its
  // gap shift one place toward the place it left.
  const offset = (i: number, id: string) => {
    if (!drag) return 0;
    if (id === drag.id) return drag.dy;
    if (drag.from < drag.over && i > drag.from && i <= drag.over) return -drag.stride;
    if (drag.from > drag.over && i >= drag.over && i < drag.from) return drag.stride;
    return 0;
  };

  return (
    <div ref={list} class={"tag-rows" + (drag ? " sorting" : "") + (frozen ? " frozen" : "")}>
      {props.tags.map((t, i) => {
        const lifted = drag?.id === t.id;
        const y = offset(i, t.id);
        return (
          <button
            key={t.id}
            data-tag={t.id}
            class={"row" + (lifted ? " lifted" + (drag!.settling ? " settling" : "") : "")}
            style={y ? { transform: `translateY(${y}px)` } : undefined}
            aria-current={props.view === t.id}
            aria-haspopup="menu"
            title={drag ? undefined : "Drag to reorder · Right-click for options"}
            onPointerDown={(e) => onPointerDown(e, i, t.id)}
            onClick={() => {
              if (!suppressClick.current) props.onOpen(t.id);
            }}
            onContextMenu={(e) => {
              e.preventDefault();
              if (drag) return;
              // From the keyboard (⇧F10) there is no pointer: open under the row.
              const r = e.currentTarget.getBoundingClientRect();
              const kb = e.clientX === 0 && e.clientY === 0;
              props.onMenu(t, kb ? r.left + 12 : e.clientX, kb ? r.bottom : e.clientY);
            }}
          >
            <Tile tag={t} />
            <span class="name">{t.name}</span>
            <span class="count">{t.count || ""}</span>
          </button>
        );
      })}
    </div>
  );
}
