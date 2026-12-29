# Changelog

Each version's section is what Tori's update window shows when that version
is out. Add one, under a `## <version>` heading, before tagging a release.

## 0.12.3

- On Mac, posts and articles now render Markdown tables, with column alignment and horizontal scrolling when a table is wider than the column.
- On Mac, posts and articles now render TeX math with KaTeX — both block (`$$...$$`, `\[...\]`) and inline (`$...$`, `\(...\)`). Invalid formulas are left as written, and prices like `$5-$10` stay plain text.
- On Mac, ```` ```mermaid ```` code blocks now render as diagrams using the app's colors and fonts, including math in labels. Diagrams that can't be drawn fall back to their source code with the error message.

## 0.12.2

- Paragraphs in posts have more space between them, on Mac, iPhone and iPad.
- On Mac, the popup for editing a post is now a compact card with a title, the post's date and more room to write. Its top edge stays still while you type.
- On Mac, closing the edit popup no longer puts a focus ring on the post's date.
- On Mac, the list of agents you can mention with `@` opens below the text while you edit a post, so the top of the window no longer cuts it off.

## 0.12.1

- Removed the built-in `@pi` agent. Only agents you add in **Settings → Agents** are listed now; you can add one named `pi` yourself if you want it, and saved agents can be renamed or deleted like any other.
- On Mac, after sending an inline reply in the feed, focus no longer jumps back to the post row. Cancelling still returns focus to it.

## 0.12.0

- Tori has a new icon: a silver-throated bushtit, round as a ball of fluff, on a pale blue sky. It has a dark version too, and the same bird keeps you company where there are no posts yet.
- On iPhone and iPad: videos now play in the full-screen viewer, where you can swipe between them and your pictures, and they show a preview while you write. You can open attachments before posting.
- On iPhone and iPad: a refreshed writing toolbar and tag picker, and messages that stay visible over open sheets, so you can see when a post couldn't be saved.

## 0.11.0

- Refreshed the timeline and sidebar with macOS vibrancy, compact timestamps, and automatic folding with Show more for long posts.
- The media viewer now supports videos alongside images, zooms from thumbnails, and slides between items.
- Redesigned the article editor with a unified header bar, Discard/Cancel controls, and automatic draft recovery.
- Added a `···` actions menu to the post and article detail header.
- On iPhone and iPad: added a Share Extension, date-range filtering, saved post and reply drafts, a full-screen image viewer, and a refreshed timeline layout.

## 0.10.1

- Editing a long comment no longer makes the page jump with each key you press. Writing a longer reply or post no longer shifts the list behind it, either.
- A comment you're editing stays where it is on screen when a new reply arrives.

## 0.10.0

- Creating a post now keeps you in the feed instead of opening its detail view.
- Feed posts now share the same layout, content and actions as the detail view, including full Markdown, videos, attachments, active agent runs, and heart, reply and `···` buttons. The right-click menu has been replaced by the `···` button.
- Clicking a post body no longer opens its detail view; use the date link (or click an article card) to open it. Text in the feed now uses the normal text cursor.
- Editing a post from the feed opens in a popup and returns to the feed after saving or canceling; editing an article from the feed returns to the feed when closed.
- Clicking Reply in the feed opens an inline reply composer right under the post.

## 0.9.0

- Search now finds every word you type, in any order. Put a phrase in quotes to match it exactly. Matches are highlighted, and `tori search` and `tori task list --search` work the same way.
- New keyboard shortcuts: ⌘N for a new post, ⌥⌘N for a new article, Esc or ⌘[ to go back. Press ⌘/ or choose Help → Keyboard Shortcuts to see them all.
- A post you haven't sent is still there when you reopen Tori (its attachments and tags aren't kept).
- Tick tasks right in the list, without opening the post.
- While writing, Return continues a list or quote, Tab and Shift-Tab indent or nest list items, and ⌘B, ⌘I and ⌘K now work in posts and comments too.
- The article editor has a Done button.
- The image viewer has Close, Previous and Next buttons.
- Older posts show their age in weeks, months or years.

## 0.8.5

- Nested lists in posts and articles now show with their indentation, and nested tasks count and tick correctly.

## 0.8.4

- When writing a long article, the space below the last line no longer jumps away as you type, and it's a little smaller.

## 0.8.3

- Move several posts or articles to Trash at once. Right-click a feed item and choose Select, or ⌘-click it. Click more items or Shift-click to select a range, then click Delete or press ⌘⌫. Press Esc to cancel.

## 0.8.2

- Articles now publish as you type, and clearing both the title and text deletes the article.
- The article editor has a simpler layout with no save status line, and its header can be dragged to move the window.
- Activities now has a subtle pen button for writing an article, the composer is hidden in Favorites and Tasks, and the pen icon is easier to spot.

## 0.8.1

- In the article editor, the caret now stays the height of the text, including on a new empty line and while composing with an input method.

## 0.8.0

- Tags are back, and they nest: type `#` in the composer or choose Add tag to file a post or article, and click a tag to see its posts, articles and replies, including those in tags nested under it. Type `#work/ideas` to nest ideas under work; drag tags to reorder siblings, right-click to edit, add a nested tag or delete, and collapse a tag to hide its children.
- A new Untagged view lists posts and articles with no tags, and writing in a tag's view files the new post under that tag.
- Pin a post or article from its menu to keep it at the top of the timeline, above newer posts. Use `tori post pin` and `tori post unpin` from the command line.
- Tags and pinned posts sync through iCloud with the iPhone and iPad app, and exports include tags.
- The command line has new `tori tag` commands to list, create, edit, delete and reorder tags, and `--tag` filters on `tori post list`, `tori search`, `tori task list` and `tori days`.
- Picking a post now opens its thread in place of the list. Back returns to where you were in the list, with the post you just read selected.
- On iPhone and iPad: browse, create, edit, delete and nest tags from the sidebar; add tags while composing; pin posts and articles; set the font and text size for posts and the composer in Settings; and see compact relative times like 5m and 2h on posts and comments.
- Thread and comment spacing is tighter, post previews and linked post references use the full post text size, and the sidebar collapses into an overlay below 720 px.

