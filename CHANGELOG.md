# Changelog

Each version's section is what Tori's update window shows when that version
is out. Add one, under a `## <version>` heading, before tagging a release.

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
