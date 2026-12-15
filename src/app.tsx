import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "preact/hooks";
import { isCallError } from "mygo-runtime";
import { Agents, Files, Links, Posts, Settings, Tags, events, type Profile, type AgentRun, type Counts, type DayCount, type Post, type Tag, type TagInput } from "./mygo";
import { Markdown, openTasks, postLinks, setMentionable } from "./markdown";
import { Avatar } from "./avatar";
import { useAgentRuns, useAgents } from "./agents";
import { COLORS, TagContextMenu, TagEditor, TagPill, Tile, isNestedUnder, siblingsOf, tagTree, treeOrder } from "./tags";
import { Composer, Glyph, REPLY_ICON, isVideo, sizeLabel, snippet, type Context } from "./composer";
import { ARTICLE_ICON, ArticleCard, ArticleEditor, readTime, type ArticleText } from "./article";
import { imagesOf, mediaRefs } from "./media";
import { Video } from "./video";
import { CommentActions, PostList, timeAgo } from "./thread";
import { Menu } from "./menu";
import { TagList } from "./taglist";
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

type Editor = { tag?: Tag; parent?: Tag } | null;
/** The article being written: a new one, maybe brought back after it was closed, or one being edited. */
type Writing = { post?: Post; seed?: ArticleText } | null;

