package main

import (
	"bytes"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestArticles(t *testing.T) {
	posts, _, _ := openTest(t)
	note, err := posts.Create(NewPost{Body: "a quick thought"})
	if err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("word ", 4000) // past a post's limit, within an article's
	art, err := posts.Create(NewPost{Title: "  Why I stopped\n using folders ", Body: long, Tags: []string{starterTags[0].ID}})
	if err != nil {
		t.Fatal(err)
	}
	if art.Title != "Why I stopped using folders" {
		t.Fatalf("title = %q, want it on one line and trimmed", art.Title)
	}
	if _, err := posts.Create(NewPost{Body: long}); err == nil {
		t.Fatal("a post past maxBody should be refused")
	}
	if _, err := posts.Create(NewPost{Title: "Too long", Body: strings.Repeat("x", maxArticleBody+1)}); err == nil {
		t.Fatal("an article past maxArticleBody should be refused")
	}
	if _, err := posts.Create(NewPost{Title: strings.Repeat("t", maxTitle+1)}); err == nil {
		t.Fatal("a title past maxTitle should be refused")
	}
	if _, err := posts.Create(NewPost{Title: "A reply", Body: "x", ReplyTo: note.ID}); err == nil {
		t.Fatal("an article should not be a reply")
	}
	// A title is enough: the text can come later.
	empty, err := posts.Create(NewPost{Title: "Notes to self"})
	if err != nil {
		t.Fatal(err)
	}

	c, err := posts.Counts()
	if err != nil {
		t.Fatal(err)
	}
	if c.All != 3 || c.Posts != 1 || c.Articles != 2 {
		t.Fatalf("counts = %+v, want 3 in all, 1 post, 2 articles", c)
	}

	ids := func(view, search string) []string {
		t.Helper()
		page, err := posts.List(Query{View: view, Search: search})
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, p := range page.Posts {
			out = append(out, p.ID)
		}
		return out
	}
	if got := ids("posts", ""); len(got) != 1 || got[0] != note.ID {
		t.Fatalf("posts view = %v, want only the note", got)
	}
	if got := ids("articles", ""); len(got) != 2 || got[0] != empty.ID || got[1] != art.ID {
		t.Fatalf("articles view = %v, want both articles, newest first", got)
	}
	if got := ids("all", ""); len(got) != 3 {
		t.Fatalf("all view = %v, want posts and articles", got)
	}
	if got := ids("all", "folders"); len(got) != 1 || got[0] != art.ID {
		t.Fatalf("search by title = %v, want the article", got)
	}

	// An article keeps a title; a post can't gain one.
	if _, err := posts.Update(art.ID, NewPost{Body: "shorter now"}); err == nil {
		t.Fatal("an article's edit without a title should be refused")
	}
	edited, err := posts.Update(art.ID, NewPost{Title: "Folders, revisited", Body: "shorter now", Tags: art.Tags})
	if err != nil {
		t.Fatal(err)
	}
	if edited.Title != "Folders, revisited" || edited.Body != "shorter now" {
		t.Fatalf("edited = %+v", edited)
	}
	stillNote, err := posts.Update(note.ID, NewPost{Title: "sneaky", Body: "a quick thought, edited"})
	if err != nil {
		t.Fatal(err)
	}
	if stillNote.Title != "" {
		t.Fatalf("a post's edit gave it the title %q", stillNote.Title)
	}

	// A post linking to an article carries its title, for the card.
	linker, err := posts.Create(NewPost{Body: "worth rereading\ntori://post/" + art.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(linker.Links) != 1 || linker.Links[0].Title != "Folders, revisited" {
		t.Fatalf("links = %+v, want the article with its title", linker.Links)
	}

	// Deleting an article for good forgets its title too.
	if err := posts.Delete(art.ID); err != nil {
		t.Fatal(err)
	}
	if err := posts.purge(art.ID); err != nil {
		t.Fatal(err)
	}
	var title string
	if err := posts.s.db.QueryRow(`SELECT title FROM posts WHERE id = ?`, art.ID).Scan(&title); err != nil {
		t.Fatal(err)
	}
	if title != "" {
		t.Fatalf("purged article kept its title %q", title)
	}
}

func TestTitleMigrationFromV6(t *testing.T) {
	posts, _, _ := openTest(t)
	post, err := posts.Create(NewPost{Body: "written before articles"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := posts.s.db.Exec(`ALTER TABLE posts DROP COLUMN title; PRAGMA user_version = 6`); err != nil {
		t.Fatal(err)
	}
	dir := posts.s.dir
	if err := posts.s.Close(); err != nil {
		t.Fatal(err)
	}
	upgraded, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer upgraded.Close()
	posts = &Posts{upgraded}
	var v int
	if err := upgraded.db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		t.Fatal(err)
	}
	if v != schemaVersion {
		t.Fatalf("user_version = %d, want %d", v, schemaVersion)
	}
	page, err := posts.List(Query{View: "posts"})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Posts) != 1 || page.Posts[0].ID != post.ID || page.Posts[0].Title != "" {
		t.Fatalf("after upgrade posts = %+v, want the old post, untitled", page.Posts)
	}
	if _, err := posts.Create(NewPost{Title: "First article", Body: "hello"}); err != nil {
		t.Fatal(err)
	}
}

func TestCLIArticles(t *testing.T) {
	lib := newTestLib(t)
	art := mustCLIJSON[cliPost](t, lib, "", "post", "create", "--title", "On tags", "--body", "## Why\n\nBecause.")
	if art.Title != "On tags" || art.Body != "## Why\n\nBecause." {
		t.Fatalf("created = %+v", art)
	}
	mustCLIJSON[cliPost](t, lib, "", "post", "create", "just a post")

	list := mustCLIJSON[cliFeedPage](t, lib, "", "post", "list", "--view", "articles")
	if len(list.Posts) != 1 || list.Posts[0].ID != art.ID {
		t.Fatalf("articles = %+v", list.Posts)
	}
	list = mustCLIJSON[cliFeedPage](t, lib, "", "post", "list", "--view", "posts")
	if len(list.Posts) != 1 || list.Posts[0].Title != "" {
		t.Fatalf("posts = %+v", list.Posts)
	}

	renamed := mustCLIJSON[cliPost](t, lib, "", "post", "update", art.ID, "--title", "On tags, again")
	if renamed.Title != "On tags, again" || renamed.Body != art.Body {
		t.Fatalf("renamed = %+v", renamed)
	}
	if code, _, _ := runCLIWith(t, lib, "", "post", "update", art.ID, "--title", "  "); code == exitOK {
		t.Fatal("clearing an article's title should fail")
	}
	if code, _, _ := runCLIWith(t, lib, "", "post", "update", list.Posts[0].ID, "--title", "Now an article"); code == exitOK {
		t.Fatal("giving a post a title should fail")
	}
	if code, _, _ := runCLIWith(t, lib, "", "post", "create", "--title", "Reply", "--body", "x", "--reply-to", art.ID); code == exitOK {
		t.Fatal("an article reply should fail")
	}

	code, out, errOut := runCLIWith(t, lib, "", "--format", "text", "post", "get", art.ID)
	if code != exitOK || !strings.Contains(out, "· article") || !strings.Contains(out, "# On tags, again") {
		t.Fatalf("text output (exit %d, stderr %s):\n%s", code, errOut, out)
	}
}

func TestCLIArticleLocalMedia(t *testing.T) {
	lib := newTestLib(t)
	dir := t.TempDir()
	var pic bytes.Buffer
	if err := pngEncode(&pic, 30, 20); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"photo.png", "two words.png"} {
		if err := os.WriteFile(filepath.Join(dir, name), pic.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	essay := "Intro\n\n![A photo](photo.png)\n\n:::gallery\n./photo.png\ntwo%20words.png\nnot a file\n:::\n\n```\n![x](photo.png)\n```\n\n![web](https://example.com/a.png)"
	essayPath := filepath.Join(dir, "essay.md")
	if err := os.WriteFile(essayPath, []byte(essay), 0o644); err != nil {
		t.Fatal(err)
	}

	art := mustCLIJSON[cliPost](t, lib, "", "post", "create", "--title", "Walk", "--body-file", essayPath)
	if len(art.Attachments) != 2 {
		t.Fatalf("attachments = %+v", art.Attachments)
	}
	photo, words := art.Attachments[0], art.Attachments[1]
	if photo.Name != "photo.png" || photo.Width != 30 || photo.Height != 20 || words.Name != "two words.png" {
		t.Fatalf("attachments = %+v", art.Attachments)
	}
	want := "Intro\n\n![A photo](tori://file/" + photo.ID + ")\n\n:::gallery\n![](tori://file/" + photo.ID + ")\n![](tori://file/" + words.ID +
		")\nnot a file\n:::\n\n```\n![x](photo.png)\n```\n\n![web](https://example.com/a.png)"
	if art.Body != want {
		t.Fatalf("body =\n%s\nwant\n%s", art.Body, want)
	}

	// A file that isn't there stops it, before anything is written.
	before := mustCLIJSON[cliFeedPage](t, lib, "", "post", "list")
	if code, _, _ := runCLIWith(t, lib, "", "post", "create", "--title", "Gone", "--body", "![](/no/such/file.png)"); code == exitOK {
		t.Fatal("a missing file should fail")
	}
	if after := mustCLIJSON[cliFeedPage](t, lib, "", "post", "list"); len(after.Posts) != len(before.Posts) {
		t.Fatal("a failed create left a post")
	}

	// A post's text is only text.
	plain := mustCLIJSON[cliPost](t, lib, "", "post", "create", "--body", "![](/no/such/file.png)")
	if len(plain.Attachments) != 0 || plain.Body != "![](/no/such/file.png)" {
		t.Fatalf("plain post = %+v", plain)
	}

	// A new text for an article attaches its files, keeping the ones it had.
	abs := filepath.Join(dir, "photo.png")
	updated := mustCLIJSON[cliPost](t, lib, "", "post", "update", art.ID, "--body", "More\n\n![Again]("+abs+")")
	if len(updated.Attachments) != 3 || !strings.HasPrefix(updated.Body, "More\n\n![Again](tori://file/a_") {
		t.Fatalf("updated = %+v", updated)
	}
}

func pngEncode(w io.Writer, width, height int) error {
	return png.Encode(w, image.NewRGBA(image.Rect(0, 0, width, height)))
}
