import { useEffect, useLayoutEffect, useRef, useState } from "preact/hooks";
import type { Tag, TagInput } from "./mygo";

export const ICONS = ["💡", "📖", "⁉️", "🧭", "🐦", "🧪", "🏃", "💬", "🎬", "🍜", "🌱", "🎧", "✈️", "💰", "🧠", "🏷️", "📝", "🎨", "💻", "❤️", "🏠", "📷", "🎮", "⭐"];
export const COLORS = ["#5f7fa8", "#7d5bd0", "#e0663f", "#1f8a9e", "#3f9b5c", "#c9962a", "#c4473a", "#d0569a", "#55555c"];

export const softBg = (c: string) => `color-mix(in srgb, ${c} 24%, var(--card))`;

export function Tile({ tag, size = 24, soft = false }: { tag: Pick<Tag, "icon" | "color">; size?: number; soft?: boolean }) {
  return (
    <span
      class="tile"
      aria-hidden="true"
      style={{
        width: `${size}px`,
        height: `${size}px`,
        borderRadius: `${Math.round(size / 4)}px`,
        fontSize: `${Math.round(size * 0.57)}px`,
        background: soft ? softBg(tag.color) : tag.color,
        boxShadow: soft ? "none" : undefined,
      }}
    >
      {tag.icon}
    </span>
  );
}

export function TagPill({ tag, onClick }: { tag: Tag; onClick: () => void }) {
  return (
    <button class="tag-pill" onClick={onClick} title={`Show ${tag.name}`}>
      <Tile tag={tag} size={20} soft />
      {tag.name}
    </button>
  );
}

/** Tags matching q, best matches first, then by how often they are used. */
export function matchTags(tags: Tag[], q: string): Tag[] {
  const s = q.trim().toLowerCase();
  // Keep the user's own order, so rows never move while a menu is open.
  if (!s) return tags;
  return tags
    .filter((t) => t.name.toLowerCase().includes(s))
    .sort((a, b) => Number(b.name.toLowerCase().startsWith(s)) - Number(a.name.toLowerCase().startsWith(s)));
}

export function canCreate(tags: Tag[], q: string) {
  const s = q.trim().toLowerCase();
  return !!s && !tags.some((t) => t.name.toLowerCase() === s);
}

/** The options of a tag picker. The last index is "Create" when offered. */
export function TagOptions(props: {
  items: Tag[];
  selected: string[];
  hi: number;
  create?: string;
  onPick: (id: string) => void;
  onCreate: (name: string) => void;
  onHover?: (i: number) => void;
}) {
  const { items, selected, hi, create } = props;
  return (
    <div role="listbox" aria-label="Tags">
      {items.map((t, i) => (
        <button
          key={t.id}
          role="option"
          aria-selected={selected.includes(t.id)}
          class={"opt" + (i === hi ? " hi" : "")}
          onMouseDown={(e) => e.preventDefault()}
          onMouseEnter={() => props.onHover?.(i)}
          onClick={() => props.onPick(t.id)}
        >
          <Tile tag={t} size={26} />
          <span class="name">{t.name}</span>
          <span class="count">{t.count || ""}</span>
          <span class="check">{selected.includes(t.id) ? "✓" : ""}</span>
        </button>
      ))}
      {create ? (
        <button
          class={"opt" + (hi === items.length ? " hi" : "")}
          onMouseDown={(e) => e.preventDefault()}
          onMouseEnter={() => props.onHover?.(items.length)}
          onClick={() => props.onCreate(create)}
        >
          <span class="plus">+</span>
          <span class="name">Create “{create.trim()}”</span>
        </button>
      ) : null}
      {!items.length && !create ? <div class="pop-hint">No tags yet. Type a name to create one.</div> : null}
    </div>
  );
}