const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`;
type Part = "replies" | "backlinks";

const ALL_ICON = "M2 8.5h2.5l1.8-4.5 3.4 8 1.8-3.5H14";
const POSTS_ICON = "M3 4.5h10M3 8h10M3 11.5h6";
const FAVORITE_ICON = "M8 2l1.8 3.7 4.1.6-3 2.9.7 4.1L8 11.4l-3.6 1.9.7-4.1-3-2.9 4.1-.6z";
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
      <span class="tile" style={{ width: "24px", height: "24px", borderRadius: "6px", background: props.color }}>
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
  const [counts, setCounts] = useState<Counts>({ all: 0, activities: 0, posts: 0, articles: 0, favorites: 0, tasks: 0, untagged: 0, trash: 0 });
  const [view, setView] = useState("activities");
  const [search, setSearch] = useState("");
  const [query, setQuery] = useState("");
  const [range, setRange] = useState<Range>(ANY_TIME);
  const [days, setDays] = useState<DayCount[]>([]);
  const [posts, setPosts] = useState<Post[]>([]);
  const [hasMore, setHasMore] = useState(false);
  // The post that started the thread on screen.
  const [root, setRoot] = useState("");
  // The view the posts on screen were loaded for; a new view's come a beat later.
  const [shownView, setShownView] = useState("");
  const loaded = shownView === view;
  const [narrow, setNarrow] = useState(() => matchMedia("(max-width: 760px)").matches);
  const [side, setSide] = useState(() => !matchMedia("(max-width: 760px)").matches);
  const [editor, setEditor] = useState<Editor>(null);
  const [menu, setMenu] = useState<{ tag: Tag; x: number; y: number } | null>(null);
  const closeMenu = useCallback(() => setMenu(null), []);
  // A post's ··· menu, opened under its button.
  const [postMenu, setPostMenu] = useState<{ id: string; anchor: HTMLElement } | null>(null);
  const closePostMenu = useCallback(() => setPostMenu(null), []);
  const menuAct = (f: () => void) => () => {
    setPostMenu(null);
    f();
  };
  // The post whose edit form shows in its place.
  const [editing, setEditing] = useState<string | null>(null);
  // The article editor, which shows in place of the timeline.
  const [writing, setWriting] = useState<Writing>(null);
  // What the new article being written holds, to bring it back if it is closed.
  const writingText = useRef<ArticleText | null>(null);
  const [toast, setToast] = useState<{ text: string; undo?: () => void } | null>(null);
  // The picture in the viewer, among the others it can step to.
  const [lightbox, setLightbox] = useState<{ list: string[]; at: number } | null>(null);
  const openImage = (url: string, all: string[] = [url]) => setLightbox({ list: all.includes(url) ? all : [url], at: Math.max(0, all.indexOf(url)) });
  const [openText, setOpenText] = useState<Set<string>>(new Set());
  const [badVideos, setBadVideos] = useState<Set<string>>(new Set());
  const [fresh, setFresh] = useState<string | null>(null);
  // The post the composer replies to.
  const [context, setContext] = useState<Context | null>(null);
  // Where a thread's back button goes.
  const [back, setBack] = useState("activities");
  // Which part of a thread is on screen: the conversation, or the posts
  // that link to it.
  const [part, setPart] = useState<Part>("replies");
  // The part a thread opens on.
  const openPart = useRef<Part>("replies");
  // The posts of a thread there only because they link to it.
  const [linkers, setLinkers] = useState<Set<string>>(new Set());

  const feed = useRef<HTMLDivElement>(null);
  const sideScroll = useRef<HTMLDivElement>(null);
  const searchRef = useRef<HTMLInputElement>(null);
  const draftRef = useRef<HTMLTextAreaElement>(null);
  const atBottom = useRef(true);
  const toBottom = useRef(true);
  const restore = useRef<number | null>(null);
  // The post a thread was opened from, to scroll to once it loads.
  const focusOn = useRef<{ id: string; comment?: boolean } | null>(null);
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

  const byId = useMemo(() => new Map(tags.map((t) => [t.id, t])), [tags]);
  const viewTag = byId.get(view);
  const thread = view.startsWith("thread:");
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    if (!thread) return;
    setNow(Date.now());
    const tick = window.setInterval(() => setNow(Date.now()), 60000);
    return () => clearInterval(tick);
  }, [thread]);
  const favorites = view === "favorites";
  const articles = view === "articles";
  const tasks = view === "tasks";
  // The trash shows deleted posts, to restore or delete for good, and no composer.
  const trash = view === "trash";
  // A thread shows all of itself, whatever the date range.
  const dated = !thread && !isAnyTime(range);
  const { from, to } = dated ? bounds(range) : { from: 0, to: 0 };

  const showToast = (text: string, undo?: () => void) => {
    clearTimeout(toastTimer.current);
    setToast({ text, undo });
    toastTimer.current = window.setTimeout(() => setToast(null), undo ? 3000 : 2500);
  };

  const loadTags = useCallback(async () => {
    const [t, c] = await Promise.all([Tags.list(), Posts.counts()]);
    setTags(t);
    setCounts(c);
  }, []);

  const loadFeed = useCallback(
    async (keep = 0) => {
      const my = ++seq.current;
      const request = { view, search: query, from, to, beforeTime: 0, beforeID: "", limit: thread ? 200 : Math.max(PAGE, keep) };
      let page = await Posts.list(request);
      if (my !== seq.current) return;
      let list = page.posts;
      const backlinks = new Set(page.backlinks);
      // The root and parents of recent replies can be on earlier pages.
      while (thread && page.hasMore) {
        const oldest = list[list.length - 1]!;
        page = await Posts.list({ ...request, beforeTime: oldest.createdAt, beforeID: oldest.id });
        if (my !== seq.current) return;
        list.push(...page.posts);
        page.backlinks?.forEach((id) => backlinks.add(id));
      }
      if (view === "tasks" && kept.current.size) {
        const ids = new Set(list.map((p) => p.id));
        for (const p of list) if (kept.current.has(p.id)) kept.current.set(p.id, p);
        // Those that are done now, among the posts the page reaches back to.
        const oldest = list[list.length - 1];
        const done = [...kept.current.values()].filter((k) => !ids.has(k.id) && (!page.hasMore || !oldest || byNewest(k, oldest) < 0));
        if (done.length) list = [...list, ...done].sort(byNewest);
      }
      setPosts(list.slice().reverse());
      setHasMore(page.hasMore);
      setRoot(page.root ?? "");
      setLinkers(backlinks);
      setShownView(view);
    },
    [view, query, from, to, thread],
  );

  const loadOlder = async () => {
    const oldest = postsRef.current[0];
    if (!oldest || loadingOlder.current) return;
    loadingOlder.current = true;
    const my = seq.current;
    try {
      const page = await Posts.list({ view, search: query, from, to, beforeTime: oldest.createdAt, beforeID: oldest.id, limit: PAGE });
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
        // Settings opened another library: start over in Activities.
        setView("activities");
        setContext(null);
        setSearch("");
        setQuery("");
        setRange(ANY_TIME);
        toBottom.current = true;
        loadFeedRef.current();
      } else loadFeedRef.current(postsRef.current.length);
    });
  }, []);
  const loadFeedRef = useRef(loadFeed);
  loadFeedRef.current = loadFeed;

  // A thread keeps the Activities heatmap.
  const heatView = thread ? "activities" : view;
  const loadDays = useCallback(async () => {
    const d = await Posts.days(heatView);
    if (heatView === heatViewRef.current) setDays(d);
  }, [heatView]);
  const heatViewRef = useRef(heatView);
  heatViewRef.current = heatView;
  const loadDaysRef = useRef(loadDays);
  loadDaysRef.current = loadDays;
  useEffect(() => {
    loadDays();
  }, [loadDays]);
  useEffect(() => events.toriChanged.on(() => loadDaysRef.current()), []);

  useEffect(() => {
    toBottom.current = true;
    kept.current.clear();
    loadFeed();
  }, [loadFeed]);

  // Search as you type, a beat behind.
  useEffect(() => {
    const t = setTimeout(() => setQuery(search.trim()), 150);
    return () => clearTimeout(t);
  }, [search]);

  // A thread opens on its conversation, unless it was opened for its backlinks.
  useEffect(() => {
    setPart(openPart.current);
    openPart.current = "replies";
  }, [view]);

  // Keep the newest post in view, or the reading position when older posts arrive.
  useLayoutEffect(() => {
    const el = feed.current;
    if (!el) return;
    const target = focusOn.current;
    const focus = target ? el.querySelector(`[data-post="${target.id}"]`) : null;
    if (target && focus) {
      if (target.comment) draftRef.current?.focus({ preventScroll: true });
      focus.scrollIntoView({ block: "center" });
      atBottom.current = el.scrollHeight - el.scrollTop - el.clientHeight < 80;
      setFresh(target.id);
      focusOn.current = null;
      toBottom.current = false;
    } else if (restore.current != null) {
      el.scrollTop = el.scrollHeight - restore.current;
      restore.current = null;
    } else if (toBottom.current || atBottom.current) {
      el.scrollTop = el.scrollHeight;
      toBottom.current = false;
    }
  }, [posts, part, runs, fresh]);

  useEffect(() => {
    const mq = matchMedia("(max-width: 760px)");
    const on = () => {
      setNarrow(mq.matches);
      setSide(!mq.matches);
    };
    mq.addEventListener("change", on);
    return () => mq.removeEventListener("change", on);
  }, []);

  // Shortcuts: ⌘F search, ⌘\ sidebar, ⌘0 Activities, ⌘1–9 tags, ⌘L the composer.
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
        go(n === 0 ? "activities" : (tagTree(tags)[n - 1]?.tag.id ?? view));
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [tags, view]);

  // A new article closed before it was published can be brought back once.
  const closeWriting = () => {
    const text = writingText.current;
    writingText.current = null;
    const isNew = writing && !writing.post;
    setWriting(null);
    if (isNew && text && (text.title.trim() || text.body.trim()))
      showToast("Article discarded", () => {
        setWriting({ seed: text });
        writingText.current = text;
        setToast(null);
      });
  };

  const startArticle = () => {
    writingText.current = null;
    setEditing(null);
    setWriting({});
  };

  const go = (v: string) => {
    if (writing) closeWriting();
    setView(v);
    focusOn.current = null;
    if (thread) setContext(null);
    setEditing(null);
    if (narrow) setSide(false);
    requestAnimationFrame(() => draftRef.current?.focus());
  };

  // A thread: the post that started it and every reply under it.
  const openThread = (id: string, at: Part = "replies", comment = false) => {
    if (view === `thread:${id}`) setPart(at);
    else openPart.current = at;
    if (!thread) setBack(view);
    focusOn.current = { id, comment };
    setContext(null);
    setEditing(null);
    if (writing) closeWriting();
    setSearch("");
    setView(`thread:${id}`);
  };

  // Post links, from other apps or a window's first load, open the post's thread.
  const openThreadRef = useRef(openThread);
  openThreadRef.current = openThread;
  useEffect(() => {
    const off = events.toriOpenPost.on((l) => openThreadRef.current(l.id));
    Links.take().then((id) => id && openThreadRef.current(id));
    return off;
  }, []);

  const answer = (post: Post) => {
    if (articles || view === "activities") return openThread(post.id, "replies", true);
    setContext(thread && post.id === root ? null : { post });
    setEditing(null);
    requestAnimationFrame(() => draftRef.current?.focus());
  };

  // A nested tag may come with new parents, and a renamed one moves the
  // tags under it: the list is loaded again after either.
  const createTag = async (name: string) => {
    const t = await Tags.create({ name, icon: "🏷️", color: COLORS[tags.length % COLORS.length]! });
    setTags((ts) => [...ts, t]);
    loadTags();
    return t;
  };

  const saveTag = async (input: TagInput) => {
    if (editor?.tag) await Tags.update(editor.tag.id, input);
    else {
      const t = await Tags.create(input);
      setTags((ts) => [...ts, t]);
      go(t.id);
    }
    loadTags();
    setEditor(null);
  };

  /** How many tags are nested under t. */
  const nestedCount = (t: Tag) => tags.filter((x) => isNestedUnder(x.name, t.name)).length;

  const deleteTag = async (t: Tag) => {
    try {
      await Tags.delete(t.id);
    } catch (e) {
      return showToast(message(e));
    }
    setEditor(null);
    const shown = byId.get(view);
    if (view === t.id || (shown && isNestedUnder(shown.name, t.name))) setView("activities");
    showToast(`Deleted ${t.name}`);
  };

  // Up or down among its siblings, taking the tags nested under it along.
  const moveTag = (t: Tag, by: -1 | 1) => {
    const tree = tagTree(tags);
    const at = siblingsOf(tree, t.id);
    if (!at) return;
    const sib = [...at.ids];
    const i = at.index;
    const j = i + by;
    if (j < 0 || j >= sib.length) return;
    [sib[i], sib[j]] = [sib[j]!, sib[i]!];
    const ids = treeOrder(tree, at.parent, sib);
    setTags(ids.map((id) => byId.get(id)!));
    Tags.reorder(ids).catch((e) => showToast(message(e)));
  };

  const toggleFavorite = (p: Post) => Posts.setFavorite(p.id, !p.favorite).catch((e) => showToast(message(e)));

  const removePost = async (p: Post) => {
    try {
      await Posts.delete(p.id);
      kept.current.delete(p.id);
      if (context?.post.id === p.id) setContext(null);
      showToast("Moved to Trash", () => {
        Posts.restore(p.id);
        setToast(null);
      });
    } catch (e) {
      showToast(message(e));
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

  // A thread splits into its conversation and the posts that link to it.
  // Those that link to it without replying in it are only backlinks.
  const conversation = !loaded ? [] : thread ? posts.filter((p) => !linkers.has(p.id)) : posts;
  // Backlinks sit under the post they link to, the first of the conversation
  // they name; a reply that links back is one too.
  const backlinkList: Post[] = [];
  // The post each backlink sits under, whose card it needs no more.
  const placedUnder = new Map<string, string>();
  if (thread && loaded) {
    const incoming = new Map<string, Post[]>();
    for (const p of posts) {
      for (const id of postLinks(p.body)) {
        if (id === p.id) continue;
        const list = incoming.get(id) ?? [];
        list.push(p);
        incoming.set(id, list);
      }
    }
    for (const p of conversation) {
      const links = incoming.get(p.id)?.filter((l) => !placedUnder.has(l.id));
      if (!links?.length) continue;
      backlinkList.push(p, ...links);
      links.forEach((l) => placedUnder.set(l.id, p.id));
    }
  }
  const backlinkCount = placedUnder.size;
  const shownPart = part === "backlinks" && backlinkCount ? "backlinks" : "replies";
  const inConversation = thread && shownPart === "replies";
  const visible = shownPart === "backlinks" ? backlinkList : conversation;
  const replyCount = thread ? conversation.filter((p) => p.replyTo).length : 0;
  const showPart = (next: Part) => {
    if (next === shownPart) return;
    toBottom.current = true;
    setPart(next);
  };

  // Keep a thread together across days. Other feeds group posts by day.
  const groups: { key: string; label: string; items: Post[] }[] = [];
  for (const p of visible) {
    const k = thread ? view : dayKey(p.createdAt);
    const g = groups[groups.length - 1];
    if (g && g.key === k) g.items.push(p);
    else groups.push({ key: k, label: dayLabel(p.createdAt), items: [p] });
  }

  const fixedView = favorites || tasks || trash || articles || view === "untagged" || view === "posts" ? view : "activities";
  // An article's thread reads as the article, with its replies under it.
  const rootPost = thread ? conversation.find((p) => p.id === root) : undefined;
  const reading = !!rootPost?.title;
  const title = thread ? (reading ? "Article" : "Thread") : viewTag?.name ?? VIEW_NAMES[fixedView as keyof typeof VIEW_NAMES];
  const total = viewTag?.count ?? counts[fixedView as keyof typeof VIEW_NAMES];
  // The composer adds a comment to the original post unless Reply selects a parent.
  const composerContext = context ?? (rootPost ? { post: rootPost } : null);

  // Ticking a task saves at once; the checkbox has already moved.
  const toggleTask = (p: Post, line: number, done: boolean) => {
    if (tasks) {
      const now = kept.current.get(p.id) ?? p;
      kept.current.set(p.id, { ...now, body: withTask(now.body, line, done) });
    }
    return Posts.setTask(p.id, line, done).catch((e) => {
      kept.current.delete(p.id);
      showToast(message(e));
      loadFeedRef.current(postsRef.current.length);
    });
  };

  // A post's text and attachments; its tasks can be ticked unless it is in the trash.
  // The other posts a post links to, which show as cards under its text.
  const cardsOf = (p: Post) => postLinks(p.body).filter((id) => id !== p.id);

  // An article shows as a card, except in its own thread, where it is read in full.
  const asCard = (p: Post) => !!p.title && !(thread && p.id === root);

  const content = (p: Post) => {
    if (asCard(p)) return <ArticleCard post={p} onOpen={() => openThread(p.id)} />;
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
              {dayLabel(p.createdAt)} · {readTime(p.body)}
            </span>
          </header>
        ) : null}
        {p.body ? (
          <Markdown
            text={p.body}
            article={!!p.title}
            host={
              p.title
                ? {
                    files: new Map(p.attachments.map((a) => [a.id, a])),
                    onOpenImage: (url) => openImage(url, imagesOf(p.body, p.attachments)),
                    onSize: (id, w, h) => Files.setSize(id, w, h).catch(() => {}),
                  }
                : undefined
            }
            cards={cardsOf(p)}
            onToggle={trash ? undefined : (line, done) => toggleTask(p, line, done)}
            onOpenPost={openThread}
          />
        ) : null}
        {imgs.length ? (
          <div class={"images" + (imgs.length === 1 ? " one" : "")}>
            {imgs.map((a) => (
              <button key={a.id} onClick={() => a.url && openImage(a.url, imgs.flatMap((x) => (x.url ? [x.url] : [])))} aria-label={`Open ${a.name}`}>
                <img src={a.url} alt={a.name} loading="lazy" />
              </button>
            ))}
          </div>
        ) : null}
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
              />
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
        ) : r.text && view !== "activities" ? (
          <div class="agent-run-text">
            <Markdown text={r.text} />
          </div>
        ) : null}
      </div>
    );
  };

  // A post that another answers or links to, as a card that opens its
  // thread; gone says so when it was deleted.
  const card = (r: Post | undefined, gone: string, label?: string, key?: string) => {
    if (!r)
      return (
        <div key={key} class="ref gone">
          {gone}
        </div>
      );
    const img = r.attachments.find((a) => a.kind === "image");
    return (
      <button key={key} class="ref" title="Open the thread" onClick={() => openThread(r.id)}>
        <span class="ref-main">
          <span class="ref-meta">
            {label ? `${label} · ` : ""}
            {r.author ? `@${r.author} · ` : ""}
            {r.title ? `Article · ${readTime(r.body)} · ` : ""}
            {dayLabel(r.createdAt)} · {clock(r.createdAt)}
          </span>
          <span class={"ref-text" + (r.title ? " ref-title" : "")}>{snippet(r)}</span>
        </span>
        {img ? <img src={img.url} alt="" loading="lazy" /> : null}
      </button>
    );
  };
  const shown = `${posts.length}${hasMore ? "+" : ""}`;
  const sub =
    query && dated
      ? `${shown} matching “${query}” · ${rangeLabel(range)}`
      : query
        ? `${shown} matching “${query}”`
        : dated
          ? `${shown} ${posts.length === 1 && !hasMore ? "post" : "posts"} · ${rangeLabel(range)}`
          : tasks
            ? `${total} open ${total === 1 ? "task" : "tasks"}`
            : articles
              ? `${total} ${total === 1 ? "article" : "articles"}`
              : `${total} ${total === 1 ? "post" : "posts"}`;

  return (
    <div class="app">
      <aside class={"side" + (side ? "" : " closed")}>
        <div class="side-top">
          <button class="icon-btn" aria-label="Hide sidebar" title="Hide sidebar (⌘\)" onClick={() => setSide(false)}>
            <SidebarIcon />
          </button>
        </div>
        <div class="side-scroll" ref={sideScroll}>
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
            <FixedRow name={VIEW_NAMES.activities} path={ALL_ICON} color="#2b2b30" count={counts.activities} current={view === "activities"} onClick={() => go("activities")} />
            <FixedRow name={VIEW_NAMES.posts} path={POSTS_ICON} color="#5a5a60" count={counts.posts} current={view === "posts"} onClick={() => go("posts")} />
            <FixedRow name={VIEW_NAMES.articles} path={ARTICLE_ICON} color="#b5532f" count={counts.articles} current={articles} onClick={() => go("articles")} />
            <FixedRow name={VIEW_NAMES.favorites} path={FAVORITE_ICON} color="#93601b" count={counts.favorites} current={favorites} onClick={() => go("favorites")} />
            <FixedRow name={VIEW_NAMES.tasks} path={TASKS_ICON} color="#3a7d5c" count={counts.tasks} current={tasks} onClick={() => go("tasks")} />
            <FixedRow name={VIEW_NAMES.untagged} path={UNTAGGED_ICON} color="#8e8e93" count={counts.untagged} current={view === "untagged"} onClick={() => go("untagged")} />
            <FixedRow name={VIEW_NAMES.trash} path={TRASH_ICON} color="#636366" count={counts.trash} current={trash} onClick={() => go("trash")} />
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
              tags={tags}
              view={view}
              scroller={sideScroll}
              onOpen={go}
              onMenu={(tag, x, y) => setMenu({ tag, x, y })}
              onReorder={(ids) => {
                setTags(ids.map((id) => byId.get(id)!));
                Tags.reorder(ids).catch((e) => showToast(message(e)));
              }}
            />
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
          <Heatmap days={days} range={range} onChange={setRange} />
        </div>
      </aside>
      {narrow ? <button class={"side-scrim" + (side ? "" : " closed")} aria-label="Close sidebar" tabIndex={side ? 0 : -1} onClick={() => setSide(false)} /> : null}

      <main class="main">
        {writing ? (
          <ArticleEditor
            key={writing.post?.id ?? "new"}
            tags={tags}
            post={writing.post}
            seed={writing.seed}
            headClass={"head" + (side && !narrow ? "" : " inset")}
            revealSidebar={() => setSide(true)}
            onCreateTag={createTag}
            onOpenImage={openImage}
            onChange={(t) => {
              if (!writing.post) writingText.current = t;
            }}
            onPublished={(p) => {
              writingText.current = null;
              setWriting(null);
              openThread(p.id);
            }}
            onSaved={(p) => setPosts((ps) => ps.map((x) => (x.id === p.id ? p : x)))}
            onClose={closeWriting}
          />
        ) : null}
        {/* Hidden, not gone, while an article is written, so the composer keeps its draft. */}
        <header class={"head" + (side && !narrow ? "" : " inset")} hidden={!!writing}>
          <button class="icon-btn reveal" aria-label="Show sidebar" title="Show sidebar (⌘\)" onClick={() => setSide(true)}>
            <SidebarIcon />
          </button>
          {thread ? (
            <button class="icon-btn" aria-label="Back" title="Back" onClick={() => go(back)}>
              <svg width="16" height="16" viewBox="0 0 16 16" aria-hidden="true">
                <path d="M10 3L5 8l5 5" stroke="currentColor" stroke-width="1.7" fill="none" stroke-linecap="round" stroke-linejoin="round" />
              </svg>
            </button>
          ) : null}
          {viewTag ? <Tile tag={viewTag} size={24} /> : null}
          <span class="title">{title}</span>
          {thread ? null : <span class="sub">{sub}</span>}
          {backlinkCount ? (
            <div class="units thread-parts" role="radiogroup" aria-label="Show">
              <button role="radio" aria-checked={shownPart === "replies"} onClick={() => showPart("replies")}>
                Replies<span class="n">{replyCount}</span>
              </button>
              <button role="radio" aria-checked={shownPart === "backlinks"} onClick={() => showPart("backlinks")}>
                Backlinks<span class="n">{backlinkCount}</span>
              </button>
            </div>
          ) : null}
          {viewTag ? (
            <button class="ghost" onClick={() => setEditor({ tag: viewTag })}>
              Edit tag
            </button>
          ) : null}
          {trash && counts.trash ? (
            <button class="ghost" onClick={emptyTrash}>
              Empty Trash
            </button>
          ) : null}
          {articles ? (
            <button class="write-btn" onClick={startArticle}>
              <svg width="13" height="13" viewBox="0 0 14 14" aria-hidden="true">
                <path d="M7 2.5v9M2.5 7h9" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" />
              </svg>
              Write article
            </button>
          ) : null}
        </header>

        <div
          class="feed"
          hidden={!!writing}
          ref={feed}
          onScroll={(e) => {
            const el = e.currentTarget;
            atBottom.current = el.scrollHeight - el.scrollTop - el.clientHeight < 80;
            if (el.scrollTop < 300 && loaded && hasMore) loadOlder();
          }}
        >
          <div class="feed-inner">
            {loaded && hasMore ? (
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
                    <strong>No posts match “{query}”</strong>
                    {dated ? "Try fewer words, or another date." : favorites || tasks ? "Try fewer words, or switch views." : "Try fewer words, or another tag."}
                  </>
                ) : trash && !dated ? (
                  <>
                    <strong>Trash is empty</strong>Deleted posts stay here for 30 days.
                  </>
                ) : thread ? (
                  <>
                    <strong>This thread is gone</strong>Its posts were deleted.
                  </>
                ) : dated ? (
                  <>
                    <strong>Nothing written {rangePhrase(range)}</strong>
                    Pick another date, or clear it.
                  </>
                ) : viewTag ? (
                  <>
                    <strong>Nothing in {viewTag.name} yet</strong>What you write below is tagged {viewTag.name}.
                  </>
                ) : favorites ? (
                  <>
                    <strong>No favorites yet</strong>Use a post's ellipsis menu to add it to Favorites.
                  </>
                ) : tasks ? (
                  <>
                    <strong>Nothing to do</strong>Write a line like “- [ ] call the bank” in a post, and it waits here until you tick it.
                  </>
                ) : articles ? (
                  <>
                    <strong>No articles yet</strong>Use Write article for something longer than a post: a title, headings and room to think.
                  </>
                ) : view === "posts" ? (
                  <>
                    <strong>No posts yet</strong>Write anything below and press Enter.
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
                {/* A thread reads as one conversation: no day headings, the day goes with the time instead. */}
                {thread ? null : <div class="day">{g.label}</div>}
                <PostList posts={g.items} root={inConversation ? root : undefined} backlinks={shownPart === "backlinks"}>{(p, showRef) => {
                  const comment = inConversation && p.id !== root;
                  const name = p.author || profile.username || "You";
                  const avatar = p.author ? agentByName.get(p.author)?.avatar : profile.avatar;
                  const portrait = <Avatar name={name} avatar={avatar} agent={!!p.author} size={comment ? 36 : 20} />;
                  if (editing === p.id) {
                    return (
                      <article key={p.id} class={comment ? "post comment editing" : "post editing"}>
                        {comment && portrait}
                        <Composer
                          tags={tags}
                          agents={agents}
                          editing={p}
                          onCreateTag={createTag}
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
                  const time = trash ? (
                    <span class="time" title={new Date(p.createdAt).toLocaleString()}>{clock(p.createdAt)}</span>
                  ) : (
                    <button
                      class="time"
                      title={`${new Date(p.createdAt).toLocaleString()} · Open the thread`}
                      onClick={() => openThread(p.id)}
                    >
                      {thread && dayKey(p.createdAt) !== dayKey(Date.now()) ? `${dayLabel(p.createdAt)} · ` : ""}
                      {clock(p.createdAt)}
                    </button>
                  );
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
                        (postMenu?.id === p.id ? " menu-open" : "")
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
                      ) : null}
                      {showRef ? card(p.ref, "The post this replies to was deleted", "Replying to") : null}
                      {content(p)}
                      {/* Under the post it links to, a backlink needs no card of it; an article's card has none. */}
                      {(asCard(p) ? [] : cardsOf(p))
                        .filter((id) => !(shownPart === "backlinks" && placedUnder.get(p.id) === id))
                        .map((id) =>
                          card(
                            p.links?.find((l) => l.id === id),
                            "The linked post is gone",
                            undefined,
                            id,
                          ),
                        )}
                      <div class="meta">
                        {comment ? (
                          <CommentActions post={p} onFavorite={() => toggleFavorite(p)} onReply={() => answer(p)} />
                        ) : (
                          <>
                            {p.author || profile.username || avatar ? <span class="by">{portrait}{name}</span> : null}
                            {time}
                            {p.replies ? (
                              thread || trash ? (
                                <span class="stats">{replies}</span>
                              ) : (
                                <button class="replies-link" onClick={() => openThread(p.id)}>{replies}</button>
                              )
                            ) : view === "activities" ? (
                              <button class="act" onClick={() => answer(p)}>Comment</button>
                            ) : null}
                          </>
                        )}
                        {p.backlinks ? (
                          trash ? (
                            <span class="stats">{plural(p.backlinks, "backlink", "backlinks")}</span>
                          ) : (
                            <button
                              class="replies-link"
                              title="Posts that link to this one"
                              // In its own thread, a post's backlinks are a click away.
                              onClick={() => (thread && conversation.some((c) => c.id === p.id) ? showPart("backlinks") : openThread(p.id, "backlinks"))}
                            >
                              {plural(p.backlinks, "backlink", "backlinks")}
                            </button>
                          )
                        ) : null}
                        {p.tags.map((id) => {
                          const t = byId.get(id);
                          return t ? <TagPill key={id} tag={t} onClick={() => go(id)} /> : null;
                        })}
                        {trash ? (
                          <span class="acts">
                            <button class="act" title="Put back in the timeline" onClick={() => restorePost(p)}>
                              <Glyph d={RESTORE_ICON} />
                              Restore
                            </button>
                            <button class="act danger" title="Delete forever" onClick={() => deleteForever(p)}>
                              Delete Forever
                            </button>
                          </span>
                        ) : (
                          <span class="acts">
                            <button
                              class="act"
                              aria-label="More actions"
                              title="More actions"
                              aria-haspopup="menu"
                              aria-expanded={postMenu?.id === p.id}
                              onClick={(e) => {
                                const b = e.currentTarget as HTMLElement;
                                setPostMenu((m) => (m?.id === p.id ? null : { id: p.id, anchor: b }));
                              }}
                            >
                              <svg width="15" height="15" viewBox="0 0 16 16" aria-hidden="true" fill="currentColor">
                                <circle cx="3.5" cy="8" r="1.25" />
                                <circle cx="8" cy="8" r="1.25" />
                                <circle cx="12.5" cy="8" r="1.25" />
                              </svg>
                            </button>
                          </span>
                        )}
                      </div>
                      {trash ? null : runs.filter((r) => r.post === p.id).map(agentRun)}
                      {postMenu?.id === p.id && !trash ? (
                        <Menu label="Post actions" at={postMenu.anchor} onClose={closePostMenu}>
                          <button class="menu-item" role="menuitem" onClick={menuAct(() => answer(p))}>
                            <Glyph d={REPLY_ICON} />
                            {p.replyTo ? "Reply" : "Comment"}
                          </button>
                          <button class="menu-item" role="menuitem" onClick={menuAct(() => toggleFavorite(p))}>
                            <Glyph d={FAVORITE_ICON} />
                            {p.favorite ? "Remove from Favorites" : "Add to Favorites"}
                          </button>
                          <div class="menu-sep" role="separator" />
                          <button class="menu-item" role="menuitem" onClick={menuAct(() => (p.title ? setWriting({ post: p }) : setEditing(p.id)))}>
                            <Glyph d={EDIT_ICON} />
                            Edit
                          </button>
                          <button class="menu-item" role="menuitem" onClick={menuAct(() => copyLink(p))}>
                            <Glyph d={LINK_ICON} />
                            Copy link
                          </button>
                          <button class="menu-item" role="menuitem" onClick={menuAct(() => copy(p))}>
                            <Glyph d={COPY_ICON} />
                            Copy text
                          </button>
                          <div class="menu-sep" role="separator" />
                          <button class="menu-item danger" role="menuitem" onClick={menuAct(() => removePost(p))}>
                            <Glyph d={TRASH_ICON} />
                            Delete
                          </button>
                        </Menu>
                      ) : null}
                    </article>
                  );
                }}</PostList>
              </section>
            ))}
          </div>
        </div>

        {/* Floats just above the composer, centered on the posts rather than the window. */}
        <div class="toast-anchor">
          {toast ? (
            <div class={"toast" + (toast.undo ? "" : " plain")} role="status">
              {toast.text}
              {toast.undo ? <button onClick={toast.undo}>Undo</button> : null}
            </div>
          ) : null}
        </div>

        {/* Hidden rather than gone in the trash and Articles, so a draft survives a look in them. */}
        <div class="composer-slot" hidden={trash || articles || !!writing || (thread && !composerContext)}>
          <Composer
            tags={tags}
            agents={agents}
            viewTag={viewTag}
            inputRef={draftRef}
            onCreateTag={createTag}
            context={composerContext}
            onClearContext={context ? () => setContext(null) : undefined}
            onPosted={(p) => {
              toBottom.current = true;
              setFresh(p.id);
              if (query) setSearch("");
              // A post the date filter would hide clears it.
              if (dated && !inRange(range, p.createdAt)) setRange(ANY_TIME);
              // A reply may land in an earlier branch, outside the viewport.
              if (p.replyTo && (thread || view === "activities")) {
                if (!thread || !conversation.some((parent) => parent.id === p.replyTo)) return openThread(p.id);
                focusOn.current = { id: p.id };
                return setPart("replies");
              }
              if (thread) setView(back);
              else if (
                view !== "activities" &&
                view !== "posts" &&
                view !== "untagged" &&
                !(tasks && openTasks(p.body) > 0) &&
                !p.tags.some((id) => id === view || (viewTag && isNestedUnder(byId.get(id)?.name ?? "", viewTag.name)))
              )
                setView("activities");
              else if (view === "untagged" && p.tags.length) setView("activities");
            }}
          />
        </div>
      </main>

      {menu && byId.has(menu.tag.id)
        ? (() => {
            const mt = byId.get(menu.tag.id)!;
            const at = siblingsOf(tagTree(tags), mt.id);
            return (
              <TagContextMenu
                tag={mt}
                x={menu.x}
                y={menu.y}
                canMoveUp={(at?.index ?? 0) > 0}
                canMoveDown={!!at && at.index < at.ids.length - 1}
                nested={nestedCount(mt)}
                onShow={() => go(mt.id)}
                onEdit={() => setEditor({ tag: mt })}
                onNew={() => setEditor({ parent: mt })}
                onMove={(by) => moveTag(mt, by)}
                onDelete={() => deleteTag(mt)}
                onClose={closeMenu}
              />
            );
          })()
        : null}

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
        <button
          class="lightbox"
          aria-label="Close image"
          ref={(el) => el?.focus()}
          onClick={() => setLightbox(null)}
          onKeyDown={(e) => {
            // The arrow keys step through the pictures it was opened among.
            const step = e.key === "ArrowRight" ? 1 : e.key === "ArrowLeft" ? -1 : 0;
            if (e.key === "Escape") setLightbox(null);
            else if (step) {
              e.preventDefault();
              setLightbox((l) => l && { ...l, at: (l.at + step + l.list.length) % l.list.length });
            }
          }}
        >
          <img src={lightbox.list[lightbox.at]} alt="" />
          {lightbox.list.length > 1 ? (
            <span class="lightbox-count">
              {lightbox.at + 1} / {lightbox.list.length} · ← →
            </span>
          ) : null}
        </button>
      ) : null}
    </div>
  );
}
