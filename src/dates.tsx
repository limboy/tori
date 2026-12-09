import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "preact/hooks";
import type { DayCount } from "./mygo";

/** A range of days, as "YYYY-MM-DD"; empty leaves that end open. The heatmap picks a day, a week or a month. */
export type Range = { from: string; to: string };
export type Unit = "day" | "week" | "month";

export const ANY_TIME: Range = { from: "", to: "" };

const pad = (n: number) => String(n).padStart(2, "0");
const ymd = (d: Date) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
const parse = (s: string) => {
  const [y, m, d] = s.split("-").map(Number);
  return new Date(y!, m! - 1, d!);
};
const addDays = (d: Date, n: number) => new Date(d.getFullYear(), d.getMonth(), d.getDate() + n);

/** The first day of the week where the user lives: 1 is Monday, 7 Sunday. */
const firstDay = (() => {
  try {
    const l = new Intl.Locale(navigator.language) as Intl.Locale & { getWeekInfo?: () => { firstDay: number }; weekInfo?: { firstDay: number } };
    return (l.getWeekInfo?.() ?? l.weekInfo)?.firstDay ?? 1;
  } catch {
    return 1;
  }
})();

const weekStart = (d: Date) => addDays(d, -((d.getDay() - (firstDay % 7) + 7) % 7));

function unitOf(unit: Unit, d: Date): Range {
  if (unit === "day") return { from: ymd(d), to: ymd(d) };
  if (unit === "week") return { from: ymd(weekStart(d)), to: ymd(addDays(weekStart(d), 6)) };
  return { from: ymd(new Date(d.getFullYear(), d.getMonth(), 1)), to: ymd(new Date(d.getFullYear(), d.getMonth() + 1, 0)) };
}

/** Which unit a range covers: one day, a week, or a calendar month. */
function unitOfRange(r: Range): Unit {
  if (r.from === r.to) return "day";
  const m = unitOf("month", parse(r.from));
  return m.from === r.from && m.to === r.to ? "month" : "week";
}

/** The range in milliseconds: from the start of its first day to the start of the day after its last. */
export function bounds(r: Range) {
  return {
    from: r.from ? parse(r.from).getTime() : 0,
    to: r.to ? addDays(parse(r.to), 1).getTime() : 0,
  };
}

export const isAnyTime = (r: Range) => !r.from && !r.to;

export function inRange(r: Range, ms: number) {
  const b = bounds(r);
  return (!b.from || ms >= b.from) && (!b.to || ms < b.to);
}

const thisYear = () => new Date().getFullYear();
const dateText = (d: Date, weekday = false) =>
  d.toLocaleDateString(undefined, { weekday: weekday ? "short" : undefined, month: "short", day: "numeric", year: d.getFullYear() !== thisYear() ? "numeric" : undefined });

/** "Today", "Wed, Dec 9", "This week", "Nov 22 – 28", "December", "December 2025". */
export function rangeLabel(r: Range) {
  if (isAnyTime(r)) return "";
  const now = new Date();
  const a = parse(r.from);
  switch (unitOfRange(r)) {
    case "day":
      if (r.from === ymd(now)) return "Today";
      if (r.from === ymd(addDays(now, -1))) return "Yesterday";
      return dateText(a, true);
    case "week": {
      if (r.from === unitOf("week", now).from) return "This week";
      if (r.from === unitOf("week", addDays(now, -7)).from) return "Last week";
      const b = parse(r.to);
      if (a.getFullYear() !== b.getFullYear()) return `${dateText(a)} – ${dateText(b)}`;
      const end = a.getMonth() === b.getMonth() ? String(b.getDate()) : b.toLocaleDateString(undefined, { month: "short", day: "numeric" });
      return `${a.toLocaleDateString(undefined, { month: "short", day: "numeric" })} – ${end}${a.getFullYear() !== thisYear() ? `, ${a.getFullYear()}` : ""}`;
    }
    case "month":
      return a.toLocaleDateString(undefined, { month: "long", year: a.getFullYear() !== thisYear() ? "numeric" : undefined });
  }
}