## 0.7.2

- On iPhone and iPad, comment or reply right in the thread from the composer at the bottom, with photos, files and tasks; tap a comment's Reply button to answer it, or switch back to commenting on the post. Buttons now say Comment or Reply to match.
- Deleting a post no longer shows a Trash toast with Restore; restore it from Trash instead.
- The expanded post's action buttons no longer get a background on hover.

## 0.7.1

- Changes made on this Mac now reach your other devices within seconds instead of waiting for the next minute.
- Your name, photo and your agents' photos now sync to the iPhone and iPad app, so your posts show them there too.
- Right-click a post in the timeline to edit it, copy its link or text, or delete it.

## 0.7.0

- Turn on iCloud Sync in Settings → Library to keep your library in your private iCloud account. Turning it on merges posts, articles, replies, favorites, tasks, attachments and Trash, and keeps them in sync while Tori is open, with Sync Now when you want it right away. Sync is off by default.
- Changes made offline are sent later, and if the same post is edited differently in two places, one version stays on the post and the other is saved as a copy.
- Turning sync off leaves your data on this Mac and in iCloud. Export a backup before turning it on for the first time.

## 0.6.4

- The Posts timeline, search results, and activity heatmap now include only top-level posts. Comments and replies are still available in their threads.

## 0.6.3

- Searching Activities now lists the comments and replies that match, instead of the post or article whose thread holds them.
- Timeline previews show all of a post's pictures in a row that scrolls across, and clicking one opens the viewer.

## 0.6.2

- Search in Activities now also matches comments and replies, listing the post or article whose thread holds the match.
- Timeline preview text follows the post font size setting, and posts no longer get a background on hover.

## 0.6.1

- The timeline now shows each author's avatar and the day and time on every row, instead of sticky date headings.
- Quotes in posts and articles line up with the text around them.
- The activity heatmap in the sidebar is blue.
- The new article editor no longer shows a status line, and Esc no longer discards a new article; use Discard, and Undo brings it back.

## 0.6.0

- The feed is split into a timeline and a reading pane: the middle column lists posts and articles by day, and clicking an item opens its thread on the right so you can read and reply without losing your place. Your search, date filter and place in the list stay put.
- Write a new post below the list, or a comment below the thread. In a narrow window, use Back to return to the list, and press ↑ / ↓ to select the previous or next item in the list. The window now keeps at least 960×600 so the two panes fit.
- The timeline shows article cards with their title, opening lines, reading time and cover image when available.
- The Posts count in the sidebar no longer includes comments and replies.
- Heart and speech-bubble buttons now share the same icons across posts, comments and replies.

