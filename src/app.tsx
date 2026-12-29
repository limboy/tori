import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "preact/hooks";
import { isCallError } from "mygo-runtime";
import { Agents, Files, Links, Posts, Settings, Tags, type Tag, type TagInput, events, type Profile, type AgentRun, type Counts, type DayCount, type Post } from "./mygo";
import { FoldingMarkdown, Markdown, openTasks, setMentionable } from "./markdown";
import { Avatar } from "./avatar";
import { useAgentRuns, useAgents } from "./agents";
import { Composer, Glyph, isVideo, type Context } from "./composer";
import { ARTICLE_ICON, ArticleEditor, clearArticleDraft, readTime, saveArticleDraft, type ArticleClose, type ArticleText } from "./article";
import { FileRow, PastedText, mediaRefs } from "./media";
import { Video } from "./video";
import { CommentActions, Heart, PostList, timeAgo } from "./thread";
import { AnswerIcon, MoreIcon, PinIcon, ReplyIcon } from "./icons";
import { loadPages, refreshSelection, selectionAfterLoad, toggleSelection, useThread, type FeedSelection } from "./feed";
import { ImageStrip, Timeline, POSTS_ICON, ReferenceCard, LinkedPosts, cardsOf, clock, dayLabel, headline } from "./timeline";
import { TagList } from "./taglist";
import { COLORS, PostTags, TagContextMenu, TagEditor, Tile, isNestedUnder, siblingsOf, tagTree, treeOrder } from "./tags";
import { Menu } from "./menu";
import { composing } from "./keys";
import { Lightbox, type MediaItem, type MediaView } from "./lightbox";
import { Shortcuts } from "./shortcuts";
import { Empty } from "./bird";
import { highlight, searchTerms } from "./search";
import { ANY_TIME, Heatmap, bounds, inRange, isAnyTime, rangeLabel, rangePhrase, type Range } from "./dates";

const PAGE = 50;
const VIEW_NAMES = {
  activities: "Activities",
  posts: "Posts",
  articles: "Articles",
  favorites: "Favorites",
  tasks: "Tasks",
  untagged: "Untagged",
  trash: "Trash",
} as const;
const message = (e: unknown) => (isCallError(e) || e instanceof Error ? e.message : String(e));

const SIDEBAR_OVERLAY = "(max-width: 720px)";
type FixedView = keyof typeof VIEW_NAMES;

/** The article being written: a new one, maybe brought back after it was closed, or one being edited. */
type Writing = { key: number; post?: Post; seed?: ArticleText } | null;

