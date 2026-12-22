import { useEffect, useLayoutEffect, useRef, useState } from "preact/hooks";
import type { Tag, TagInput } from "./mygo";
import { Menu } from "./menu";
import { composing } from "./keys";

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

export function PostTags({ ids, tags, onTag }: { ids: string[]; tags: Map<string, Tag>; onTag: (id: string) => void }) {
  if (!ids.length) return null;
  return (
    <div class="post-tags">
      {ids.map((id) => {
        const tag = tags.get(id);
        return tag && (
          <button key={id} class="tag-pill" onClick={() => onTag(id)} title={`Show ${tag.name}`}>
            <Tile tag={tag} size={20} soft />
            <span class="tag-name">{tag.name}</span>
          </button>
        );
      })}
    </div>
  );
}

// Tags nest by name: "Reading/Books" sits under "Reading".

export const MAX_TAG_PART = 40;
export const MAX_TAG_DEPTH = 5;
export const MAX_TAG_LEN = MAX_TAG_DEPTH * MAX_TAG_PART + (MAX_TAG_DEPTH - 1);

const foldASCII = (s: string) => s.replace(/[A-Z]/g, (c) => c.toLowerCase());
const canonTagName = (q: string) =>
  q
    .split("/")
    .map((p) => p.trim().replace(/\s+/g, " "))
    .join("/");

/** The last part of a nested tag's name: "Books" of "Reading/Books". */
export const leafName = (name: string) => name.slice(name.lastIndexOf("/") + 1);

/** Whether the tag named name is nested, at any depth, under the one named parent. */
export const isNestedUnder = (name: string, parent: string) => foldASCII(name).startsWith(foldASCII(parent) + "/");

export type TagNode = { tag: Tag; depth: number; children: TagNode[] };

/** The tags as a tree, each level in the user's order. A tag whose parent
 * is missing (renamed elsewhere mid-sync, say) sits at the top level. */
export function tagTree(tags: Tag[]): TagNode[] {
  const byName = new Map(tags.map((t) => [foldASCII(t.name), t.id]));
  const nodes = new Map(tags.map((t) => [t.id, { tag: t, depth: 0, children: [] } as TagNode]));
  const roots: TagNode[] = [];
  for (const t of tags) {
    const i = t.name.lastIndexOf("/");
    const parent = i > 0 ? nodes.get(byName.get(foldASCII(t.name.slice(0, i))) ?? "") : undefined;
    (parent ?? { children: roots }).children.push(nodes.get(t.id)!);
  }
  const deepen = (list: TagNode[], depth: number) =>
    list.forEach((n) => {
      n.depth = depth;
      deepen(n.children, depth + 1);
    });
  deepen(roots, 0);
  return roots;
}

/** The tree's tag IDs, each tag followed by those nested under it. Under
 * parent ("" for the top level), siblings go in the given order instead. */
export function treeOrder(nodes: TagNode[], parent?: string, siblings?: string[]): string[] {
  const out: string[] = [];
  const walk = (list: TagNode[], key: string) => {
    let order = list;
    if (siblings && key === parent) {
      const at = new Map(list.map((n) => [n.tag.id, n]));
      order = siblings.map((id) => at.get(id)!).filter(Boolean);
    }
    for (const n of order) {
      out.push(n.tag.id);
      walk(n.children, n.tag.id);
    }
  };
  walk(nodes, "");
  return out;
}

/** Where a tag sits among its siblings: their IDs, its index, and its parent's ID ("" at the top). */
export function siblingsOf(nodes: TagNode[], id: string): { parent: string; ids: string[]; index: number } | null {
  const find = (list: TagNode[], parent: string): ReturnType<typeof siblingsOf> => {
    const index = list.findIndex((n) => n.tag.id === id);
    if (index >= 0) return { parent, ids: list.map((n) => n.tag.id), index };
    for (const n of list) {
      const r = find(n.children, n.tag.id);
      if (r) return r;
    }
    return null;
  };
  return find(nodes, "");
}

/** What deleting a tag says when it asks once more. */
export function deleteLabel(tag: Tag, nested: number) {
  const untag = tag.count ? `untag ${tag.count} post${tag.count === 1 ? "" : "s"}` : "";
  if (nested) return `Delete ${nested + 1} tags` + (untag ? `, ${untag}` : "");
  return untag ? `Delete and ${untag}` : "Yes, delete it";
}