## 0.5.0

- Mention an agent in a post or reply, like `@pi what should I read next?`, and it answers in the thread. Typing `@` lists your agents; reply to an answer to keep talking without mentioning it again. Replies stream in, with Stop and Retry.
- Agents are pi, run on your Mac with your own logins and API keys. `@pi` is built in; add your own in Settings → Agents, each with its model, thinking level, tools, photo and instructions.
- Asking an agent to reply sends your post and thread history to your model provider, which can include linked post excerpts, attached text, local file paths and images. An agent with tools can use them on your Mac.
- Comments and replies are threaded: click a post or its comment count to open its thread, comment on the original post, or reply under a comment. Each comment and its replies share one vertical line, and the heart adds any post, comment or reply to Favorites.
- Set your username and photo in Settings → Profile. Each post shows who wrote it, with their photo, username and time, and the article reader shows its author too.
- Tags and backlinks have been removed: there are no tag views or `#` tagging in the app, and the `tag` and `--tag` options are gone from the command line. Links to other posts still show as cards.

## 0.4.0

- Write articles: a post with a title, in its own editor opened from the Articles view. Publish with Cmd-Return and read it in full in its thread, with headings, quotes and rules. Timelines show articles as cards, with the first picture as a cover.
- Put pictures and videos inside an article by dropping, pasting or picking them at the cursor, with a formatting toolbar and a Write / Preview switch. Show several together as a gallery strip or collage rows, and click a picture to step through the article's pictures with the arrow keys.
- The sidebar has new Activities, Posts and Articles views with counts. Search also matches article titles.
- Use `--title` with `tori post create` and `tori post update` to write articles from the command line, and `--view posts|articles` to list them. Image lines in an article attach the files they point to.
- Exports include article titles.
- Tag pills on posts now look like the chips in the composer.

## 0.3.3

- Opening the tag menu puts the cursor in its search field, so you can start typing right away.
- The tag menu no longer has a title, so it takes up less room.

## 0.3.2

- A new Tasks view in the sidebar lists the open checklist tasks from all your posts.
- Retweets are replaced by post links: link to another post, and the linked post shows a backlink to the posts that mention it.
- Tighter spacing in a post's details line and action buttons.

## 0.3.1

- When you type with an input method such as Chinese or Japanese, pressing Enter to confirm a word no longer sends the post. Press Enter again to post. Picking or naming a tag works the same way.

## 0.3.0

- Use a post's menu to add it to Favorites or remove it. Find your saved posts under Favorites in the sidebar.
- Use `tori post favorite` and `tori post unfavorite` to manage favorites from the command line, and `tori post list --view favorites` to list them.

## 0.2.0

- Tags can be nested: write a tag like `#work/ideas` to file it under `work`.
- Each post now has an actions menu for the things you can do with it.
- Tags now appear after the time in a post's details line.

## 0.1.3

- Right-clicking an empty part of the window no longer shows a menu with Reload. Text fields and selected text keep their usual menu, for spelling, Copy and Paste.

## 0.1.2

- Deleted posts now go to a Trash, where you can restore them.
- Link to another post from a post, and write checklist tasks you can tick off.
- Tori now has a command-line tool; install it from the new settings pane. The timeline updates live when your library changes.
- Posts with videos keep their place while the videos load, so the timeline no longer jumps.
- The tag sidebar animates when you reorder tags.
- Tori won't open a library made by a newer version of the app, so it can't damage it.
- Fixes: post links are read more reliably, and the settings window now appears at the right height.

## 0.1.1

- Messages like "Post deleted" now appear just above the box where you write, over your posts, instead of at the top of the window.
- The Undo button stays up for 3 seconds instead of 6, so it's out of your way sooner.

## 0.1.0

The first release of Tori, a private timeline for your own thoughts that lives on your Mac.

- Write a post and press Enter. Tag it as you type with `#`, and paste or drop images and files.
- Reply to posts to keep a thought going, and retweet or quote them to bring them back.
- Every tag has an emoji, a colour and a live count in the sidebar; drag to reorder, right-click to edit.
- Search posts and attachment names, undo deletes, and export everything as JSON with File → Export.
- Settings can move your library to any folder, such as iCloud Drive, and change the appearance, font and text size.
- Tori checks for updates and shows what changed in each new version. Use Tori → Check for Updates… to check now.