/** A picker with its own search field, for the composer's Tag button and for retagging a post. */
export function TagMenu(props: {
  tags: Tag[];
  selected: string[];
  class: string;
  title: string;
  onToggle: (id: string) => void;
  onCreate: (name: string) => void;
  onClose: () => void;
}) {
  const [q, setQ] = useState("");
  const [hi, setHi] = useState(0);
  const ref = useRef<HTMLDivElement>(null);
  const input = useRef<HTMLInputElement>(null);
  const items = matchTags(props.tags, q);
  const create = canCreate(props.tags, q) ? q : undefined;
  const total = items.length + (create ? 1 : 0);

  useEffect(() => {
    const away = (e: MouseEvent) => {
      if (ref.current && !ref.current.contains(e.target as Node)) props.onClose();
    };
    const esc = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.preventDefault();
        props.onClose();
      }
    };
    document.addEventListener("mousedown", away);
    document.addEventListener("keydown", esc);
    return () => {
      document.removeEventListener("mousedown", away);
      document.removeEventListener("keydown", esc);
    };
  }, [props.onClose]);

  const pick = (i: number) => {
    input.current?.focus();
    const t = items[i];
    if (t) props.onToggle(t.id);
    else if (create) {
      props.onCreate(create);
      setQ("");
    }
  };

  return (
    <div class={"pop " + props.class} ref={ref}>
      <div class="pop-hint">{props.title}</div>
      <input
        ref={input}
        autoFocus
        placeholder="Find or create a tag"
        value={q}
        aria-label="Find or create a tag"
        onInput={(e) => {
          setQ(e.currentTarget.value);
          setHi(0);
        }}
        onKeyDown={(e) => {
          if (e.key === "ArrowDown") {
            e.preventDefault();
            setHi((hi + 1) % Math.max(total, 1));
          } else if (e.key === "ArrowUp") {
            e.preventDefault();
            setHi((hi - 1 + total) % Math.max(total, 1));
          } else if (e.key === "Enter") {
            e.preventDefault();
            pick(hi);
          }
        }}
      />
      <TagOptions items={items} selected={props.selected} hi={hi} create={create} onPick={props.onToggle} onCreate={props.onCreate} onHover={setHi} />
    </div>
  );
}

/** The dialog that creates or edits a tag. */
export function TagEditor(props: {
  tag?: Tag;
  defaultColor: string;
  onSave: (input: TagInput) => Promise<void>;
  onDelete?: () => Promise<void>;
  onClose: () => void;
}) {
  const [name, setName] = useState(props.tag?.name ?? "");
  const [icon, setIcon] = useState(props.tag?.icon ?? "🌱");
  const [color, setColor] = useState(props.tag?.color ?? props.defaultColor);
  const [err, setErr] = useState("");
  const [confirm, setConfirm] = useState(false);
  const icons = ICONS.includes(icon) ? ICONS : [icon, ...ICONS.slice(0, -1)];

  const save = async () => {
    try {
      await props.onSave({ name, icon, color });
    } catch (e) {
      setErr(e instanceof Error ? e.message : String(e));
    }
  };

  return (
    <div class="scrim" onMouseDown={(e) => e.target === e.currentTarget && props.onClose()}>
      <div
        class="dialog"
        role="dialog"
        aria-label={props.tag ? "Edit tag" : "New tag"}
        onKeyDown={(e) => {
          if (e.key === "Escape") props.onClose();
        }}
      >
        <div style={{ display: "flex", alignItems: "center", gap: "14px" }}>
          <Tile tag={{ icon, color }} size={52} />
          <div>
            <div style={{ fontSize: "13px", color: "var(--faint)" }}>{props.tag ? "Edit tag" : "New tag"}</div>
            <div style={{ fontSize: "20px", fontWeight: 600 }}>{name.trim() || "Untitled"}</div>
          </div>
        </div>
        <div class="field">
          <label for="tag-name">Name</label>
          <input
            id="tag-name"
            type="text"
            autoFocus
            value={name}
            maxLength={40}
            onInput={(e) => {
              setName(e.currentTarget.value);
              setErr("");
            }}
            onKeyDown={(e) => {
              if (e.key === "Enter" && !e.isComposing) save();
            }}
          />
        </div>
        <div class="field">
          <span class="label">Icon</span>
          <div class="icons">
            {icons.map((ic) => (
              <button key={ic} aria-label={`Icon ${ic}`} aria-pressed={ic === icon} onClick={() => setIcon(ic)}>
                {ic}
              </button>
            ))}
          </div>
          <input
            type="text"
            aria-label="Or type any emoji"
            placeholder="Or type any emoji"
            style={{ height: "36px", fontSize: "15px" }}
            onInput={(e) => {
              const v = [...new Intl.Segmenter().segment(e.currentTarget.value.trim())].map((s) => s.segment);
              if (v.length) setIcon(v[v.length - 1]!);
            }}
          />
        </div>
        <div class="field">
          <span class="label">Colour</span>
          <div class="colors">
            {COLORS.map((c) => (
              <button key={c} aria-label={`Colour ${c}`} aria-pressed={c === color} style={{ background: c }} onClick={() => setColor(c)} />
            ))}
          </div>
        </div>
        {err ? <div class="err">{err}</div> : null}
        <div class="dialog-actions">
          {props.onDelete ? (
            confirm ? (
              <button class="btn danger solid" autoFocus onClick={() => props.onDelete!()}>
                {props.tag?.count ? `Delete and untag ${props.tag.count} post${props.tag.count === 1 ? "" : "s"}` : "Yes, delete it"}
              </button>
            ) : (
              <button class="btn danger" onClick={() => setConfirm(true)}>
                Delete tag
              </button>
            )
          ) : null}
          <span style={{ flex: 1 }} />
          <button class="btn" onClick={props.onClose}>
            Cancel
          </button>
          <button class="btn primary" onClick={save}>
            {props.tag ? "Save" : "Create tag"}
          </button>
        </div>
      </div>
    </div>
  );
}

