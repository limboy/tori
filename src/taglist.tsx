// The sidebar's tags, nested ones under their parents, which can be dragged
// into another order among their siblings. A pressed row lifts once the
// pointer moves a little and follows it up and down, carrying the tags
// nested under it; its siblings slide aside to make room, and on release it
// settles into its gap. Built on pointer events rather than HTML drag and
// drop, whose translucent snapshot and drop line can't be styled.
import type { RefObject } from "preact";
import { useEffect, useMemo, useRef, useState } from "preact/hooks";
import type { Tag } from "./mygo";
import { Tile, isNestedUnder, leafName, tagTree, treeOrder, type TagNode } from "./tags";

/** How far, in pixels, a press moves before it becomes a drag. */
const SLOP = 4;
/** How long the dropped row takes to settle, as in the CSS. */
const SETTLE_MS = 200;
/** How close to the sidebar's edge the pointer scrolls it, and how fast. */
const EDGE = 40;
const SPEED = 12;
/** How far each level of nesting is indented. */
const INDENT = 18;
/** Where the collapsed tags are remembered. */
const COLLAPSED_KEY = "tori.collapsedTags";

type Drag = {
  id: string;
  /** The dragged tag and its siblings, in order. */
  siblings: string[];
  from: number;
  /** The place the row would drop into. */
  over: number;
  /** How far the row is from its place. */
  dy: number;
  /** How far a sibling moves aside: the dragged block's height and the gap. */
  shift: number;
  /** Released: gliding into its place. */
  settling: boolean;
};

type Press = {
  id: string;
  parent: string;
  siblings: string[];
  index: number;
  startY: number;
  startScroll: number;
  lastY: number;
  dragging: boolean;
  /** Each sibling's block, the row and what's nested under it: top and height. */
  tops: number[];
  heights: number[];
  gap: number;
};