/** Prefer an exact path, then a matching path or leaf prefix in sidebar order. */
export function matchTags(tags: Tag[], q: string): Tag[] {
  const search = foldASCII(canonTagName(q));
  if (!search) return tags;
  const rank = (name: string) => {
    const path = foldASCII(name);
    if (path === search) return 0;
    return path.startsWith(search) || leafName(path).startsWith(search) ? 1 : 2;
  };
  return tags.filter((t) => foldASCII(t.name).includes(search)).sort((a, b) => rank(a.name) - rank(b.name));
}

export function canCreate(tags: Tag[], q: string) {
  const parts = canonTagName(q).split("/");
  if (parts.length > MAX_TAG_DEPTH || parts.some((p) => !p || [...p].length > MAX_TAG_PART)) return false;
  const s = foldASCII(parts.join("/"));
  return !tags.some((t) => foldASCII(t.name) === s);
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
  const list = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    list.current?.querySelector(".hi")?.scrollIntoView({ block: "nearest" });
  }, [hi]);
  return (
    <div ref={list} role="listbox" aria-label="Tags" aria-multiselectable="true">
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
          role="option"
          aria-selected={false}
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

/** The same chips and picker for posts, replies and articles. */
export function TagPicker(props: {
  tags: Tag[];
  selected: string[];
  open: boolean;
  onOpen: (open: boolean) => void;
  onToggle: (id: string) => void;
  onCreate: (name: string) => void;
}) {
  const { tags, selected, open, onOpen, onToggle, onCreate } = props;
  return (
    <>
      {selected.map((id) => {
        const tag = tags.find((t) => t.id === id);
        return tag && (
          <span key={id} class="chip">
            <Tile tag={tag} soft />
            <span class="tag-name">{tag.name}</span>
            <button aria-label={`Remove tag ${tag.name}`} onClick={() => onToggle(id)}>
              <svg width="9" height="9" viewBox="0 0 10 10" aria-hidden="true">
                <path d="M2 2l6 6M8 2l-6 6" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" />
              </svg>
            </button>
          </span>
        );
      })}
      <span class="tag-anchor">
        <button class="tool dashed" aria-expanded={open} onMouseDown={(e) => open && e.stopPropagation()} onClick={() => onOpen(!open)}>
          <svg width="13" height="13" viewBox="0 0 14 14" aria-hidden="true">
            <path d="M5 1.5L3.5 12.5M10.5 1.5L9 12.5M1.5 4.5h11M1 9.5h11" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" />
          </svg>
          {selected.length ? "Tag" : "Add tag"}
        </button>
        {open && <TagMenu tags={tags} selected={selected} onToggle={onToggle} onCreate={onCreate} onClose={() => onOpen(false)} />}
      </span>
    </>
  );
}

function TagMenu(props: {
  tags: Tag[];
  selected: string[];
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

  // Open toward the larger space. An edit near the top of a thread
  // needs the menu below it, even though the composer usually sits low.
  useLayoutEffect(() => {
    const el = ref.current!;
    const place = () => {
      const anchor = el.parentElement!.getBoundingClientRect();
      const above = anchor.top > innerHeight - anchor.bottom;
      el.style.left = Math.max(8, Math.min(anchor.left, innerWidth - el.offsetWidth - 8)) + "px";
      el.style.top = above ? "auto" : anchor.bottom + 8 + "px";
      el.style.bottom = above ? innerHeight - anchor.top + 8 + "px" : "auto";
      el.style.maxHeight = Math.min(360, (above ? anchor.top : innerHeight - anchor.bottom) - 16) + "px";
    };
    place();
    window.addEventListener("resize", place);
    document.addEventListener("scroll", place, true);
    return () => {
      window.removeEventListener("resize", place);
      document.removeEventListener("scroll", place, true);
    };
  }, [props.selected]);

  // The search field takes the keys as soon as the menu opens.
  useEffect(() => input.current?.focus(), []);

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
    const t = items[i];
    if (t) {
      props.onToggle(t.id);
      props.onClose();
    } else if (create) {
      props.onCreate(create);
      setQ("");
      setHi(0);
      props.onClose();
    }
  };

  return (
    <div class="pop tag-menu" ref={ref}>
      <input
        ref={input}
        placeholder="Find or create a tag"
        value={q}
        aria-label="Find or create a tag"
        onInput={(e) => {
          setQ(e.currentTarget.value);
          setHi(0);
        }}
        onKeyDown={(e) => {
          if (composing(e)) return;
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
      <TagOptions items={items} selected={props.selected} hi={hi} create={create} onPick={(id) => {
        props.onToggle(id);
        props.onClose();
      }} onCreate={() => pick(items.length)} onHover={setHi} />
    </div>
  );
}

/** The dialog that creates or edits a tag. */
export function TagEditor(props: {
  tag?: Tag;
  /** A new tag's parent: the name starts out nested under it. */
  parent?: Tag;
  /** How many tags are nested under the tag, to go with it if deleted. */
  nested?: number;
  defaultColor: string;
  onSave: (input: TagInput) => Promise<void>;
  onDelete?: () => Promise<void>;
  onClose: () => void;
}) {
  const [name, setName] = useState(props.tag?.name ?? (props.parent ? props.parent.name + "/" : ""));
  const [icon, setIcon] = useState(props.tag?.icon ?? props.parent?.icon ?? "🌱");
  const [color, setColor] = useState(props.tag?.color ?? props.parent?.color ?? props.defaultColor);
  const [err, setErr] = useState("");
  const [confirm, setConfirm] = useState(false);
  const icons = ICONS.includes(icon) ? ICONS : [icon, ...ICONS.slice(0, -1)];
  const nameInput = useRef<HTMLInputElement>(null);

  useLayoutEffect(() => {
    const input = nameInput.current!;
    input.focus();
    input.setSelectionRange(input.value.length, input.value.length);
  }, []);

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
          if (e.key !== "Escape") return;
          e.preventDefault();
          props.onClose();
        }}
      >
        <div class="tag-preview">
          <Tile tag={{ icon, color }} size={52} />
          <div class="tag-preview-text">
            {props.tag ? "Edit tag" : "New tag"}
            <strong title={name.trim()}>{name.trim() || "Untitled"}</strong>
          </div>
        </div>
        <div class="tag-field">
          <label for="tag-name">Name</label>
          <input
            id="tag-name"
            type="text"
            ref={nameInput}
            value={name}
            maxLength={MAX_TAG_LEN}
            onInput={(e) => {
              setName(e.currentTarget.value);
              setErr("");
            }}
            onKeyDown={(e) => {
              if (e.key === "Enter" && !composing(e)) save();
            }}
          />
          <span class="field-hint">Use / to nest tags, like Reading/Books.</span>
        </div>
        <div class="tag-field">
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
            onInput={(e) => {
              const v = [...new Intl.Segmenter().segment(e.currentTarget.value.trim())].map((s) => s.segment);
              if (v.length) setIcon(v[v.length - 1]!);
            }}
          />
        </div>
        <div class="tag-field">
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
                {deleteLabel(props.tag!, props.nested ?? 0)}
              </button>
            ) : (
              <button class="btn danger" onClick={() => setConfirm(true)}>
                Delete tag
              </button>
            )
          ) : null}
          <div class="tag-save-actions">
            <button class="btn" onClick={props.onClose}>
              Cancel
            </button>
            <button class="btn primary" onClick={save}>
              {props.tag ? "Save" : "Create tag"}
            </button>
          </div>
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
  /** How many tags are nested under it, to go with it. */
  nested: number;
  onShow: () => void;
  onEdit: () => void;
  onNew: () => void;
  onMove: (by: -1 | 1) => void;
  onDelete: () => void;
  onClose: () => void;
}) {
  const [confirm, setConfirm] = useState(false);
  const { tag } = props;

  const act = (f: () => void) => () => {
    props.onClose();
    f();
  };

  return (
    <Menu label={`${tag.name} options`} at={{ x: props.x, y: props.y }} onClose={props.onClose}>
      <button class="menu-item" role="menuitem" onClick={act(props.onShow)}>
        Show posts
      </button>
      <button class="menu-item" role="menuitem" onClick={act(props.onEdit)}>
        Edit tag…
      </button>
      <button class="menu-item" role="menuitem" disabled={tag.name.split("/").length >= MAX_TAG_DEPTH} onClick={act(props.onNew)}>
        New nested tag…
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
          {deleteLabel(tag, props.nested)}
        </button>
      ) : (
        <button class="menu-item danger" role="menuitem" onClick={() => setConfirm(true)}>
          Delete tag…
        </button>
      )}
    </Menu>
  );
}