/** The right-click menu of a sidebar tag. Deleting asks once more in place. */
export function TagContextMenu(props: {
  tag: Tag;
  x: number;
  y: number;
  canMoveUp: boolean;
  canMoveDown: boolean;
  onShow: () => void;
  onEdit: () => void;
  onMove: (by: -1 | 1) => void;
  onDelete: () => void;
  onClose: () => void;
}) {
  const ref = useRef<HTMLDivElement>(null);
  const [pos, setPos] = useState({ left: props.x, top: props.y });
  const [confirm, setConfirm] = useState(false);
  const { tag } = props;

  // Keep the menu inside the window, flipping it up or left near an edge.
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    const { width, height } = el.getBoundingClientRect();
    const pad = 8;
    const left = props.x + width + pad > innerWidth ? Math.max(pad, props.x - width) : props.x;
    const top = props.y + height + pad > innerHeight ? Math.max(pad, props.y - height) : props.y;
    setPos({ left, top });
    el.querySelector<HTMLButtonElement>("button:not(:disabled)")?.focus();
  }, [props.x, props.y]);

  useEffect(() => {
    const away = (e: Event) => {
      if (ref.current && !ref.current.contains(e.target as Node)) props.onClose();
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
  }, [props.onClose]);

  const keys = (e: KeyboardEvent) => {
    if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      props.onClose();
    } else if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      const items = [...(ref.current?.querySelectorAll<HTMLButtonElement>("button:not(:disabled)") ?? [])];
      const i = items.indexOf(document.activeElement as HTMLButtonElement);
      const n = items.length;
      items[(i + (e.key === "ArrowDown" ? 1 : -1) + n) % n]?.focus();
    }
  };

  const act = (f: () => void) => () => {
    props.onClose();
    f();
  };

  return (
    <div class="menu" role="menu" aria-label={`${tag.name} options`} ref={ref} style={{ left: `${pos.left}px`, top: `${pos.top}px` }} onKeyDown={keys}>
      <button class="menu-item" role="menuitem" onClick={act(props.onShow)}>
        Show posts
      </button>
      <button class="menu-item" role="menuitem" onClick={act(props.onEdit)}>
        Edit tag…
      </button>
      <div class="menu-sep" role="separator" />
      <button class="menu-item" role="menuitem" disabled={!props.canMoveUp} onClick={act(() => props.onMove(-1))}>
        Move up
      </button>
      <button class="menu-item" role="menuitem" disabled={!props.canMoveDown} onClick={act(() => props.onMove(1))}>
        Move down
      </button>
      <div class="menu-sep" role="separator" />
      {confirm ? (
        <button class="menu-item danger confirm" role="menuitem" ref={(b) => b?.focus()} onClick={act(props.onDelete)}>
          {tag.count ? `Delete and untag ${tag.count} post${tag.count === 1 ? "" : "s"}` : "Yes, delete it"}
        </button>
      ) : (
        <button class="menu-item danger" role="menuitem" onClick={() => setConfirm(true)}>
          Delete tag…
        </button>
      )}
    </div>
  );
}