const loadCollapsed = () => {
  try {
    return new Set<string>(JSON.parse(localStorage.getItem(COLLAPSED_KEY) ?? "[]"));
  } catch {
    return new Set<string>();
  }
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
  const tree = useMemo(() => tagTree(props.tags), [props.tags]);
  const nests = useMemo(() => tree.some((n) => n.children.length), [tree]);
  const [collapsed, setCollapsed] = useState(loadCollapsed);
  const toggle = (id: string, open?: boolean) =>
    setCollapsed((c) => {
      const next = new Set(c);
      if (open ?? next.has(id)) next.delete(id);
      else next.add(id);
      localStorage.setItem(COLLAPSED_KEY, JSON.stringify([...next]));
      return next;
    });

  // Opening a tag hidden in a collapsed parent, from a post's pill say, shows it.
  const revealed = useRef("");
  useEffect(() => {
    const t = props.tags.find((x) => x.id === props.view);
    if (!t) {
      revealed.current = "";
      return;
    }
    const key = `${props.view}\0${t.name}`;
    if (revealed.current === key) return;
    revealed.current = key;
    setCollapsed((c) => {
      const hiders = props.tags.filter((x) => c.has(x.id) && isNestedUnder(t.name, x.name));
      if (!hiders.length) return c;
      const next = new Set(c);
      hiders.forEach((x) => next.delete(x.id));
      localStorage.setItem(COLLAPSED_KEY, JSON.stringify([...next]));
      return next;
    });
  }, [props.view, props.tags]);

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
  const treeRef = useRef(tree);
  treeRef.current = tree;

  const scrollTop = () => props.scroller.current?.scrollTop ?? 0;

  // Where the block is and where it would drop, from the pointer and scroll.
  const update = () => {
    const p = press.current;
    if (!p?.dragging) return;
    const { tops, heights, index: i } = p;
    const n = tops.length;
    const min = tops[0]! - tops[i]!;
    const max = tops[n - 1]! + heights[n - 1]! - (tops[i]! + heights[i]!);
    const dy = Math.min(max, Math.max(min, p.lastY - p.startY + scrollTop() - p.startScroll));
    // Its leading edge past a sibling's middle takes that sibling's place,
    // so a tall block, a tag with tags nested under it, moves as readily.
    const top = tops[i]! + dy;
    const bottom = top + heights[i]!;
    let over = 0;
    for (let j = 0; j < n; j++) {
      const mid = tops[j]! + heights[j]! / 2;
      if ((j < i && top >= mid) || (j > i && bottom > mid)) over++;
    }
    put({ id: p.id, siblings: p.siblings, from: i, over, dy, shift: heights[i]! + p.gap, settling: false });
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
    const blocks = p.siblings.map((id) => list.current?.querySelector<HTMLElement>(`[data-branch="${CSS.escape(id)}"]`)?.getBoundingClientRect());
    p.tops = blocks.map((r) => r?.top ?? 0);
    p.heights = blocks.map((r) => r?.height ?? 34);
    p.gap = p.tops.length > 1 ? Math.max(0, p.tops[1]! - (p.tops[0]! + p.heights[0]!)) : 2;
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
    const { tops, heights } = p;
    const dy = over > d.from ? tops[over]! + heights[over]! - heights[d.from]! - tops[d.from]! : over < d.from ? tops[over]! - tops[d.from]! : 0;
    put({ ...d, over, dy, settling: true });
    clearTimeout(settleTimer.current);
    settleTimer.current = window.setTimeout(() => {
      const done = dragRef.current;
      if (done && done.over !== done.from) {
        const ids = done.siblings.filter((id) => id !== done.id);
        ids.splice(done.over, 0, done.id);
        propsRef.current.onReorder(treeOrder(treeRef.current, p.parent, ids));
      }
      put(null);
      setFrozen(true);
      requestAnimationFrame(() => requestAnimationFrame(() => setFrozen(false)));
    }, SETTLE_MS);
  };

  const onPointerDown = (e: PointerEvent, node: TagNode, parent: string, siblings: TagNode[]) => {
    // The main button only; a control-click opens the context menu.
    if (e.button !== 0 || e.ctrlKey || dragRef.current) return;
    press.current = {
      id: node.tag.id,
      parent,
      siblings: siblings.map((n) => n.tag.id),
      index: siblings.indexOf(node),
      startY: e.clientY,
      startScroll: scrollTop(),
      lastY: e.clientY,
      dragging: false,
      tops: [],
      heights: [],
      gap: 2,
    };
    const move = (ev: PointerEvent) => {
      const p = press.current;
      if (!p) return;
      p.lastY = ev.clientY;
      if (!p.dragging) {
        if (Math.abs(ev.clientY - p.startY) < SLOP) return;
        // A tag alone among its siblings has nowhere to go.
        if (p.siblings.length < 2) return;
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
  }, [props.tags.map((t) => t.id + t.name).join(",")]);

  useEffect(
    () => () => {
      stop.current();
      clearTimeout(settleTimer.current);
    },
    [],
  );

  // How far a block moves: the dragged one with the pointer, and siblings
  // between its place and its gap one block toward the place it left.
  const offset = (id: string) => {
    if (!drag) return 0;
    if (id === drag.id) return drag.dy;
    const i = drag.siblings.indexOf(id);
    if (i < 0) return 0;
    if (drag.from < drag.over && i > drag.from && i <= drag.over) return -drag.shift;
    if (drag.from > drag.over && i >= drag.over && i < drag.from) return drag.shift;
    return 0;
  };

  const branch = (node: TagNode, parent: string, siblings: TagNode[]) => {
    const t = node.tag;
    const lifted = drag?.id === t.id;
    const y = offset(t.id);
    const open = node.children.length > 0 && !collapsed.has(t.id);
    return (
      <div
        key={t.id}
        data-branch={t.id}
        class={"branch" + (lifted ? " lifted" + (drag!.settling ? " settling" : "") : "")}
        style={y ? { transform: `translateY(${y}px)` } : undefined}
      >
        <button
          data-tag={t.id}
          class="row"
          style={node.depth ? { paddingLeft: `${7 + node.depth * INDENT}px` } : undefined}
          aria-current={props.view === t.id}
          aria-haspopup="menu"
          aria-expanded={node.children.length ? open : undefined}
          title={drag ? undefined : `${t.name} · Drag to reorder · Right-click for options`}
          onPointerDown={(e) => onPointerDown(e, node, parent, siblings)}
          onClick={() => {
            if (!suppressClick.current) props.onOpen(t.id);
          }}
          onKeyDown={(e) => {
            if (!node.children.length) return;
            if (e.key === "ArrowRight" && !open) toggle(t.id, true);
            else if (e.key === "ArrowLeft" && open) toggle(t.id, false);
            else return;
            e.preventDefault();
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
          {nests ? (
            <span
              class={"twisty" + (node.children.length ? (open ? " open" : "") : " none")}
              aria-hidden="true"
              title={node.children.length ? (open ? "Collapse" : "Expand") : undefined}
              onPointerDown={(e) => node.children.length && e.stopPropagation()}
              onClick={(e) => {
                if (!node.children.length) return;
                e.stopPropagation();
                toggle(t.id);
              }}
            >
              {node.children.length ? (
                <svg width="10" height="10" viewBox="0 0 10 10">
                  <path d="M3.5 2l3 3-3 3" stroke="currentColor" stroke-width="1.4" fill="none" stroke-linecap="round" stroke-linejoin="round" />
                </svg>
              ) : null}
            </span>
          ) : null}
          <Tile tag={t} />
          <span class="name">{node.depth ? leafName(t.name) : t.name}</span>
          <span class="count">{t.count || ""}</span>
        </button>
        {open ? <div class="tag-rows nested">{node.children.map((c) => branch(c, t.id, node.children))}</div> : null}
      </div>
    );
  };

  return (
    <div ref={list} class={"tag-rows" + (drag ? " sorting" : "") + (frozen ? " frozen" : "")}>
      {tree.map((n) => branch(n, "", tree))}
    </div>
  );
}
