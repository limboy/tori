import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "preact/hooks";
import { isCallError } from "mygo-runtime";
import { Files, Posts, Tags, events, type Counts, type Post, type Tag, type TagInput } from "./mygo";
import { Markdown } from "./markdown";
import { COLORS, TagEditor, TagMenu, TagPill, Tile } from "./tags";
import { Composer, sizeLabel } from "./composer";

const PAGE = 50;
const message = (e: unknown) => (isCallError(e) || e instanceof Error ? e.message : String(e));

const pad = (n: number) => String(n).padStart(2, "0");
const dayKey = (ms: number) => {
  const d = new Date(ms);
  return `${d.getFullYear()}-${d.getMonth()}-${d.getDate()}`;
};
function dayLabel(ms: number) {
  const d = new Date(ms);
  const now = new Date();
  const start = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime();
  const that = new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
  const days = Math.round((start - that) / 86400000);
  if (days === 0) return "Today";
  if (days === 1) return "Yesterday";
  const opts: Intl.DateTimeFormatOptions = { weekday: "long", month: "short", day: "numeric" };
  if (d.getFullYear() !== now.getFullYear()) opts.year = "numeric";
  return d.toLocaleDateString(undefined, opts);
}
const clock = (ms: number) => {
  const d = new Date(ms);
  return `${pad(d.getHours())}:${pad(d.getMinutes())}`;
};

type Editor = { tag?: Tag } | null;

const ALL_ICON = "M3 4.5h10M3 8h10M3 11.5h6";
const UNTAGGED_ICON = "M3 3h5.5l4.5 4.5-5.5 5.5L3 8.5zM6 6h.01";

function SidebarIcon() {
  return (
    <svg width="18" height="18" viewBox="0 0 18 18" aria-hidden="true">
      <rect x="2" y="3" width="14" height="12" rx="2.5" stroke="currentColor" stroke-width="1.5" fill="none" />
      <path d="M7 3v12" stroke="currentColor" stroke-width="1.5" />
    </svg>
  );
}

function FixedRow(props: { name: string; path: string; color: string; count: number; current: boolean; onClick: () => void }) {
  return (
    <button class="row" aria-current={props.current} onClick={props.onClick}>
      <span class="tile" style={{ width: "28px", height: "28px", borderRadius: "7px", background: `linear-gradient(180deg, color-mix(in srgb, ${props.color} 52%, #fff), ${props.color})` }}>
        <svg width="15" height="15" viewBox="0 0 16 16" aria-hidden="true">
          <path d={props.path} stroke="currentColor" stroke-width="1.6" fill="none" stroke-linecap="round" stroke-linejoin="round" />
        </svg>
      </span>
      <span class="name">{props.name}</span>
      <span class="count">{props.count || ""}</span>
    </button>
  );
}