/** The range for "Nothing written …": "today", "this week", "on Wed, Dec 9", "in December". */
export function rangePhrase(r: Range) {
  const label = rangeLabel(r);
  if (/^(Today|Yesterday|This week|Last week)$/.test(label)) return label.toLowerCase();
  const unit = unitOfRange(r);
  return unit === "day" ? `on ${label}` : unit === "week" ? `in the week of ${dateText(parse(r.from))}` : `in ${label}`;
}

const CELL = 11;
const GAP = 3;
// At least this many weeks, so the heatmap fills the sidebar even with few posts.
const MIN_WEEKS = 15;

/** How dark a day is, from 0 (no posts) to 4, against the busiest day. */
const level = (n: number, max: number) => (n ? Math.min(4, Math.ceil((n / max) * 4)) : 0);

/** A GitHub-style heatmap of posts per day; clicking picks the day, week or month around it. */
export function Heatmap(props: { days: DayCount[]; range: Range; onChange: (r: Range) => void }) {
  const { days, range, onChange } = props;
  const on = !isAnyTime(range);
  const [unit, setUnit] = useState<Unit>(() => (on ? unitOfRange(range) : "day"));
  // The day, week or month under the pointer: what a click would pick.
  const [hover, setHover] = useState<Range | null>(null);
  // The day last clicked, which a new unit is picked around.
  const anchor = useRef<Date | null>(null);
  const scroller = useRef<HTMLDivElement>(null);

  const counts = useMemo(() => new Map(days.map((d) => [d.day, d.count])), [days]);
  const max = useMemo(() => days.reduce((m, d) => Math.max(m, d.count), 1), [days]);
  const today = ymd(new Date());

  // Whole weeks, from the first post (or MIN_WEEKS ago) to this one.
  const weeks = useMemo(() => {
    const end = weekStart(new Date());
    let start = addDays(end, -7 * (MIN_WEEKS - 1));
    if (days[0] && parse(days[0].day) < start) start = weekStart(parse(days[0].day));
    const out: Date[][] = [];
    for (let w = start; w <= end; w = addDays(w, 7)) out.push(Array.from({ length: 7 }, (_, i) => addDays(w, i)));
    return out;
  }, [days[0]?.day, today]);

  // A month's name above the first week that starts in it, when there's room.
  const months = useMemo(() => {
    const out: { col: number; name: string; first: Date }[] = [];
    weeks.forEach((w, col) => {
      const d = w.find((x) => x.getDate() === 1) ?? (col === 0 ? w[0]! : null);
      if (!d) return;
      if (out.length && col - out[out.length - 1]!.col < 3) out.pop();
      out.push({ col, name: d.toLocaleDateString(undefined, { month: "short" }), first: d });
    });
    return out;
  }, [weeks]);

  // Which edges have weeks scrolled out of sight, so they can fade as a hint.
  const [more, setMore] = useState({ left: false, right: false });
  const measure = () => {
    const el = scroller.current;
    if (!el) return;
    const left = el.scrollLeft > 1;
    const right = el.scrollLeft + el.clientWidth < el.scrollWidth - 1;
    setMore((m) => (m.left === left && m.right === right ? m : { left, right }));
  };

  // Start at the newest weeks, and again whenever the span grows.
  useLayoutEffect(() => {
    const el = scroller.current;
    if (el) el.scrollLeft = el.scrollWidth;
    measure();
  }, [weeks.length]);

  useEffect(() => {
    const el = scroller.current;
    if (!el) return;
    const ro = new ResizeObserver(measure);
    ro.observe(el);
    // A plain mouse wheel only scrolls up and down: turn that into going
    // back and forth in time. At either end it scrolls the sidebar again.
    const wheel = (e: WheelEvent) => {
      if (e.ctrlKey || Math.abs(e.deltaX) >= Math.abs(e.deltaY)) return;
      const step = e.deltaY * (e.deltaMode === 1 ? 16 : e.deltaMode === 2 ? el.clientWidth : 1);
      const room = step < 0 ? el.scrollLeft : el.scrollWidth - el.clientWidth - el.scrollLeft;
      if (room <= 1) return;
      e.preventDefault();
      el.scrollLeft += step;
    };
    el.addEventListener("wheel", wheel, { passive: false });
    return () => {
      ro.disconnect();
      el.removeEventListener("wheel", wheel);
    };
  }, []);

  const pick = (u: Unit, d: Date) => {
    anchor.current = d;
    const r = unitOf(u, d);
    onChange(r.from === range.from && r.to === range.to ? ANY_TIME : r);
  };

  const changeUnit = (u: Unit) => {
    setUnit(u);
    if (on) onChange(unitOf(u, anchor.current ?? parse(range.from)));
  };

  const total = (r: Range) => {
    let n = 0;
    for (const [day, c] of counts) if (day >= r.from && day <= r.to) n += c;
    return n;
  };
  const posts = (n: number) => `${n} ${n === 1 ? "post" : "posts"}`;
  const caption = hover
    ? `${posts(total(hover))} · ${rangeLabel(hover)}`
    : on
      ? `${posts(total(range))} · ${rangeLabel(range)}`
      : `Pick a ${unit} to filter`;

  return (
    <div class="list heatmap">
      <div class="list-head">
        <span>Activity</span>
        <div class="units" role="radiogroup" aria-label="Pick by">
          {(["day", "week", "month"] as const).map((u) => (
            <button key={u} role="radio" aria-checked={unit === u} onClick={() => changeUnit(u)}>
              {u[0]!.toUpperCase() + u.slice(1)}
            </button>
          ))}
        </div>
      </div>
      <div class={"heat-scroll" + (more.left ? " more-left" : "") + (more.right ? " more-right" : "")} ref={scroller} onScroll={measure}>
        {/* The weeks stretch to fill the sidebar, and scroll once there are more than fit at CELL. */}
        <div class="heat" style={{ width: `max(100%, ${weeks.length * (CELL + GAP) - GAP}px)` }}>
          <div class="heat-months">
            {months.map((m) => (
              <button
                key={m.col}
                style={{ left: `calc(${m.col} * (100% + ${GAP}px) / ${weeks.length})` }}
                onMouseEnter={() => setHover(unitOf("month", m.first))}
                onMouseLeave={() => setHover(null)}
                onClick={() => {
                  setUnit("month");
                  pick("month", m.first);
                }}
              >
                {m.name}
              </button>
            ))}
          </div>
          <div
            class={"heat-grid" + (hover ? " hovering" : "")}
            style={{ gridTemplateColumns: `repeat(${weeks.length}, minmax(0, 1fr))` }}
            onMouseLeave={() => setHover(null)}>
            {weeks.map((w, col) => (
              <div key={col} class="heat-col">
                {w.map((d) => {
                  const key = ymd(d);
                  if (key > today) return <span key={key} class="heat-cell future" />;
                  const n = counts.get(key) ?? 0;
                  const picked = on && key >= range.from && key <= range.to;
                  const hovered = !!hover && key >= hover.from && key <= hover.to;
                  return (
                    <span
                      key={key}
                      class={"heat-cell" + (picked ? " picked" : "") + (hovered ? " hovered" : "") + (key === today ? " today" : "")}
                      data-level={level(n, max)}
                      aria-label={`${posts(n)} on ${dateText(d, true)}`}
                      onMouseEnter={() => setHover(unitOf(unit, d))}
                      onClick={() => pick(unit, d)}
                    />
                  );
                })}
              </div>
            ))}
          </div>
        </div>
      </div>
      <div class={"heat-foot" + (on ? " on" : "")}>
        <span class="heat-caption">{caption}</span>
        {on ? (
          <button class="list-clear" onClick={() => onChange(ANY_TIME)}>
            Clear
          </button>
        ) : (
          <span class="heat-legend" aria-hidden="true">
            {[0, 1, 2, 3, 4].map((l) => (
              <span key={l} class="heat-cell" data-level={l} />
            ))}
          </span>
        )}
      </div>
    </div>
  );
}