const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`;

const ALL_ICON = "M2 8.5h2.5l1.8-4.5 3.4 8 1.8-3.5H14";
const FAVORITE_ICON = "M8 13.3C4.3 11 2.2 8.8 2.2 6.3 2.2 4.4 3.5 3 5.2 3c1.2 0 2.2.7 2.8 1.8C8.6 3.7 9.6 3 10.8 3c1.7 0 3 1.4 3 3.3 0 2.5-2.1 4.7-5.8 7z";
const SEARCH_ICON = "M7 2a5 5 0 1 1 0 10A5 5 0 1 1 7 2M11 11l3 3";
const TASKS_ICON = "M4 2.5h8A1.5 1.5 0 0 1 13.5 4v8a1.5 1.5 0 0 1-1.5 1.5H4A1.5 1.5 0 0 1 2.5 12V4A1.5 1.5 0 0 1 4 2.5zM5.5 8.2l1.8 1.8 3.2-3.8";
const UNTAGGED_ICON = "M3 3h5.5l4.5 4.5-5.5 5.5L3 8.5zM6 6h.01";
const TRASH_ICON = "M2.5 4h11M6 4V2.5h4V4M4 4l.7 9.5h6.6L12 4";
const RESTORE_ICON = "M3 8a5 5 0 1 0 1.5-3.6M3 2.5v2.5h2.5";
const EDIT_ICON = "M10.6 2.9l2.5 2.5M3 13l.6-3 7.6-7.6a1.3 1.3 0 0 1 1.8 0l.7.7a1.3 1.3 0 0 1 0 1.8L6.1 12.4z";
const COPY_ICON = "M7 5h5a2 2 0 0 1 2 2v5a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V7a2 2 0 0 1 2-2zM11 5V3.5A1.5 1.5 0 0 0 9.5 2h-6A1.5 1.5 0 0 0 2 3.5v6A1.5 1.5 0 0 0 3.5 11H5";
const LINK_ICON = "M6.8 9.2a2.6 2.6 0 0 0 3.7 0l2.2-2.2a2.6 2.6 0 0 0-3.7-3.7l-.9.9M9.2 6.8a2.6 2.6 0 0 0-3.7 0L3.3 9a2.6 2.6 0 0 0 3.7 3.7l.9-.9";
/** A post's text with the task on a line ticked or unticked, as SetTask saves it. */
function withTask(body: string, line: number, done: boolean) {
  const lines = body.split("\n");
  if (lines[line] != null) lines[line] = lines[line]!.replace(/\[[ xX]\]/, done ? "[x]" : "[ ]");
  return lines.join("\n");
}
const byNewest = (a: Post, b: Post) => b.createdAt - a.createdAt || (a.id < b.id ? 1 : a.id > b.id ? -1 : 0);

/** A post's link, to paste in another post or another app. */
const postURL = (id: string) => `tori://post/${id}`;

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
      <span class="tile" style={{ width: "22px", height: "22px", borderRadius: "6px", background: props.color }}>
        <svg width="13" height="13" viewBox="0 0 16 16" aria-hidden="true">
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
  const byId = useMemo(() => new Map(tags.map((t) => [t.id, t])), [tags]);
  const tree = useMemo(() => tagTree(tags), [tags]);
  const [editor, setEditor] = useState<{ tag?: Tag; parent?: Tag } | null>(null);
  const [menu, setMenu] = useState<{ tag: Tag; x: number; y: number } | null>(null);
  const closeMenu = useCallback(() => setMenu(null), []);
  const sideScroll = useRef<HTMLDivElement>(null);
  const [counts, setCounts] = useState<Counts>({ all: 0, activities: 0, posts: 0, articles: 0, favorites: 0, tasks: 0, untagged: 0, trash: 0 });
  const [view, setView] = useState("activities");
  const viewTag = byId.get(view);
  const [search, setSearch] = useState("");
  const [query, setQuery] = useState("");
  const terms = useMemo(() => searchTerms(query), [query]);
  const [range, setRange] = useState<Range>(ANY_TIME);
  const [days, setDays] = useState<DayCount[]>([]);
  const [posts, setPosts] = useState<Post[]>([]);
  const [hasMore, setHasMore] = useState(false);
  const [selected, setSelected] = useState("");
  const [selection, setSelection] = useState<FeedSelection | null>(null);
  const [deleting, setDeleting] = useState(false);
  // A link can lead outside the filtered list. Back returns to its selection.
  const [linked, setLinked] = useState("");
  const active = linked || selected;
  const [shownView, setShownView] = useState<string>();
  const loaded = shownView === view;
  const [narrow, setNarrow] = useState(() => matchMedia(SIDEBAR_OVERLAY).matches);
  const [side, setSide] = useState(!narrow);
  // One menu, opened from ··· in the feed or in the thread.
  const [postMenu, setPostMenu] = useState<{ id: string; at: HTMLElement; feed: boolean } | null>(null);
  const feedMenu = !!postMenu?.feed;
  const closePostMenu = useCallback(() => setPostMenu(null), []);
  const menuAct = (f: () => void) => () => {
    setPostMenu(null);
    f();
  };
  // The post whose edit form shows in its place in a thread.
  const [editing, setEditing] = useState<string | null>(null);
  // The post being edited in a popup over the feed.
  const [feedEditing, setFeedEditing] = useState<Post | null>(null);
  // The post whose inline reply form is open in the feed.
  const [feedReply, setFeedReply] = useState<string | null>(null);
  // The article editor replaces the reader while writing.
  const [writing, setWriting] = useState<Writing>(null);
  // Keeps the editor mounted when a new article is published while it is open.
  const writingSeq = useRef(0);
  const newWriting = (w: { post?: Post; seed?: ArticleText }): Writing => ({ key: ++writingSeq.current, ...w });
  const [toast, setToast] = useState<{ text: string; undo?: () => void; action?: string } | null>(null);
  // The picture or video in the viewer, among the others it can step to.
  const [lightbox, setLightbox] = useState<MediaView | null>(null);
  const [shortcuts, setShortcuts] = useState(false);
  const openMedia = (items: MediaItem[], at: number) => setLightbox({ items, at });
  const [openText, setOpenText] = useState<Set<string>>(new Set());
  const [badVideos, setBadVideos] = useState<Set<string>>(new Set());
  const [fresh, setFresh] = useState<string | null>(null);
  // The post just written, while it slides into the list.
  const [arrived, setArrived] = useState("");
  const arrivedTimer = useRef<number | undefined>(undefined);
  // Keep only unfinished replies mounted, including any uploads in progress.
  const drafts = useRef(new Map<string, Context>());
  const [replyTo, setReplyTo] = useState<string>();

  const feed = useRef<HTMLDivElement>(null);
  // Where the list was scrolled to, to come back to it from a thread.
  const listScroll = useRef(0);
  const lastOpened = useRef("");
  const detail = useRef<HTMLDivElement>(null);
  const searchRef = useRef<HTMLInputElement>(null);
  const draftRef = useRef<HTMLTextAreaElement>(null);
  const feedReplyRef = useRef<HTMLTextAreaElement>(null);
  const replyRef = useRef<HTMLTextAreaElement>(null);
  const atBottom = useRef(false);
  /** Where the open edit form was in the thread, to hold it there. */
  const formTop = useRef<{ id: string; top: number } | null>(null);
  const [focusOn, setFocusOn] = useState("");
  const seq = useRef(0);
  const loadingOlder = useRef(false);
  const postsRef = useRef(posts);
  postsRef.current = posts;
  const toastTimer = useRef<number | undefined>(undefined);
  // Posts ticked in Tasks, as they are now. One whose last task was ticked
  // stays there until you leave, rather than vanishing under the pointer.
  const kept = useRef(new Map<string, Post>());

  // Agents answer the posts that mention them; runs are those writing, or that couldn't.
  const [profile, setProfile] = useState<Profile>({ username: "" });
  useEffect(() => {
    Settings.profile().then(setProfile, (e) => showToast(message(e)));
    return events.toriProfile.on(setProfile);
  }, []);
  const agents = useAgents();
  const agentByName = useMemo(() => new Map(agents.map((a) => [a.name, a])), [agents]);
  const runs = useAgentRuns();
  useMemo(() => setMentionable(agents.map((a) => a.name)), [agents]);

  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    const tick = window.setInterval(() => setNow(Date.now()), 60000);
    return () => clearInterval(tick);
  }, []);
  const favorites = view === "favorites";
  const articles = view === "articles";
  const tasks = view === "tasks";
  const trash = view === "trash";
  const deleted = trash && !linked;
  const dated = !isAnyTime(range);
  const { from, to } = dated ? bounds(range) : { from: 0, to: 0 };

  const showToast = (text: string, undo?: () => void, action = "Undo") => {
    clearTimeout(toastTimer.current);
    setToast({ text, undo, action });
    toastTimer.current = window.setTimeout(() => setToast(null), undo ? 5000 : 2200);
  };

  const sidebarVersion = useRef(0);
  const loadSidebar = useCallback(async () => {
    const request = ++sidebarVersion.current;
    const [list, counts] = await Promise.all([Tags.list(), Posts.counts()]);
    if (request !== sidebarVersion.current) return;
    setTags(list);
    setCounts(counts);
    // A tag can disappear in another window or via the CLI.
    setView((v) => Object.hasOwn(VIEW_NAMES, v) || list.some((t) => t.id === v) ? v : "activities");
  }, []);

  const loadFeed = useCallback(
    async (keep = 0) => {
      const my = ++seq.current;
      const page = await loadPages({ view, search: query, from, to }, Math.max(PAGE, keep), () => my === seq.current);
      if (!page || my !== seq.current) return;
      let list = page.posts;
      if (view === "tasks" && kept.current.size) {
        const ids = new Set(list.map((p) => p.id));
        for (const p of list) if (kept.current.has(p.id)) kept.current.set(p.id, p);
        // Those that are done now, among the posts the page reaches back to.
        const oldest = list[list.length - 1];
        const done = [...kept.current.values()].filter((k) => !ids.has(k.id) && (!page.hasMore || !oldest || byNewest(k, oldest) < 0));
        if (done.length) list = [...list, ...done].sort(byNewest);
      }
      setPosts(list);
      setHasMore(page.hasMore);
      setShownView(view);
      setSelected((id) => selectionAfterLoad(id, list));
      setSelection((current) => refreshSelection(current, list));
    },
    [view, query, from, to],
  );

  const loadOlder = async () => {
    const oldest = postsRef.current.at(-1);
    if (!oldest || loadingOlder.current) return;
    loadingOlder.current = true;
    const my = seq.current;
    try {
      const page = await Posts.list({ view, search: query, from, to, beforeTime: oldest.createdAt, beforeID: oldest.id, beforePinned: oldest.pinned, limit: PAGE });
      if (my !== seq.current) return;
      setPosts((p) => [...p, ...page.posts]);
      setHasMore(page.hasMore);
    } catch (e) {
      showToast(message(e));
    } finally {
      loadingOlder.current = false;
    }
  };

  // First load, and reload whenever any window changes the data.
  useEffect(() => {
    loadSidebar().catch((e) => showToast(message(e)));
    const reload = (keep?: number) => loadFeedRef.current(keep).catch((e) => showToast(message(e)));
    return events.toriChanged.on((c) => {
      loadSidebar().catch((e) => showToast(message(e)));
      if (c.what === "library") {
        // Settings opened another library: start over in Activities.
        setView("activities");
        setSelection(null);
        setEditor(null);
        setMenu(null);
        drafts.current.clear();
        setReplyTo(undefined);
        setSearch("");
        setQuery("");
        setRange(ANY_TIME);
        setSelected("");
        setLinked("");
        setFeedEditing(null);
        setFeedReply(null);
        setWriting(null);
        kept.current.clear();
        listToTop();
        reload();
      } else reload(postsRef.current.length);
    });
  }, []);
  const loadFeedRef = useRef(loadFeed);
  loadFeedRef.current = loadFeed;

  useEffect(() => {
    let current = true;
    const loadDays = async () => {
      // The heatmap keeps what it shows when the count fails; the list reports it.
      const days = await Posts.days(view).catch(() => null);
      if (current && days) setDays(days);
    };
    loadDays();
    const off = events.toriChanged.on(loadDays);
    return () => {
      current = false;
      off();
    };
  }, [view]);

  useEffect(() => {
    listToTop();
    setSelection(null);
    kept.current.clear();
    loadFeed().catch((e) => showToast(message(e)));
  }, [loadFeed]);

  // Search as you type, a beat behind.
  useEffect(() => {
    const t = setTimeout(() => {
      if (query === search.trim()) return;
      setLinked("");
      setSelected("");
      setQuery(search.trim());
    }, 150);
    return () => clearTimeout(t);
  }, [search, query]);

  useEffect(() => {
    const overlay = matchMedia(SIDEBAR_OVERLAY);
    const sidebarChanged = () => {
      setNarrow(overlay.matches);
      setSide(!overlay.matches);
    };
    overlay.addEventListener("change", sidebarChanged);
    return () => overlay.removeEventListener("change", sidebarChanged);
  }, []);

  const back = () => (linked ? setLinked("") : select(""));
  const composerHidden = trash || articles || favorites || tasks;

  // The new-post box, from wherever you are; views without one give way to Activities.
  const newPost = () => {
    if (active || writing || selection) select("");
    if (composerHidden) go("activities");
    requestAnimationFrame(() => draftRef.current?.focus());
  };

  // What the menu bar's items ask for.
  const command = useRef((_: string) => {});
  command.current = (name) => {
    if (editor || lightbox || feedEditing) return;
    if (name === "shortcuts") setShortcuts(true);
    else {
      setShortcuts(false);
      if (name === "new-post") newPost();
      else if (name === "new-article" && !writing) startArticle();
    }
  };
  useEffect(() => events.toriCommand.on((c) => command.current(c.name)), []);

  // The keys listed in shortcuts.tsx, for the whole window.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (editor || lightbox || shortcuts || feedEditing || e.defaultPrevented || composing(e)) return;
      const mod = (e.metaKey || e.ctrlKey) && !e.altKey;
      if ((e.key === "Escape" || (mod && e.key === "[")) && active && !writing) {
        // An open edit isn't kept, so Esc outside it doesn't throw it away.
        if (e.key === "Escape" && editing) return;
        e.preventDefault();
        // With something written, Esc only leaves the text; press it again to go back.
        const field = document.activeElement;
        if (e.key === "Escape" && field instanceof HTMLTextAreaElement && field.value) field.blur();
        else back();
        return;
      }
      if (!mod) return;
      if (e.key === "n" && !e.shiftKey) {
        e.preventDefault();
        newPost();
      } else if (e.key === "/") {
        e.preventDefault();
        setShortcuts(true);
      } else if (e.key === "f") {
        e.preventDefault();
        setSide(true);
        requestAnimationFrame(() => searchRef.current?.focus());
      } else if (e.key === "\\") {
        e.preventDefault();
        setSide((s) => !s);
      } else if (e.key === "l") {
        e.preventDefault();
        if (active && !writing && replyRef.current) replyRef.current.focus();
        else if (!writing) newPost();
      } else if (/^[0-9]$/.test(e.key)) {
        const next = e.key === "0" ? "activities" : tree[Number(e.key) - 1]?.tag.id;
        if (next) {
          e.preventDefault();
          go(next);
        }
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [view, active, linked, selection, writing, narrow, tree, editor, editing, feedEditing, lightbox, shortcuts]);

  // Drafts without a title stay in localStorage; Discard/Cancel explicitly drop or revert edits.
  const closeWriting = (outcome?: ArticleClose) => {
    setWriting(null);
    if (!outcome) return;
    if (outcome.kind === "discarded") {
      if (outcome.postId) showToast("Article discarded", () => undelete([outcome.postId!]));
      else if (outcome.text) {
        const seed = outcome.text;
        showToast("Draft discarded", () => {
          saveArticleDraft(undefined, seed);
          setWriting(newWriting({ seed }));
          setToast(null);
        });
      }
      return;
    }
    if (outcome.kind === "cancelled") {
      if (outcome.reverted) showToast("Changes discarded");
      return;
    }
    if (outcome.kind !== "draft" || !outcome.text || outcome.text.title.trim() || !outcome.text.body.trim()) return;
    const label = outcome.postId ? "Add a title to save — edits kept as draft" : "Draft saved";
    const keyId = outcome.postId;
    showToast(label, () => {
      clearArticleDraft(keyId);
      setToast(null);
    }, "Discard");
  };

  const startArticle = () => {
    setEditing(null);
    setWriting(newWriting({}));
  };

  const select = (id: string) => {
    if (writing) closeWriting();
    setFeedEditing(null);
    setFeedReply(null);
    setSelection(null);
    setLinked("");
    setSelected(id);
    if (id) lastOpened.current = id;
    if (narrow) setSide(false);
  };

  const listToTop = () => {
    listScroll.current = 0;
    feed.current?.scrollTo(0, 0);
  };

  const go = (v: string) => {
    select("");
    setView(v);
    listToTop();
  };

  const rememberTag = (tag: Tag) => {
    setTags((ts) => ts.some((t) => t.id === tag.id) ? ts : [...ts, tag]);
    return tag;
  };

  const createTag = async (name: string) =>
    rememberTag(await Tags.create({ name, icon: "🏷️", color: COLORS[tags.length % COLORS.length]! }));

  const saveTag = async (input: TagInput) => {
    if (editor?.tag) await Tags.update(editor.tag.id, input);
    else go(rememberTag(await Tags.create(input)).id);
    setEditor(null);
  };

  const nestedCount = (tag: Tag) => tags.filter((t) => isNestedUnder(t.name, tag.name)).length;

  const deleteTag = async (tag: Tag) => {
    try {
      await Tags.delete(tag.id);
      setEditor(null);
      if (view === tag.id || (viewTag && isNestedUnder(viewTag.name, tag.name))) go("activities");
      showToast(`Deleted ${tag.name}`);
    } catch (e) {
      showToast(message(e));
    }
  };

  const reorder = (ids: string[]) => {
    setTags(ids.map((id) => byId.get(id)!));
    Tags.reorder(ids).catch((e) => {
      showToast(message(e));
      loadSidebar().catch((err) => showToast(message(err)));
    });
  };

  const menuTag = menu && byId.get(menu.tag.id);
  const siblings = menuTag && siblingsOf(tree, menuTag.id);
  const moveTag = (by: -1 | 1) => {
    if (!siblings) return;
    const { parent, index: i } = siblings;
    const ids = [...siblings.ids];
    const j = i + by;
    if (j < 0 || j >= ids.length) return;
    [ids[i], ids[j]] = [ids[j]!, ids[i]!];
    reorder(treeOrder(tree, parent, ids));
  };

  const followLink = (id: string) => {
    if (writing) closeWriting();
    setFeedEditing(null);
    setFeedReply(null);
    setSelection(null);
    if (narrow) setSide(false);
    setLinked(id === selected && !trash ? "" : id);
    if (id === active) setFocusOn(id);
  };

  const posted = (p: Post) => {
    setSearch("");
    setQuery("");
    if (dated && !inRange(range, p.createdAt)) setRange(ANY_TIME);
    const matches = view === "activities" || view === "posts" || (tasks && openTasks(p.body) > 0)
      || (view === "untagged" && !p.tags.length)
      || p.tags.some((id) => id === view || (viewTag && isNestedUnder(byId.get(id)?.name ?? "", viewTag.name)));
    if (!p.title && !matches) setView("activities");
    listToTop();
    // Once only: the list plays its animations again whenever it comes back.
    setArrived(p.id);
    clearTimeout(arrivedTimer.current);
    arrivedTimer.current = window.setTimeout(() => setArrived(""), 1500);
  };

  // Keep the handler stable so selecting a row doesn't re-render every post's Markdown.
  const linkHandler = useRef(followLink);
  linkHandler.current = followLink;
  const openThread = useCallback((id: string) => linkHandler.current(id), []);
  useEffect(() => {
    const off = events.toriOpenPost.on((l) => openThread(l.id));
    Links.take().then((id) => id && openThread(id));
    return off;
  }, [openThread]);

  const answer = (post: Post) => {
    setReplyTo(post.id);
    setEditing(null);
    requestAnimationFrame(() => replyRef.current?.focus());
  };

  const toggleFavorite = (p: Post) => Posts.setFavorite(p.id, !p.favorite).catch((e) => showToast(message(e)));
  // Pinning moves the post, maybe out of sight: say where it went.
  const togglePin = (p: Post) =>
    Posts.setPinned(p.id, !p.pinned).then(() => showToast(p.pinned ? "Unpinned" : "Pinned to the top"), (e) => showToast(message(e)));

  const undelete = async (ids: string[]) => {
    setToast(null);
    try {
      for (const id of ids) await Posts.restore(id);
    } catch (e) {
      showToast(message(e));
    }
  };

  const removePosts = async (ids: Set<string>) => {
    if (!ids.size || deleting) return;
    setDeleting(true);
    try {
      await Posts.deleteMany([...ids]);
      for (const id of ids) kept.current.delete(id);
      setReplyTo((id) => id && ids.has(id) ? undefined : id);
      setSelection(null);
      const gone = [...ids];
      showToast(gone.length > 1 ? `Moved ${gone.length} items to Trash` : "Moved to Trash", () => undelete(gone));
    } catch (e) {
      showToast(message(e));
    } finally {
      setDeleting(false);
    }
  };

  const copyLink = async (p: Post) => {
    try {
      await navigator.clipboard.writeText(postURL(p.id));
      showToast("Link copied");
    } catch {
      showToast("Couldn’t copy");
    }
  };

  const restorePost = async (p: Post) => {
    try {
      await Posts.restore(p.id);
      showToast("Post restored");
    } catch (e) {
      showToast(message(e));
    }
  };

  const deleteForever = async (p: Post) => {
    try {
      if (await Posts.deleteForever(p.id)) showToast("Deleted forever");
    } catch (e) {
      showToast(message(e));
    }
  };

  const emptyTrash = async () => {
    try {
      if (await Posts.emptyTrash()) showToast("Trash emptied");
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

  // Deleted items are only available in the Trash page, never in a live thread.
  const thread = useThread(deleted ? "" : active);
  // The list and a thread take turns: picking a row opens it in the list's place.
  const listOnly = !active && !writing;
  const trashed = deleted ? posts.find((p) => p.id === selected) : undefined;
  const visible = trashed ? [trashed] : thread?.page?.posts ?? [];
  const root = trashed?.id ?? thread?.page?.root ?? "";
  const rootPost = visible.find((p) => p.id === root);
  const reading = !!rootPost?.title;
  const fixed = Object.hasOwn(VIEW_NAMES, view) ? view as FixedView : "activities";
  const title = viewTag?.name ?? VIEW_NAMES[fixed];
  const total = viewTag?.count ?? counts[fixed];
  const target = replyTo ?? drafts.current.get(root)?.post.id;
  const reply = visible.find((p) => p.id === target) ?? rootPost;
  const composers = new Map(drafts.current);
  if (!deleted && reply) composers.set(root, { post: reply });

  useLayoutEffect(() => {
    setEditing((id) => !deleted && id === active ? id : null);
    setReplyTo(undefined);
    setPostMenu(null);
    setFocusOn(active);
    atBottom.current = false;
  }, [active, deleted]);

  // New replies go above older ones. An open edit form stays where it is on
  // screen when they arrive, or when an agent's reply above it grows.
  useLayoutEffect(() => {
    const el = detail.current;
    const form = editing && el?.querySelector<HTMLElement>(`[data-post="${CSS.escape(editing)}"]`);
    if (!el || !form) {
      formTop.current = null;
      return;
    }
    const top = form.offsetTop;
    if (formTop.current?.id === editing) el.scrollTop += top - formTop.current.top;
    formTop.current = { id: editing, top };
  }, [thread, runs, editing]);

  // Opening a long article starts at the title. Selecting a reply in
  // search results jumps to that reply, even deep inside the thread.
  useLayoutEffect(() => {
    const el = detail.current;
    if (!el || writing || !visible.length) return;
    if (focusOn) {
      const target = el.querySelector(`[data-post="${CSS.escape(focusOn)}"]`);
      if (!target && focusOn !== active) return;
      if (target && focusOn !== root) {
        target.scrollIntoView({ block: "center" });
        setFresh(focusOn);
      } else el.scrollTop = 0;
      setFocusOn("");
    } else if (atBottom.current && !editing) {
      el.scrollTop = el.scrollHeight;
    }
  }, [thread, trashed, runs, focusOn, writing]);

  // Ticking a task saves at once; the checkbox has already moved.
  const toggleTask = (p: Post, line: number, done: boolean) => {
    if (tasks && posts.some((item) => item.id === p.id)) {
      const now = kept.current.get(p.id) ?? p;
      kept.current.set(p.id, { ...now, body: withTask(now.body, line, done) });
    }
    return Posts.setTask(p.id, line, done).catch((e) => {
      kept.current.delete(p.id);
      showToast(message(e));
      loadFeedRef.current(postsRef.current.length);
    });
  };

  const openFeedReply = (post: Post) => {
    setFeedReply(post.id);
    requestAnimationFrame(() => feedReplyRef.current?.focus());
  };
  const closeFeedReply = (posted: boolean) => {
    const id = feedReply;
    setFeedReply(null);
    // Cancelling goes back to the row; after posting, its focus ring would only distract.
    if (id && !posted) requestAnimationFrame(() => focusRow(id));
  };

  // Mark what was searched for, in the list and in the thread opened from it.
  useEffect(() => highlight(terms), [terms, posts, thread, trashed, shownView, openText, editing, writing, listOnly]);

  const content = (p: Post, author: string, fold?: "wide" | "narrow") => {
    // An article's text places its files; those it doesn't show after it, as a post's do.
    const placed = p.title ? mediaRefs(p.body) : [];
    const loose = placed.length ? p.attachments.filter((a) => !placed.includes(a.id)) : p.attachments;
    const imgs = loose.filter((a) => a.kind === "image");
    const videos = loose.filter((a) => a.url && !badVideos.has(a.id) && isVideo(a));
    const others = loose.filter((a) => a.kind !== "image" && !videos.includes(a));
    return (
      <>
        {p.title ? (
          <header class="reader-head">
            <h1 class="reader-title">{p.title}</h1>
            <span class="reader-meta">
              <bdi>{author}</bdi> · {dayLabel(p.createdAt)} · {readTime(p.body)}
              {p.pinned ? <span class="pin-note" aria-label="Pinned" title="Pinned"><PinIcon size={12} /> Pinned</span> : null}
            </span>
          </header>
        ) : null}
        {p.body ? (
          <FoldingMarkdown
            text={p.body}
            article={!!p.title}
            // A search shows the whole post, as a match can be anywhere in it.
            fold={terms.length ? undefined : fold}
            host={
              p.title
                ? {
                    files: new Map(p.attachments.map((a) => [a.id, a])),
                    onOpenImage: (url, source) => {
                      const scope = source?.closest(".md");
                      const imgs = mediaRefs(p.body)
                        .map((id) => p.attachments.find((a) => a.id === id))
                        .filter((a): a is typeof p.attachments[number] => !!a && a.kind === "image" && !!a.url);
                      const items: MediaItem[] = imgs.map((a) => ({
                        kind: "image",
                        url: a.url!,
                        name: a.name,
                        source: scope?.querySelector<HTMLElement>(`[data-media-id="${CSS.escape(a.id)}"]`) ?? (a.url === url ? source : null),
                      }));
                      const at = Math.max(0, imgs.findIndex((a) => a.url === url));
                      openMedia(items.length ? items : [{ kind: "image", url, source }], at);
                    },
                    onOpenVideo: (item) => openMedia([item], 0),
                    onSize: (id, w, h) => Files.setSize(id, w, h).catch(() => {}),
                  }
                : undefined
            }
            cards={cardsOf(p)}
            onToggle={deleted ? undefined : (line, done) => toggleTask(p, line, done)}
            onOpenPost={openThread}
          />
        ) : null}
        {imgs.length ? <ImageStrip images={imgs} onOpen={openMedia} /> : null}
        {videos.length ? (
          <div class="videos">
            {videos.map((a) => (
              // One that won't load is shown as a file again, to open elsewhere.
              <Video
                key={a.id}
                src={a.url!}
                name={a.name}
                width={a.width}
                height={a.height}
                onError={() => setBadVideos((s) => new Set(s).add(a.id))}
                onSize={(w, h) => Files.setSize(a.id, w, h).catch(() => {})}
                onOpen={(item) => openMedia([item], 0)}
              />
            ))}
          </div>
        ) : null}
        {others.length ? (
          <div class="files">
            {others.map((a) =>
              a.kind === "text" ? (
                <PastedText
                  key={a.id}
                  a={a}
                  open={openText.has(a.id)}
                  onToggle={() =>
                    setOpenText((s) => {
                      const n = new Set(s);
                      if (n.has(a.id)) n.delete(a.id);
                      else n.add(a.id);
                      return n;
                    })
                  }
                />
              ) : (
                <FileRow key={a.id} a={a} onError={(e) => showToast(message(e))} />
              ),
            )}
          </div>
        ) : null}
      </>
    );
  };

  // An agent writing its reply to a post, under the post; or why it couldn't.
  const agentRun = (r: AgentRun) => {
    const failed = r.state === "failed";
    return (
      <div key={r.id} class={"agent-run" + (failed ? " failed" : "")} role="status">
        <div class="agent-run-head">
          <Avatar agent name={r.agent} avatar={agentByName.get(r.agent)?.avatar} size={20} />
          <span class="author-name">@{r.agent}</span>
          <span class="agent-run-status">
            {failed ? "couldn’t reply" : r.activity ? `is using ${r.activity}` : r.text ? "is writing" : "is thinking"}
            {failed ? null : <span class="dots" aria-hidden="true" />}
          </span>
          <span class="agent-run-acts">
            {failed ? (
              <>
                <button class="act" onClick={() => Agents.retry(r.id).catch((e) => showToast(message(e)))}>
                  Retry
                </button>
                <button class="act" onClick={() => Agents.stop(r.id)}>
                  Dismiss
                </button>
              </>
            ) : (
              <button class="act" title="Stop writing" onClick={() => Agents.stop(r.id)}>
                Stop
              </button>
            )}
          </span>
        </div>
        {failed ? (
          <div class="agent-run-error">{r.error}</div>
        ) : r.text ? (
          <div class="agent-run-text">
            <Markdown text={r.text} />
          </div>
        ) : null}
      </div>
    );
  };

  const shown = `${posts.length}${hasMore ? "+" : ""}`;
  const item = view === "posts" ? "post" : articles ? "article" : "item";
  const sub =
    query && dated
      ? `${shown} matching “${query}” · ${rangeLabel(range)}`
      : query
        ? `${shown} matching “${query}”`
        : dated
          ? `${shown} ${posts.length === 1 && !hasMore ? item : item + "s"} · ${rangeLabel(range)}`
          : tasks
            ? `${total} open ${total === 1 ? "task" : "tasks"}`
            : plural(total, item, item + "s");

  const menuPost = postMenu && (feedMenu ? posts : visible).find((p) => p.id === postMenu.id);
  const closeFeedEdit = () => {
    const id = feedEditing?.id;
    setFeedEditing(null);
    if (id) requestAnimationFrame(() => focusRow(id));
  };

  const editPost = (post: Post) => {
    if (feedMenu) {
      if (writing?.post?.id === post.id) return;
      if (post.title) setWriting(newWriting({ post }));
      else setFeedEditing(post);
      return;
    }
    if (post.title) setWriting(newWriting({ post }));
    else setEditing(post.id);
  };

  const headInset = !side || narrow;

  const focusRow = (id: string) => {
    feed.current?.querySelector<HTMLElement>(`.preview-date[aria-describedby="preview-${CSS.escape(id)}"]`)?.focus({ preventScroll: true });
  };
  const toggleRow = (id: string, shift = false) => {
    if (deleting) return;
    setFeedReply(null);
    setSelection((current) => toggleSelection(current, id, posts, shift));
    focusRow(id);
  };

  // Back on the list: where it was scrolled to, with the row just read in focus.
  useLayoutEffect(() => {
    const el = feed.current;
    if (!listOnly || !el) return;
    el.scrollTop = listScroll.current;
    const id = lastOpened.current;
    if (id) focusRow(id);
  }, [listOnly]);
  const notice = toast ? (
    <div class={"toast" + (toast.undo ? "" : " plain")} role="status">
      {toast.text}
      {toast.undo ? <button onClick={toast.undo}>{toast.action ?? "Undo"}</button> : null}
    </div>
  ) : null;

  return (
    <div class="app">
      <aside class={"side" + (side ? "" : " closed")}>
        <div class="side-top">
          <button class="icon-btn" aria-label="Hide sidebar" title="Hide sidebar (⌘\)" onClick={() => setSide(false)}>
            <SidebarIcon />
          </button>
        </div>
        <div class="search">
          <svg width="14" height="14" viewBox="0 0 16 16" aria-hidden="true">
            <circle cx="7" cy="7" r="5" stroke="currentColor" stroke-width="1.6" fill="none" />
            <path d="M11 11l3.5 3.5" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" />
          </svg>
          <input
            ref={searchRef}
            type="search"
            placeholder="Search"
            aria-label="Search posts, comments and replies"
            value={search}
            onInput={(e) => setSearch(e.currentTarget.value)}
            onKeyDown={(e) => {
              if (composing(e)) return;
              if (e.key === "Escape") {
                // Clears the search, then leaves the field.
                e.preventDefault();
                if (search) setSearch("");
                else e.currentTarget.blur();
              } else if (e.key === "ArrowDown" && listOnly) {
                e.preventDefault();
                feed.current?.querySelector<HTMLElement>(".preview-date")?.focus();
              }
            }}
          />
          <span class="hint" aria-hidden="true">⌘F</span>
        </div>
        <div class="side-scroll" ref={sideScroll}>
          <div class="list">
            <FixedRow name={VIEW_NAMES.activities} path={ALL_ICON} color="light-dark(#e05730, #e8683f)" count={counts.activities} current={view === "activities"} onClick={() => go("activities")} />
            <FixedRow name={VIEW_NAMES.posts} path={POSTS_ICON} color="#5f7fa8" count={counts.posts} current={view === "posts"} onClick={() => go("posts")} />
            <FixedRow name={VIEW_NAMES.articles} path={ARTICLE_ICON} color="#c08a2c" count={counts.articles} current={articles} onClick={() => go("articles")} />
            <FixedRow name={VIEW_NAMES.favorites} path={FAVORITE_ICON} color="#d0486a" count={counts.favorites} current={favorites} onClick={() => go("favorites")} />
            <FixedRow name={VIEW_NAMES.tasks} path={TASKS_ICON} color="#3f9b6c" count={counts.tasks} current={tasks} onClick={() => go("tasks")} />
            <FixedRow name={VIEW_NAMES.untagged} path={UNTAGGED_ICON} color="light-dark(#9a9aa0, #77777e)" count={counts.untagged} current={view === "untagged"} onClick={() => go("untagged")} />
            <FixedRow name={VIEW_NAMES.trash} path={TRASH_ICON} color="light-dark(#77777d, #5f5f66)" count={counts.trash} current={trash} onClick={() => go("trash")} />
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
            <TagList
              tree={tree}
              tags={tags}
              view={view}
              scroller={sideScroll}
              onOpen={go}
              onMenu={(tag, x, y) => setMenu({ tag, x, y })}
              onReorder={reorder}
            />
            {!tags.length ? (
              <button class="row" onClick={() => setEditor({})}>
                <span class="tile" style={{ width: "22px", height: "22px", borderRadius: "6px", border: "1px dashed var(--faint)", boxShadow: "none", color: "var(--muted)" }}>
                  +
                </span>
                <span class="name" style={{ color: "var(--muted)" }}>
                  Create your first tag
                </span>
              </button>
            ) : null}
          </div>
        </div>
        <div class="side-foot">
          <Heatmap days={days} range={range} onChange={(next) => {
            setLinked("");
            setSelected("");
            setRange(next);
          }} />
        </div>
      </aside>
      {narrow ? <button class={"side-scrim" + (side ? "" : " closed")} aria-label="Close sidebar" tabIndex={side ? 0 : -1} onClick={() => setSide(false)} /> : null}

      <section class="timeline" aria-label={title} hidden={!listOnly} onKeyDown={(e) => {
        if (!selection || deleting || e.defaultPrevented) return;
        if (e.key === "Escape") {
          e.preventDefault();
          setSelection(null);
        } else if (e.metaKey && e.key === "Backspace") {
          e.preventDefault();
          removePosts(selection.ids);
        }
      }}>
        <header class={"head" + (headInset ? " inset" : "")}>
          <button class="icon-btn reveal" aria-label="Show sidebar" title="Show sidebar (⌘\)" onClick={() => setSide(true)}>
            <SidebarIcon />
          </button>
          {viewTag && <Tile tag={viewTag} />}
          <div class="timeline-title">
            <span class="title">{title}</span>
            {selection ? (
              <span class="sub" role="status">{selection.ids.size} selected</span>
            ) : !viewTag && <span class="sub" title={sub}>{sub}</span>}
          </div>
          {trash && counts.trash ? (
            <button class="ghost" aria-label="Empty Trash" onClick={emptyTrash}>
              Empty<span> Trash</span>
            </button>
          ) : null}
          {selection ? (
            <>
              <button class="ghost" disabled={deleting} onClick={() => setSelection(null)}>Cancel</button>
              <button class="btn danger delete-selection" title="Move to Trash (⌘⌫)" aria-label="Delete"
                disabled={deleting || !selection.ids.size} onClick={() => removePosts(selection.ids)}>
                <Glyph d={TRASH_ICON} />
                <span>Delete</span>
              </button>
            </>
          ) : view === "activities" || articles ? (
            <button class="write-btn icon" aria-label="Write article" title="Write article" disabled={!!writing} onClick={startArticle}>
              <Glyph d={EDIT_ICON} size={18} />
            </button>
          ) : null}
        </header>

        <div
          class="feed previews"
          ref={feed}
          onScroll={(e) => {
            const el = e.currentTarget;
            el.parentElement!.toggleAttribute("data-scrolled", el.scrollTop > 2);
            if (listOnly) listScroll.current = el.scrollTop;
            if (el.scrollHeight - el.scrollTop - el.clientHeight < 300 && loaded && hasMore) loadOlder();
          }}
        >
          {loaded && !posts.length ? (
            query ? (
              <Empty icon={SEARCH_ICON} title={`No posts match “${query}”`}>
                {dated ? "Try fewer words, or another date." : "Try fewer words, or switch views."}
              </Empty>
            ) : trash && !dated ? (
              <Empty icon={TRASH_ICON} title="Trash is empty">Deleted posts stay here for 30 days.</Empty>
            ) : dated ? (
              <Empty title={`Nothing written ${rangePhrase(range)}`}>Pick another date, or clear it.</Empty>
            ) : favorites ? (
              <Empty icon={FAVORITE_ICON} title="No favorites yet">Click the heart on a post to add it here.</Empty>
            ) : tasks ? (
              <Empty icon={TASKS_ICON} title="Nothing to do">
                Write a line like “- [ ] call the bank” in a post, and tick it here when it’s done.
              </Empty>
            ) : articles ? (
              <Empty icon={ARTICLE_ICON} title="No articles yet">Choose Write article to get started.</Empty>
            ) : viewTag ? (
              <Empty title={`No posts tagged “${viewTag.name}”`}>Write below to add one.</Empty>
            ) : view === "untagged" ? (
              <Empty icon={UNTAGGED_ICON} title="No untagged posts">Everything has its place.</Empty>
            ) : view === "posts" ? (
              <Empty title="No posts yet">Write anything below and press Enter.</Empty>
            ) : (
              <Empty title="Your first post goes below">Write anything and press Enter.</Empty>
            )
          ) : null}
          {loaded && (
            <Timeline
              posts={posts}
              tags={byId}
              onTag={go}
              selected={selected}
              checked={selection?.ids}
              fresh={arrived}
              onToggle={trash ? undefined : toggleRow}
              profile={profile}
              agents={agentByName}
              deleted={trash}
              onSelect={select}
              onOpen={openThread}
              onFavorite={toggleFavorite}
              onReply={openFeedReply}
              onRestore={restorePost}
              onDeleteForever={deleteForever}
              renderContent={content}
              renderRuns={(p) => runs.filter((r) => r.post === p.id).map(agentRun)}
              renderReply={(p) => feedReply === p.id ? (
                <Composer
                  key={p.id}
                  tags={tags}
                  onCreateTag={createTag}
                  agents={agents}
                  inputRef={feedReplyRef}
                  context={{ post: p }}
                  onClearContext={closeFeedReply}
                  onPosted={() => showToast(p.replyTo ? "Reply posted" : "Comment posted")}
                />
              ) : null}
              terms={terms}
              menuId={postMenu?.feed ? postMenu.id : undefined}
              onMenu={trash || selection ? undefined : (id, at) => setPostMenu((m) => (m?.at === at ? null : { id, at, feed: true }))}
            />
          )}
          {loaded && hasMore ? (
            <div class="more">
              <button class="pill-btn" onClick={loadOlder}>
                Show earlier posts
              </button>
            </div>
          ) : null}
        </div>
        {listOnly && <div class="toast-anchor">{notice}</div>}
        <div class="composer-slot" hidden={!!selection || composerHidden}>
          <Composer tags={tags} viewTag={viewTag} onCreateTag={createTag} agents={agents} inputRef={draftRef} onPosted={posted} />
        </div>
      </section>

      <main class="main" hidden={listOnly}>
        {writing ? (
          <ArticleEditor
            tags={tags}
            onCreateTag={createTag}
            key={writing.key}
            post={writing.post}
            seed={writing.seed}
            headClass={headInset ? "head inset" : "head"}
            revealSidebar={() => setSide(true)}
            onOpenMedia={openMedia}
            onSaved={(p) => {
              setWriting((w) => (w && w.post?.id !== p.id ? { ...w, post: p } : w));
              setPosts((ps) => ps.map((x) => (x.id === p.id ? p : x)));
            }}
            onDeleted={(id) => {
              setWriting((w) => (w?.post?.id === id ? { ...w, post: undefined } : w));
              setPosts((ps) => ps.filter((x) => x.id !== id));
              setSelected((s) => (s === id ? "" : s));
              setLinked((l) => (l === id ? "" : l));
            }}
            onClose={closeWriting}
          />
        ) : null}
        <header class={"head" + (headInset ? " inset" : "")} hidden={!!writing}>
          <button class="icon-btn reveal" aria-label="Show sidebar" title="Show sidebar (⌘\)" onClick={() => setSide(true)}>
            <SidebarIcon />
          </button>
          {active ? (
            <button class="icon-btn" aria-label="Back" title="Back (Esc)" onClick={back}>
              <svg width="16" height="16" viewBox="0 0 16 16" aria-hidden="true">
                <path d="M10 3L5 8l5 5" stroke="currentColor" stroke-width="1.7" fill="none" stroke-linecap="round" stroke-linejoin="round" />
              </svg>
            </button>
          ) : null}
          {active && <span class="title">{deleted ? "Trash" : reading ? "Article" : "Thread"}</span>}
          {active && !deleted && rootPost ? (
            <button
              class="icon-btn head-more"
              aria-label="More actions"
              title="More actions"
              aria-haspopup="menu"
              aria-expanded={!feedMenu && postMenu?.id === rootPost.id}
              onClick={(e) => {
                const b = e.currentTarget as HTMLElement;
                setPostMenu((m) => (m?.at === b ? null : { id: rootPost.id, at: b, feed: false }));
              }}
            >
              <MoreIcon size={16} />
            </button>
          ) : null}
        </header>
        <div
          class="feed"
          hidden={!!writing}
          ref={detail}
          onScroll={(e) => {
            const el = e.currentTarget;
            el.parentElement!.toggleAttribute("data-scrolled", el.scrollTop > 2);
            atBottom.current = el.scrollHeight - el.scrollTop - el.clientHeight < 60;
          }}
        >
          <div class="feed-inner">
            {thread?.error ? (
              <div class="empty"><strong>Couldn’t load this thread</strong>{thread.error}</div>
            ) : thread?.page && !visible.length ? (
              <div class="empty"><strong>This thread is gone</strong>Its posts were deleted.</div>
            ) : null}
            <PostList posts={visible} root={root}>{(p, showRef) => {
              const comment = p.id !== root;
              const name = p.author || profile.username || "You";
              const avatar = p.author ? agentByName.get(p.author)?.avatar : profile.avatar;
              const portrait = <Avatar name={name} avatar={avatar} agent={!!p.author} size={comment ? 28 : 36} />;
              if (editing === p.id) {
                return (
                  <article key={p.id} data-post={p.id} class={comment ? "post comment editing" : "post editing"}>
                    {comment && portrait}
                    <Composer
                      tags={tags}
                      onCreateTag={createTag}
                      agents={agents}
                      editing={p}
                      onSaved={(saved) => {
                        if (kept.current.has(saved.id)) kept.current.set(saved.id, saved);
                        setPosts((ps) => ps.map((x) => (x.id === saved.id ? saved : x)));
                        setEditing(null);
                      }}
                      onCancel={() => setEditing(null)}
                    />
                  </article>
                );
              }
              const replies = p.replyTo ? plural(p.replies, "reply", "replies") : plural(p.replies, "comment", "comments");
              const commentLabel = p.replyTo ? "Reply" : "Comment";
              return (
                <article
                  key={p.id}
                  data-post={p.id}
                  class={
                    "post" +
                    (reading && p.id === root ? " reader" : "") +
                    (comment ? " comment" : "") +
                    (p.author ? " by-agent" : "") +
                    (fresh === p.id ? " fresh" : "") +
                    (!feedMenu && postMenu?.id === p.id ? " menu-open" : "")
                  }
                >
                  {comment ? (
                    <>
                      {portrait}
                      <div class="comment-head">
                        <strong>{name}</strong>
                        <time class="time" dateTime={new Date(p.createdAt).toISOString()} title={new Date(p.createdAt).toLocaleString()}>
                          {timeAgo(p.createdAt, now)}
                        </time>
                      </div>
                    </>
                  ) : reading && p.id === root ? null : (
                    <div class="post-head">
                      {portrait}
                      <strong class="author">{name}</strong>
                      {p.pinned && <span class="preview-pin" aria-label="Pinned" title="Pinned"><PinIcon size={13} /></span>}
                      <time class="time" dateTime={new Date(p.createdAt).toISOString()} title={new Date(p.createdAt).toLocaleString()}>
                        {dayLabel(p.createdAt)} · {clock(p.createdAt)}
                      </time>
                    </div>
                  )}
                  {showRef && <ReferenceCard post={p.ref} replying onOpen={openThread} />}
                  {content(p, name)}
                  <LinkedPosts post={p} onOpen={openThread} />
                  <PostTags ids={p.tags} tags={byId} onTag={go} />
                  <div class="meta">
                    {comment ? (
                      <CommentActions post={p} onFavorite={() => toggleFavorite(p)} onReply={() => answer(p)} />
                    ) : deleted ? (
                      p.replies ? (
                        <span class="stat" title={replies}>
                          <ReplyIcon size={15} />
                          {p.replies}
                        </span>
                      ) : null
                    ) : (
                      <>
                        <Heart post={p} onClick={() => toggleFavorite(p)} />
                        <button
                          class="act stat"
                          aria-label={p.replies ? `${commentLabel} · ${replies}` : commentLabel}
                          title={p.replies ? `${commentLabel} · ${replies}` : commentLabel}
                          onClick={() => answer(p)}
                        >
                          {p.replyTo ? <AnswerIcon size={16} /> : <ReplyIcon size={15} />}
                          {p.replies ? p.replies : null}
                        </button>
                      </>
                    )}
                    {deleted ? (
                      <span class="acts trash-acts">
                        <button class="act" title="Put back in the timeline" onClick={() => restorePost(p)}>
                          <Glyph d={RESTORE_ICON} />
                          Restore
                        </button>
                        <button class="act danger" title="Delete forever" onClick={() => deleteForever(p)}>
                          Delete Forever
                        </button>
                      </span>
                    ) : comment ? (
                      <span class="acts">
                        <button
                          class="act"
                          aria-label="More actions"
                          title="More actions"
                          aria-haspopup="menu"
                          aria-expanded={!feedMenu && postMenu?.id === p.id}
                          onClick={(e) => {
                            const b = e.currentTarget as HTMLElement;
                            setPostMenu((m) => (m?.at === b ? null : { id: p.id, at: b, feed: false }));
                          }}
                        >
                          <MoreIcon />
                        </button>
                      </span>
                    ) : null}
                  </div>
                  {deleted ? null : runs.filter((r) => r.post === p.id).map(agentRun)}
                </article>
              );
            }}</PostList>
          </div>
        </div>

        {!listOnly && <div class="toast-anchor">{notice}</div>}
        {[...composers].map(([id, draft]) => {
          const current = id === root && !deleted && !!reply;
          return (
            <div key={id} class="composer-slot" hidden={!current || !!writing}>
              <Composer
                tags={tags}
                onCreateTag={createTag}
                agents={agents}
                inputRef={current ? replyRef : undefined}
                context={draft}
                onDraftChange={(dirty) => {
                  if (dirty) drafts.current.set(id, draft);
                  else drafts.current.delete(id);
                }}
                onClearContext={draft.post.id !== id ? () => setReplyTo(id) : undefined}
                onPosted={(p) => setFocusOn(p.id)}
              />
            </div>
          );
        })}
      </main>

      {menuPost && postMenu ? (
        <Menu label="Post actions" at={postMenu.at} onClose={closePostMenu}>
          {!menuPost.replyTo && !trash ? (
            <button class="menu-item" role="menuitem" onClick={menuAct(() => togglePin(menuPost))}>
              <PinIcon />
              {menuPost.pinned ? "Unpin" : "Pin"}
            </button>
          ) : null}
          <button class="menu-item" role="menuitem" onClick={menuAct(() => editPost(menuPost))}>
            <Glyph d={EDIT_ICON} />
            Edit
          </button>
          <button class="menu-item" role="menuitem" onClick={menuAct(() => copyLink(menuPost))}>
            <Glyph d={LINK_ICON} />
            Copy link
          </button>
          <button class="menu-item" role="menuitem" onClick={menuAct(() => copy(menuPost))}>
            <Glyph d={COPY_ICON} />
            Copy text
          </button>
          <div class="menu-sep" role="separator" />
          {feedMenu && (
            <button class="menu-item" role="menuitem" onClick={menuAct(() => toggleRow(menuPost.id))}>
              <Glyph d="M14.5 8a6.5 6.5 0 1 1-13 0 6.5 6.5 0 1 1 13 0M5 8l2 2 4-4" />
              Select
            </button>
          )}
          <button class="menu-item danger" role="menuitem" onClick={menuAct(() => removePosts(new Set([menuPost.id])))}>
            <Glyph d={TRASH_ICON} />
            Delete
          </button>
        </Menu>
      ) : null}

      {menu && menuTag && siblings ? (
        <TagContextMenu
          tag={menuTag}
          x={menu.x}
          y={menu.y}
          canMoveUp={siblings.index > 0}
          canMoveDown={siblings.index < siblings.ids.length - 1}
          nested={nestedCount(menuTag)}
          onShow={() => go(menuTag.id)}
          onEdit={() => setEditor({ tag: menuTag })}
          onNew={() => setEditor({ parent: menuTag })}
          onMove={moveTag}
          onDelete={() => deleteTag(menuTag)}
          onClose={closeMenu}
        />
      ) : null}

      {feedEditing ? (
        <div class="scrim edit-scrim" onMouseDown={(e) => e.target === e.currentTarget && closeFeedEdit()}>
          <div
            class="edit-dialog"
            role="dialog"
            aria-modal="true"
            aria-labelledby="edit-title"
            onKeyDown={(e) => {
              if (e.key !== "Escape" || e.defaultPrevented || composing(e)) return;
              if (e.currentTarget.querySelector(".pop")) return;
              e.preventDefault();
              closeFeedEdit();
            }}
          >
            <header class="edit-head">
              <strong id="edit-title">Edit {feedEditing.replyTo ? headline({ ...feedEditing, author: "" }, "").toLowerCase() : "post"}</strong>
              <span>{dayLabel(feedEditing.createdAt)}, {clock(feedEditing.createdAt)}</span>
            </header>
            <Composer
              key={feedEditing.id}
              tags={tags}
              onCreateTag={createTag}
              agents={agents}
              editing={feedEditing}
              onSaved={(saved) => {
                if (kept.current.has(saved.id)) kept.current.set(saved.id, saved);
                setPosts((ps) => ps.map((x) => (x.id === saved.id ? saved : x)));
                closeFeedEdit();
              }}
              onCancel={closeFeedEdit}
            />
          </div>
        </div>
      ) : null}

      {editor ? (
        <TagEditor
          tag={editor.tag}
          parent={editor.parent}
          nested={editor.tag ? nestedCount(editor.tag) : 0}
          defaultColor={COLORS[tags.length % COLORS.length]!}
          onSave={saveTag}
          onDelete={editor.tag ? () => deleteTag(editor.tag!) : undefined}
          onClose={() => setEditor(null)}
        />
      ) : null}

      {lightbox ? (
        <Lightbox {...lightbox} onMove={(at) => setLightbox((l) => l && { ...l, at })} onClose={() => setLightbox(null)} />
      ) : null}

      {shortcuts ? <Shortcuts onClose={() => setShortcuts(false)} /> : null}
    </div>
  );
}