export function App() {
  const [tags, setTags] = useState<Tag[]>([]);
  const [counts, setCounts] = useState<Counts>({ all: 0, untagged: 0 });
  const [view, setView] = useState("all");
  const [search, setSearch] = useState("");
  const [query, setQuery] = useState("");
  const [posts, setPosts] = useState<Post[]>([]);
  const [hasMore, setHasMore] = useState(false);
  const [loaded, setLoaded] = useState(false);
  const [narrow, setNarrow] = useState(() => matchMedia("(max-width: 760px)").matches);
  const [side, setSide] = useState(() => !matchMedia("(max-width: 760px)").matches);
  const [editor, setEditor] = useState<Editor>(null);
  const [retag, setRetag] = useState<number | null>(null);
  const [toast, setToast] = useState<{ text: string; undo?: () => void } | null>(null);
  const [lightbox, setLightbox] = useState<string | null>(null);
  const [openText, setOpenText] = useState<Set<string>>(new Set());
  const [fresh, setFresh] = useState<number | null>(null);
  const [drag, setDrag] = useState<{ id: string; over?: string } | null>(null);

  const feed = useRef<HTMLDivElement>(null);
  const searchRef = useRef<HTMLInputElement>(null);
  const draftRef = useRef<HTMLTextAreaElement>(null);
  const atBottom = useRef(true);
  const toBottom = useRef(true);
  const restore = useRef<number | null>(null);
  const seq = useRef(0);
  const loadingOlder = useRef(false);
  const postsRef = useRef(posts);
  postsRef.current = posts;
  const toastTimer = useRef<number | undefined>(undefined);

  const byId = useMemo(() => new Map(tags.map((t) => [t.id, t])), [tags]);
  const viewTag = byId.get(view);

  const showToast = (text: string, undo?: () => void) => {
    clearTimeout(toastTimer.current);
    setToast({ text, undo });
    toastTimer.current = window.setTimeout(() => setToast(null), undo ? 6000 : 2500);
  };

  const loadTags = useCallback(async () => {
    const [t, c] = await Promise.all([Tags.list(), Posts.counts()]);
    setTags(t);
    setCounts(c);
  }, []);

  const loadFeed = useCallback(
    async (keep = 0) => {
      const my = ++seq.current;
      const page = await Posts.list({ view, search: query, beforeTime: 0, beforeID: 0, limit: Math.max(PAGE, keep) });
      if (my !== seq.current) return;
      setPosts(page.posts.slice().reverse());
      setHasMore(page.hasMore);
      setLoaded(true);
    },
    [view, query],
  );

  const loadOlder = async () => {
    const oldest = postsRef.current[0];
    if (!oldest || loadingOlder.current) return;
    loadingOlder.current = true;
    const my = seq.current;
    try {
      const page = await Posts.list({ view, search: query, beforeTime: oldest.createdAt, beforeID: oldest.id, limit: PAGE });
      if (my !== seq.current) return;
      const el = feed.current;
      restore.current = el ? el.scrollHeight - el.scrollTop : null;
      setPosts((p) => [...page.posts.slice().reverse(), ...p]);
      setHasMore(page.hasMore);
    } finally {
      loadingOlder.current = false;
    }
  };

  // First load, and reload whenever any window changes the data.
  useEffect(() => {
    loadTags();
    return events.toriChanged.on((c) => {
      loadTags();
      if (c.what === "library") {
        // Settings opened another library: start over in All posts.
        setView("all");
        setSearch("");
        setQuery("");
        toBottom.current = true;
        loadFeedRef.current();
      } else loadFeedRef.current(postsRef.current.length);
    });
  }, []);
  const loadFeedRef = useRef(loadFeed);
  loadFeedRef.current = loadFeed;

  useEffect(() => {
    toBottom.current = true;
    loadFeed();
  }, [loadFeed]);

  // Search as you type, a beat behind.
  useEffect(() => {
    const t = setTimeout(() => setQuery(search.trim()), 150);
    return () => clearTimeout(t);
  }, [search]);

  // Keep the newest post in view, or the reading position when older posts arrive.
  useLayoutEffect(() => {
    const el = feed.current;
    if (!el) return;
    if (restore.current != null) {
      el.scrollTop = el.scrollHeight - restore.current;
      restore.current = null;
    } else if (toBottom.current || atBottom.current) {
      el.scrollTop = el.scrollHeight;
      toBottom.current = false;
    }
  }, [posts]);

  useEffect(() => {
    const mq = matchMedia("(max-width: 760px)");
    const on = () => {
      setNarrow(mq.matches);
      setSide(!mq.matches);
    };
    mq.addEventListener("change", on);
    return () => mq.removeEventListener("change", on);
  }, []);

  // Shortcuts: ⌘F search, ⌘\ sidebar, ⌘0 all posts, ⌘1–9 tags, ⌘L the composer.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (!(e.metaKey || e.ctrlKey) || e.altKey) return;
      if (e.key === "f") {
        e.preventDefault();
        setSide(true);
        requestAnimationFrame(() => searchRef.current?.focus());
      } else if (e.key === "\\") {
        e.preventDefault();
        setSide((s) => !s);
      } else if (e.key === "l") {
        e.preventDefault();
        draftRef.current?.focus();
      } else if (/^[0-9]$/.test(e.key)) {
        e.preventDefault();
        const n = Number(e.key);
        go(n === 0 ? "all" : (tags[n - 1]?.id ?? view));
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [tags, view]);

  const go = (v: string) => {
    setView(v);
    setRetag(null);
    if (narrow) setSide(false);
    requestAnimationFrame(() => draftRef.current?.focus());
  };

  const createTag = async (name: string) => {
    const t = await Tags.create({ name, icon: "🏷️", color: COLORS[tags.length % COLORS.length]! });
    setTags((ts) => [...ts, t]);
    return t;
  };

  const saveTag = async (input: TagInput) => {
    if (editor?.tag) await Tags.update(editor.tag.id, input);
    else {
      const t = await Tags.create(input);
      setTags((ts) => [...ts, t]);
      go(t.id);
    }
    setEditor(null);
  };

  const deleteTag = async () => {
    const t = editor?.tag;
    if (!t) return;
    await Tags.delete(t.id);
    setEditor(null);
    if (view === t.id) setView("all");
    showToast(`Deleted ${t.name}`);
  };

  const removePost = async (p: Post) => {
    try {
      await Posts.delete(p.id);
      showToast("Post deleted", () => {
        Posts.restore(p.id);
        setToast(null);
      });
    } catch (e) {
      showToast(message(e));
    }
  };

  const copy = async (p: Post) => {
    try {
      await navigator.clipboard.writeText(p.body);
      showToast("Copied");
    } catch {
      showToast("Couldn’t copy");
    }
  };

  const toggleTagOn = (p: Post, id: string) => {
    const next = p.tags.includes(id) ? p.tags.filter((x) => x !== id) : [...p.tags, id];
    setPosts((ps) => ps.map((x) => (x.id === p.id ? { ...x, tags: next } : x)));
    Posts.setTags(p.id, next).catch((e) => showToast(message(e)));
  };

  const dropTag = (overId: string) => {
    if (!drag || drag.id === overId) return setDrag(null);
    const ids = tags.map((t) => t.id).filter((id) => id !== drag.id);
    ids.splice(ids.indexOf(overId), 0, drag.id);
    setTags(ids.map((id) => byId.get(id)!));
    setDrag(null);
    Tags.reorder(ids).catch((e) => showToast(message(e)));
  };

  // Posts grouped by day, oldest first, newest just above the composer.
  const groups: { key: string; label: string; items: Post[] }[] = [];
  for (const p of posts) {
    const k = dayKey(p.createdAt);
    const g = groups[groups.length - 1];
    if (g && g.key === k) g.items.push(p);
    else groups.push({ key: k, label: dayLabel(p.createdAt), items: [p] });
  }

  const title = viewTag ? viewTag.name : view === "untagged" ? "Untagged" : "All posts";
  const total = viewTag ? viewTag.count : view === "untagged" ? counts.untagged : counts.all;
  const sub = query ? `${posts.length}${hasMore ? "+" : ""} matching “${query}”` : `${total} ${total === 1 ? "post" : "posts"}`;

  return (
    <div class="app">
      {side ? (
        <>
          <aside class="side">
            <div class="side-top">
              <button class="icon-btn" aria-label="Hide sidebar" title="Hide sidebar (⌘\)" onClick={() => setSide(false)}>
                <SidebarIcon />
              </button>
            </div>
            <div class="side-scroll">
              <div class="brand">
                <svg width="22" height="22" viewBox="0 0 32 32" aria-hidden="true">
                  <circle cx="14" cy="17" r="11" fill="#e0663f" />
                  <path d="M24 13 L31 15.5 L24 18.5 Z" fill="currentColor" />
                  <circle cx="18" cy="13.5" r="1.8" fill="#fff" />
                </svg>
                tori
              </div>
              <div class="search">
                <svg width="15" height="15" viewBox="0 0 16 16" aria-hidden="true">
                  <circle cx="7" cy="7" r="5" stroke="currentColor" stroke-width="1.6" fill="none" />
                  <path d="M11 11l3.5 3.5" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" />
                </svg>
                <input
                  ref={searchRef}
                  type="search"
                  placeholder="Search"
                  aria-label="Search posts"
                  value={search}
                  onInput={(e) => setSearch(e.currentTarget.value)}
                  onKeyDown={(e) => e.key === "Escape" && setSearch("")}
                />
              </div>
              <div class="list">
                <FixedRow name="All posts" path={ALL_ICON} color="#2b2b30" count={counts.all} current={view === "all"} onClick={() => go("all")} />
                <FixedRow name="Untagged" path={UNTAGGED_ICON} color="#8e8e93" count={counts.untagged} current={view === "untagged"} onClick={() => go("untagged")} />
              </div>
              <div class="list">
                <div class="list-head">
                  <span>Tags</span>
                  <button class="icon-btn small" aria-label="New tag" title="New tag" onClick={() => setEditor({})}>
                    <svg width="14" height="14" viewBox="0 0 14 14" aria-hidden="true">
                      <path d="M7 2v10M2 7h10" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" />
                    </svg>
                  </button>
                </div>
                {tags.map((t) => (
                  <button
                    key={t.id}
                    class={"row" + (drag?.over === t.id && drag.id !== t.id ? " drag-over" : "") + (drag?.id === t.id ? " dragging" : "")}
                    aria-current={view === t.id}
                    draggable
                    title="Drag to reorder · Right-click to edit"
                    onClick={() => go(t.id)}
                    onContextMenu={(e) => {
                      e.preventDefault();
                      setEditor({ tag: t });
                    }}
                    onDragStart={(e) => {
                      e.dataTransfer?.setData("text/plain", t.id);
                      setDrag({ id: t.id });
                    }}
                    onDragOver={(e) => {
                      if (!drag) return;
                      e.preventDefault();
                      if (drag.over !== t.id) setDrag({ ...drag, over: t.id });
                    }}
                    onDrop={(e) => {
                      e.preventDefault();
                      dropTag(t.id);
                    }}
                    onDragEnd={() => setDrag(null)}
                  >
                    <Tile tag={t} />
                    <span class="name">{t.name}</span>
                    <span class="count">{t.count || ""}</span>
                  </button>
                ))}
                {!tags.length ? (
                  <button class="row" onClick={() => setEditor({})}>
                    <span class="tile" style={{ width: "28px", height: "28px", borderRadius: "7px", border: "1px dashed var(--faint)", boxShadow: "none", color: "var(--muted)" }}>
                      +
                    </span>
                    <span class="name" style={{ color: "var(--muted)" }}>
                      Create your first tag
                    </span>
                  </button>
                ) : null}
              </div>
            </div>
          </aside>
          {narrow ? <button class="side-scrim" aria-label="Close sidebar" onClick={() => setSide(false)} /> : null}
        </>
      ) : null}

      <main class="main">
        <header class={"head" + (side && !narrow ? "" : " inset")}>
          {!side ? (
            <button class="icon-btn" aria-label="Show sidebar" title="Show sidebar (⌘\)" onClick={() => setSide(true)}>
              <SidebarIcon />
            </button>
          ) : null}
          {viewTag ? <Tile tag={viewTag} size={24} /> : null}
          <span class="title">{title}</span>
          <span class="sub">{sub}</span>
          {viewTag ? (
            <button class="ghost" onClick={() => setEditor({ tag: viewTag })}>
              Edit tag
            </button>
          ) : null}
        </header>

        <div
          class="feed"
          ref={feed}
          onScroll={(e) => {
            const el = e.currentTarget;
            atBottom.current = el.scrollHeight - el.scrollTop - el.clientHeight < 80;
            if (el.scrollTop < 300 && hasMore) loadOlder();
          }}
        >
          <div class="feed-inner">
            {hasMore ? (
              <div class="more">
                <button class="pill-btn" onClick={loadOlder}>
                  Show earlier posts
                </button>
              </div>
            ) : null}
            {loaded && !posts.length ? (
              <div class="empty">
                {query ? (
                  <>
                    <strong>No posts match “{query}”</strong>Try fewer words, or another tag.
                  </>
                ) : viewTag ? (
                  <>
                    <strong>Nothing in {viewTag.name} yet</strong>What you write below is tagged {viewTag.name}.
                  </>
                ) : view === "untagged" ? (
                  <>
                    <strong>Every post has a tag</strong>Nice and tidy.
                  </>
                ) : (
                  <>
                    <strong>Your first post goes below</strong>Write anything and press Enter. Type # to tag it.
                  </>
                )}
              </div>
            ) : null}
            {groups.map((g) => (
              <section key={g.key}>
                <div class="day">{g.label}</div>
                {g.items.map((p) => {
                  const imgs = p.attachments.filter((a) => a.kind === "image");
                  const others = p.attachments.filter((a) => a.kind !== "image");
                  return (
                    <article key={p.id} class={"post" + (retag === p.id ? " menu-open" : "") + (fresh === p.id ? " fresh" : "")}>
                      <Markdown text={p.body} />
                      {imgs.length ? (
                        <div class={"images" + (imgs.length === 1 ? " one" : "")}>
                          {imgs.map((a) => (
                            <button key={a.id} onClick={() => setLightbox(a.url ?? null)} aria-label={`Open ${a.name}`}>
                              <img src={a.url} alt={a.name} loading="lazy" />
                            </button>
                          ))}
                        </div>
                      ) : null}
                      {others.length ? (
                        <div class="files">
                          {others.map((a) =>
                            a.kind === "text" ? (
                              <button
                                key={a.id}
                                class={"file" + (openText.has(a.id) ? " open" : "")}
                                onClick={() =>
                                  setOpenText((s) => {
                                    const n = new Set(s);
                                    if (n.has(a.id)) n.delete(a.id);
                                    else n.add(a.id);
                                    return n;
                                  })
                                }
                              >
                                <span class="file-row">
                                  <span class="file-ext">TXT</span>
                                  <span style={{ minWidth: 0 }}>
                                    <span class="file-name">{a.name}</span>
                                    <span class="file-meta">
                                      {(a.text ?? "").split("\n").length} lines · {openText.has(a.id) ? "click to fold" : "click to read"}
                                    </span>
                                  </span>
                                </span>
                                <pre>{openText.has(a.id) ? a.text : (a.text ?? "").split("\n").slice(0, 4).join("\n")}</pre>
                              </button>
                            ) : (
                              <button key={a.id} class="file" title="Open with the default app" onClick={() => Files.open(a.id).catch((e) => showToast(message(e)))}>
                                <span class="file-row">
                                  <span class="file-ext">{(a.name.split(".").pop() ?? "").slice(0, 4).toUpperCase() || "FILE"}</span>
                                  <span style={{ minWidth: 0 }}>
                                    <span class="file-name">{a.name}</span>
                                    <span class="file-meta">{sizeLabel(a.size)}</span>
                                  </span>
                                </span>
                              </button>
                            ),
                          )}
                        </div>
                      ) : null}
                      <div class="meta">
                        {p.tags.map((id) => {
                          const t = byId.get(id);
                          return t ? <TagPill key={id} tag={t} onClick={() => go(id)} /> : null;
                        })}
                        <span class="time" title={new Date(p.createdAt).toLocaleString()}>
                          {clock(p.createdAt)}
                        </span>
                        <span class="acts">
                          <button
                            class="act"
                            aria-label="Edit tags"
                            title="Edit tags"
                            onMouseDown={(e) => retag === p.id && e.stopPropagation()}
                            onClick={() => setRetag(retag === p.id ? null : p.id)}
                          >
                            <svg width="14" height="14" viewBox="0 0 14 14" aria-hidden="true">
                              <path d="M5 1.5L3.5 12.5M10.5 1.5L9 12.5M1.5 4.5h11M1 9.5h11" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" />
                            </svg>
                          </button>
                          <button class="act" aria-label="Copy text" title="Copy text" onClick={() => copy(p)}>
                            <svg width="15" height="15" viewBox="0 0 16 16" aria-hidden="true">
                              <rect x="5" y="5" width="9" height="9" rx="2" stroke="currentColor" stroke-width="1.4" fill="none" />
                              <path d="M11 5V3.5A1.5 1.5 0 0 0 9.5 2h-6A1.5 1.5 0 0 0 2 3.5v6A1.5 1.5 0 0 0 3.5 11H5" stroke="currentColor" stroke-width="1.4" fill="none" />
                            </svg>
                          </button>
                          <button class="act" aria-label="Delete post" title="Delete post" onClick={() => removePost(p)}>
                            <svg width="15" height="15" viewBox="0 0 16 16" aria-hidden="true">
                              <path d="M2.5 4h11M6 4V2.5h4V4M4 4l.7 9.5h6.6L12 4" stroke="currentColor" stroke-width="1.4" fill="none" stroke-linejoin="round" stroke-linecap="round" />
                            </svg>
                          </button>
                        </span>
                      </div>
                      {retag === p.id ? (
                        <TagMenu
                          class="below-right"
                          title="Tags on this post"
                          tags={tags}
                          selected={p.tags}
                          onToggle={(id) => toggleTagOn(p, id)}
                          onCreate={(name) => createTag(name).then((t) => toggleTagOn(p, t.id), (e) => showToast(message(e)))}
                          onClose={() => setRetag(null)}
                        />
                      ) : null}
                    </article>
                  );
                })}
              </section>
            ))}
          </div>
        </div>

        <Composer
          tags={tags}
          viewTag={viewTag}
          inputRef={draftRef}
          onCreateTag={createTag}
          onPosted={(p) => {
            toBottom.current = true;
            setFresh(p.id);
            if (query) setSearch("");
            if (view !== "all" && view !== "untagged" && !p.tags.includes(view)) setView("all");
            if (view === "untagged" && p.tags.length) setView("all");
          }}
        />
      </main>

      {editor ? (
        <TagEditor
          tag={editor.tag}
          defaultColor={COLORS[tags.length % COLORS.length]!}
          onSave={saveTag}
          onDelete={editor.tag ? deleteTag : undefined}
          onClose={() => setEditor(null)}
        />
      ) : null}

      {toast ? (
        <div class={"toast" + (toast.undo ? "" : " plain")} role="status">
          {toast.text}
          {toast.undo ? <button onClick={toast.undo}>Undo</button> : null}
        </div>
      ) : null}

      {lightbox ? (
        <button class="lightbox" aria-label="Close image" onClick={() => setLightbox(null)} onKeyDown={(e) => e.key === "Escape" && setLightbox(null)}>
          <img src={lightbox} alt="" />
        </button>
      ) : null}
    </div>
  );
}
