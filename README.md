# tori

A personal timeline for your Mac, inspired by [flomo](https://flomoapp.com). Write a thought, press Enter to save it, and find it later with search. Tori keeps your library on your Mac by default. No account is required for local use.

[Download Tori for Apple silicon Macs](https://github.com/limboy/tori/releases/latest) · [Changelog](CHANGELOG.md)

![Tori with nested tags and an activity heatmap in the sidebar, beside a timeline of posts and articles](docs/screenshots/light.png)

## Using Tori

- **Write a post.** Press Shift+Enter for a new line. Use Markdown, drop in files or images, or type `- [ ]` to add a task. Open **Tasks** to see unfinished items and tick them off. A post you haven’t sent is still there when you reopen Tori; its attachments and tags aren’t.
- **Tag a post.** Type `#` in the composer or choose **Add tag**. Click a tag to see its posts, articles, and replies. Type `#work/ideas` to nest **ideas** under **work**. Parent tags include posts from all levels below them. Drag tags to reorder siblings or right-click to edit or add a nested tag.
- **Write an article.** Click the pen button (**Write article**) in **Activities** or **Articles** to combine text, images, videos, and galleries. Once it has a title, an article publishes as you type; until then it’s kept as a draft. **Discard** throws away a new article, **Cancel** undoes your edits to an existing one, and clearing both the title and text deletes it.
- **Follow a thread.** Click a post’s time, or an article’s card, to open its thread. The comment button replies right in the timeline. Paste a post’s link into another post to show it as a card.
- **View images and videos.** Click one to open it full size, then move through the rest of the set.
- **Find something.** Press ⌘F to search posts, articles, replies, and attachment names. Words match in any order; put a phrase in quotes to match it exactly. Pick a day, week, or month on the heatmap to filter the timeline, click the heart on a post to save it to **Favorites**, or pin a post or article from its `···` menu to keep it at the top of the timeline.
- **Clean up.** ⌘-click posts to select several, then press ⌘⌫ to move them to **Trash**.
- **Use the keyboard.** Press ⌘N for a new post, ⌥⌘N for a new article, and Esc to go back. Press ⌘/ to see every shortcut.

## Optional AI agents

Set up [pi](https://pi.dev) on your Mac, then add an agent in **Settings → Agents**. Type `@` in the composer to choose it, ask something like `@writer What should I read next?`, and reply in the thread to keep talking.

An agent uses your default pi model with tools off unless you change it. Each one can have its own model, instructions, and tools that run on your Mac.

**Privacy.** When you mention or reply to an agent, pi sends your post and thread history to the configured model provider. This can include linked excerpts, attached text, local file paths, and up to four images from the two most recent posts. With a remote provider, this data leaves your Mac even when tools are off.

| A conversation in dark mode | Mentioning an agent |
| --- | --- |
| ![Sam and @pi discuss reading notes in a thread](docs/screenshots/dark.png) | ![Typing @p brings up the @pi suggestion above the draft](docs/screenshots/compose.png) |

## Your data

Tori stores `tori.db` (SQLite) and `attachments/` in `~/Library/Application Support/Tori/` by default. Open **Settings** (⌘,) to move your library or open an existing one.

In builds with iCloud support, **Settings → Library → iCloud Sync** lets you merge posts, replies, articles, tags, favorites, pinned posts, attachments and Trash with your private iCloud library. Sync is off by default. Turning it off keeps both copies. See [CloudKit setup](docs/cloudkit.md).

**File → Export** (⌘E) saves your posts and tags in a JSON file and copies attachments into a folder. You can restore deleted posts from **Trash** for 30 days unless you empty it sooner.

## iPhone and iPad

The native app in [ios/](ios) keeps its own library and syncs it with your Mac through iCloud. Write posts and replies, tick tasks, browse nested tags, search, and filter by date. Its share extension saves text, links, photos, videos, and files from other apps. Agents, the CLI, and choosing a library location stay on the Mac.

It needs iOS or iPadOS 26 or later. [Build it in Xcode](#development) to install it.

| Timeline | Views and tags | A thread in dark mode |
| --- | --- | --- |
| ![The iPhone timeline, with an article card and a post with a picture](docs/screenshots/iphone-timeline.png) | ![The iPhone app’s list of views, above nested tags](docs/screenshots/iphone-sidebar.png) | ![Sam and @pi discuss reading notes in a thread on iPhone](docs/screenshots/iphone-thread.png) |

## CLI

Choose **Tori → Install Command Line Tool…** to use your library from scripts or the terminal. Posts created through the CLI don’t trigger agent replies.

```sh
tori post create "Remember to order seeds" --tag Garden/Seeds --create-tags
tori tag list
tori post list --tag Garden
tori post list --limit 10
tori search "seeds"
tori task list
```

Output defaults to JSON. Use `--text` for readable output, `--library <dir>` to select a library, or `tori schema` for the full command reference.

## Development

Tori uses [mygo](https://github.com/egoist/mygo), Preact, and Vite. Install [Go](https://go.dev) and [Bun](https://bun.sh) to run it locally.

```sh
bun install
bun run dev       # Start Tori Dev with a separate library
```

The iPhone and iPad app is native SwiftUI: open `ios/Tori.xcodeproj` in Xcode, choose your team under Signing & Capabilities, and run it. See [the iPhone app](docs/cloudkit.md#the-iphone-app).

### Testing and building

```sh
bun run typecheck
CGO_ENABLED=0 go test ./...
bun test          # Front-end tests
(cd ios/ToriKit && swift test)
bun run build     # Build Tori.app in build/
bun run build:cli # Build the standalone CLI
```

After changing Go services, run `bun run generate` to update `src/mygo.ts`. To refresh the Mac screenshots with sample data, start `bun run dev:web` and run `docs/demo/screenshots.sh` in another terminal.

<details>
<summary>Releasing a version</summary>

Update `version` in [package.json](package.json), add a `## <version>` section to [CHANGELOG.md](CHANGELOG.md), commit, and push the matching `v<version>` tag. The [release workflow](.github/workflows/release.yml) builds, signs, notarizes, and publishes Tori.

Set the repository secrets `MACOS_CERTIFICATE` (base64 .p12), `APPLE_API_KEY` (base64 .p8), `APPLE_API_KEY_ID`, `APPLE_API_ISSUER`, and `MYGO_UPDATER_PRIVATE_KEY`. Add `TORI_CLOUDKIT_PROFILE` (base64 provisioning profile) to include iCloud sync; without it, the release is local only. Back up the updater key securely. Installed copies only accept updates signed with that key.

</details>

## License

[MIT](LICENSE)
