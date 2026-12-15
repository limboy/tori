# tori

A personal timeline for your own thoughts: a tiny, private Twitter that lives on your Mac.

Write a line, press Enter, and it's saved. Tags keep it findable later. Tori stores your library locally on your Mac. Asking an agent to reply shares conversation context with its model provider. Inspired by [flomo](https://flomoapp.com), with a composer that feels like a chat app.

![Tori's main window: a sidebar of tags with emoji icons and counts, a timeline of posts grouped by day, and a composer at the bottom](docs/screenshots/light.png)

## Features

**Writing**

- Enter to post, Shift+Enter for a new line.
- Type `#` to tag as you write. Pick an existing tag or create a new one without leaving the keyboard.
- Paste or drop images and files. Very long pastes become a text attachment instead of filling the post.
- Light Markdown: **bold**, *italic*, `code`, quotes, lists, code blocks and links.
- Checklists: write `- [ ] milk` and tick the box right in the timeline. Tasks in the sidebar gathers every post with something left to tick, and counts the open tasks.

**Articles**

- For something longer than a post, open Articles in the sidebar and choose Write article: a title, tags, and as much text as you need, with `##` headings, quotes, lists and `---` rules. The toolbar formats the text, and Preview shows it as it will read.
- Drop, paste or pick pictures and videos to put them where the cursor is. Each shows at a size that suits its shape: a wide one as wide as the text, a tall one narrowed to fit the window. Write a caption as `![A caption](…)`; click a picture to view it full size, and step through the article's pictures with ← →.
- Several pictures at once become a `:::gallery`, a strip that scrolls sideways; the Collage button makes `:::collage layout="1-3"`, rows of 1 to 3 pictures that keep their proportions.
- Publish (⌘↩) posts it; Discard (Esc) throws it away, and Undo in the toast brings it back. There are no drafts.
- An article shows in Activities as a card with its title, opening lines and reading time. Open it to read it in full, with its replies and backlinks under it, and edit it from its menu: changes save as you type.
- Activities shows top-level posts and articles. You can still find comments and replies by searching in Posts. The Articles view shows only articles.

**Comments, replies and links**

- In Activities, click Comment or the comment count to open a thread. Write a comment on the original post or article, or choose Reply under a comment to answer it. Each comment and its replies share one vertical line. Replying to a reply keeps it in that group. Esc returns the composer to a new comment.
- Set your username and photo in Settings → Profile. In Settings → Agents, choose Edit to give an agent its own photo. Photos are cropped to a square and saved locally.
- Click the heart on a comment or reply to add it to Favorites. Click again to remove it.
- To build on a post without replying, copy its link and paste it into a new one. The linked post shows as a card under what you wrote (a line that is only the link turns into the card), and it counts your post among its backlinks.
- Deleting a post keeps its replies; they say it was deleted.

**Agents**

- Mention an agent in a post or a reply, like `@pi what should I read next?`, and it answers in the thread. Typing `@` in the composer lists them. Reply to its answer to keep talking; no need to mention it again.
- **Privacy.** When you mention an agent or reply to one, pi sends your post and thread history to the configured model provider. This can include excerpts from linked posts, attached text, local file paths and up to four images from the two most recent posts. With a remote provider, this content leaves your Mac even when tools are off.
- Agents are [pi](https://pi.dev), the coding agent, run on your Mac with your own pi logins and API keys. Tori finds pi where your shell would; if it can't, enter its path in Settings → Agents.
- `@pi` is built in: pi with your default model, no tools, answering from the conversation. Add agents of your own in Settings → Agents, each with a name, a model picked from those pi can use, a thinking level that model supports, the pi tools it may use and instructions of its own, such as an `@editor` that tightens your prose or a `@critic` that pokes holes.
- While an agent works, its reply streams into the thread. Click Stop to interrupt it. If it can’t answer, you’ll see the error and a Retry button. Its reply carries its name and your post's tags.
- An agent with tools can use them on your Mac, and reads your posts with the `tori` command. Agents only answer posts written in the app, not ones made with the CLI.

**Tags come first**

- Every tag has an emoji, a colour and a live post count in the sidebar.
- Click a tag to see only its posts. New posts written there get that tag automatically.
- Nest tags with a slash: `#reading/books` sits under Reading, which is made for you if it doesn't exist yet. A tag's view and count include the tags nested under it, and renaming or deleting a tag takes them along.
- Drag tags to reorder them among their siblings. Right-click a tag to rename it, change its icon or colour, or add a tag nested under it.
- Edit any post in place from its hover menu: its text, tags and attachments. Untagged posts have their own view.

**Finding and keeping**

- Add or remove a post from Favorites using its ellipsis menu.
- Search across posts and attachment names.
- Deleted posts go to the Trash for 30 days. Restore them from there, or delete them forever.
- Copy a post's link (`tori://post/p_...`) from its hover menu. Paste it into another post, or into any app, and clicking it opens that post's thread in Tori.
- Backlinks: a post that other posts link to says how many, next to its replies. Click it to see them in the post's thread, under Backlinks, each beside the post it links to.
- File → Export (⌘E) saves everything as JSON, with a folder of your attachments.

| A tag view, in dark mode | Tagging while you type |
| --- | --- |
| ![The Reading tag view in dark mode, showing a quote, a PDF attachment and a short note](docs/screenshots/dark.png) | ![The composer with "#rea" typed and a tag picker offering Reading or creating a new tag](docs/screenshots/compose.png) |

![The tag editor: name, a grid of emoji icons and a row of colours](docs/screenshots/tags.png)

### Keyboard shortcuts

| Shortcut | Action |
| --- | --- |
| Enter / Shift+Enter | Post / new line |
| `#` | Tag the post you're writing |
| ⌘L | Jump to the composer |
| ⌘F | Search |
| ⌘0 | Activities (posts and articles) |
| ⌘1 – ⌘9 | Open the first nine tags |
| ⌘\ | Show or hide the sidebar |
| ⌘E | Export |
| ⌘, | Settings |
| ⌘⇧N | New window |

## Your data

Tori stores your library locally without a Tori account or sync service. The default library folder is

```
~/Library/Application Support/Tori/
├── tori.db         SQLite database: posts, tags and links between them
└── attachments/    images and files you added
```

Settings (⌘,) can move this library to any folder, for example iCloud Drive to share it between Macs; choosing a folder that already holds a Tori library opens it instead. The same window switches between System, Light and Dark appearance, and sets the font (System, Serif, Rounded or Mono) and text size of posts and the composer. Settings are kept in `settings.json` in the folder above.

The development build (`bun run dev`) is named Tori Dev and keeps its own library in `~/Library/Application Support/Tori Dev/`, so trying things out never touches your real timeline.

Deleted posts stay in the Trash for 30 days and are removed for good the next time Tori starts after that. Emptying the Trash removes them at once.

## CLI (for AI agents & scripts)

Tori includes a headless CLI inside the same binary, reading and writing your local SQLite library directly without opening a window. When the Tori app is open, it automatically reloads when the CLI changes the database.

### Installation

From the Tori app, choose **Tori → Install Command Line Tool…** (or open **Settings → CLI** and click **Install**).

Or symlink the binary manually:

```bash
ln -sf /Applications/Tori.app/Contents/MacOS/Tori /usr/local/bin/tori
```

Or build the standalone binary from source:

```bash
bun run build:cli
```

### Usage

Output defaults to compact JSON on stdout (use `--pretty` for indented JSON or `--text` for human-readable output). Errors are written to stderr as structured JSON with exit codes (`0` OK, `1` runtime error, `2` usage/validation error, `3` not found, `4` conflict).

AI agents can inspect the full command and flag contract with `tori schema`.

```bash
tori schema                                        # full JSON spec of commands, args, flags, and exit codes
tori info                                          # library location, counts, tags, and look settings
tori post list --limit 10                          # recent posts with resolved tags, tasks, and file paths
tori post list --view favorites                    # saved favorites
tori post list --view tasks                        # posts with open checklist tasks
tori post favorite p_...                           # add a post to Favorites
tori post unfavorite tori://post/p_...              # remove a post from Favorites
tori post create "Captured an idea" --tag Ideas    # create a post (use --body or --stdin for '-' lists)
tori post create --title "On tags" --body-file essay.md  # publish an article; its ![caption](photo.jpg) lines attach those files
tori post list --view articles                     # articles only (--view posts for posts only)
tori post update p_... --add-tag Decisions          # patch body, tags, or attachments on an existing post
tori task list                                     # open checklist items across posts
tori search "architecture" --tag Ideas             # search posts and attachment names
tori tag list                                      # list all tags with IDs, icons, colors, and counts
tori export --out ~/Desktop/tori-backup.json       # export posts, tags, and attachments
```

Pass `--library <dir>` (or `TORI_LIBRARY`) to target a specific library folder (create a new one there with `tori init --library <dir>`), or `--dev` (or `TORI_DEV=1`) to use the Tori Dev library.

## Development

Tori is a [mygo](https://github.com/egoist/mygo) app: a Go backend with a web frontend in the system webview. The UI is [Preact](https://preactjs.com) built with Vite, and storage is SQLite through the pure-Go [modernc.org/sqlite](https://gitlab.com/cznic/sqlite), so no cgo is needed.

You need [Go](https://go.dev) and [Bun](https://bun.sh).

```bash
bun install
bun run dev        # run the app with hot reload
bun run build      # build Tori.app into build/
bun run generate   # regenerate src/mygo.ts after changing Go services
CGO_ENABLED=0 go test ./...
```

| Path | What's there |
| --- | --- |
| `main.go` | Window, menus and app setup |
| `services.go` | The `Posts`, `Tags` and `Files` services the UI calls |
| `agents.go` | Agents: runs pi for posts that mention one, and posts its replies |
| `store.go` | SQLite schema, migrations and cleanup |
| `export.go` | JSON export |
| `src/` | The UI. `src/mygo.ts` is generated, so don't edit it by hand |

### Releasing

Tori is released for Apple silicon Macs only. To ship a version:

1. Set `version` in `package.json`, and add its section to `CHANGELOG.md` under `## <version>`. That section is what the update window shows.
2. Commit, then push the tag: `git tag v0.2.0 && git push origin v0.2.0`.

The Release workflow checks the tag against `package.json`, builds, signs with the Developer ID certificate, notarizes, and publishes the GitHub release with the update manifest. Installed copies find it within a day, or right away from Tori → Check for Updates…. CI builds and tests every push to `main`.

The workflow uses these repository secrets: `MACOS_CERTIFICATE` (the base64 `.p12`), `APPLE_API_KEY` (the base64 `.p8`), `APPLE_API_KEY_ID`, `APPLE_API_ISSUER` and `MYGO_UPDATER_PRIVATE_KEY`, the key that signs updates. Installed apps only accept updates signed with that key, so keep a copy of it somewhere safe.

The screenshots above show made-up data. To redraw them after changing the UI, start `bun run dev:web` and run `docs/demo/screenshots.sh`. It renders `docs/demo/index.html`, the real UI on an in-memory sample timeline, with headless Chrome.

## License

[MIT License](LICENSE)
