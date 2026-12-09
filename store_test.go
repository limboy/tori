package main

import (
	"database/sql"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func openTest(t *testing.T) (*Posts, *Tags, *Files) {
	t.Helper()
	s, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return &Posts{s}, &Tags{s}, &Files{s}
}

func TestStarterTags(t *testing.T) {
	_, tags, _ := openTest(t)
	list, err := tags.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != len(starterTags) || list[0].Name != "Ideas" {
		t.Fatalf("starter tags = %+v", list)
	}
}

func TestPostsByTagSearchAndPaging(t *testing.T) {
	posts, tags, files := openTest(t)
	reading, err := tags.Create(TagInput{Name: "Books", Icon: "📖", Color: "#5f7fa8"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tags.Create(TagInput{Name: "books"}); err == nil {
		t.Fatal("a tag name differing only in case should be refused")
	}

	att, err := files.AddText("a long pasted text")
	if err != nil {
		t.Fatal(err)
	}
	for i := range 7 {
		in := NewPost{Body: "post " + string(rune('a'+i))}
		if i%2 == 0 {
			in.Tags = []string{reading.ID}
		}
		if i == 6 {
			in.Attachments = []string{att.ID}
		}
		if _, err := posts.Create(in); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := posts.Create(NewPost{Body: "   "}); err == nil {
		t.Fatal("an empty post should be refused")
	}

	page, err := posts.List(Query{View: reading.ID, Limit: 3})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Posts) != 3 || !page.HasMore || page.Posts[0].Body != "post g" {
		t.Fatalf("first page = %+v", page)
	}
	if len(page.Posts[0].Attachments) != 1 || page.Posts[0].Attachments[0].Text != "a long pasted text" {
		t.Fatalf("attachment not on its post: %+v", page.Posts[0])
	}
	last := page.Posts[len(page.Posts)-1]
	page, err = posts.List(Query{View: reading.ID, Limit: 3, BeforeTime: last.CreatedAt, BeforeID: last.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Posts) != 1 || page.HasMore || page.Posts[0].Body != "post a" {
		t.Fatalf("second page = %+v", page)
	}

	untagged, _ := posts.List(Query{View: "untagged"})
	if len(untagged.Posts) != 3 {
		t.Fatalf("untagged = %d posts, want 3", len(untagged.Posts))
	}
	found, _ := posts.List(Query{View: "all", Search: "post c"})
	if len(found.Posts) != 1 {
		t.Fatalf("search found %d posts, want 1", len(found.Posts))
	}
	// From is inclusive and To exclusive.
	all, _ := posts.List(Query{View: "all"})
	newest, oldest := all.Posts[0].CreatedAt, all.Posts[len(all.Posts)-1].CreatedAt
	for _, c := range []struct {
		from, to int64
		want     int
	}{
		{oldest, 0, 7},
		{newest + 1, 0, 0},
		{0, newest + 1, 7},
		{0, oldest, 0},
		{oldest, newest + 1, 7},
	} {
		got, _ := posts.List(Query{View: "all", From: c.from, To: c.to})
		if len(got.Posts) != c.want {
			t.Fatalf("from %d to %d found %d posts, want %d", c.from, c.to, len(got.Posts), c.want)
		}
	}
	days, err := posts.Days(reading.ID)
	if err != nil {
		t.Fatal(err)
	}
	sum := 0
	for _, d := range days {
		sum += d.Count
	}
	if sum != 4 || days[len(days)-1].Day != time.UnixMilli(newest).Local().Format(time.DateOnly) {
		t.Fatalf("days = %+v", days)
	}
	pct, _ := posts.List(Query{View: "all", Search: "%"})
	if len(pct.Posts) != 0 {
		t.Fatalf("%% should match literally, found %d", len(pct.Posts))
	}

	c, _ := posts.Counts()
	if c.All != 7 || c.Untagged != 3 {
		t.Fatalf("counts = %+v", c)
	}

	// Deleting hides a post and restoring brings it back.
	id := found.Posts[0].ID
	if err := posts.Delete(id); err != nil {
		t.Fatal(err)
	}
	if c, _ := posts.Counts(); c.All != 6 {
		t.Fatalf("after delete, all = %d", c.All)
	}
	if err := posts.Restore(id); err != nil {
		t.Fatal(err)
	}
	if c, _ := posts.Counts(); c.All != 7 {
		t.Fatalf("after restore, all = %d", c.All)
	}

	// Renaming a tag keeps it on its posts; deleting it leaves them untagged.
	if err := tags.Update(reading.ID, TagInput{Name: "Reading list", Icon: "📚", Color: "#5f7fa8"}); err != nil {
		t.Fatal(err)
	}
	list, _ := tags.List()
	for _, g := range list {
		if g.ID == reading.ID && (g.Name != "Reading list" || g.Count != 4) {
			t.Fatalf("renamed tag = %+v", g)
		}
	}
	if err := tags.Delete(reading.ID); err != nil {
		t.Fatal(err)
	}
	if c, _ := posts.Counts(); c.Untagged != 7 {
		t.Fatalf("after deleting the tag, untagged = %d", c.Untagged)
	}
}

func TestReorderAndEdit(t *testing.T) {
	posts, tags, files := openTest(t)
	list, _ := tags.List()
	ids := []string{list[3].ID, list[2].ID, list[1].ID, list[0].ID}
	if err := tags.Reorder(ids); err != nil {
		t.Fatal(err)
	}
	list, _ = tags.List()
	if list[0].ID != ids[0] || list[3].ID != ids[3] {
		t.Fatalf("order = %v", list)
	}
	keep, _ := files.AddText("kept")
	drop, _ := files.AddText("dropped")
	added, _ := files.AddText("added while editing")
	p, err := posts.Create(NewPost{Body: "hello", Tags: []string{ids[0]}, Attachments: []string{keep.ID, drop.ID}})
	if err != nil {
		t.Fatal(err)
	}

	// Editing changes the text and the tags, keeps, drops and adds
	// attachments in the order given, and keeps the post's time.
	got, err := posts.Update(p.ID, NewPost{Body: " hello again ", Tags: []string{ids[1], ids[2], "missing"}, Attachments: []string{added.ID, keep.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if got.Body != "hello again" || got.CreatedAt != p.CreatedAt {
		t.Fatalf("edited post = %+v", got)
	}
	page, _ := posts.List(Query{})
	q := page.Posts[0]
	if len(q.Tags) != 2 || q.Tags[0] != ids[1] {
		t.Fatalf("tags = %v", q.Tags)
	}
	if len(q.Attachments) != 2 || q.Attachments[0].ID != added.ID || q.Attachments[1].ID != keep.ID {
		t.Fatalf("attachments = %+v", q.Attachments)
	}
	// The dropped attachment is unattached again, so Discard can remove it.
	if err := files.Discard(drop.ID); err != nil {
		t.Fatal(err)
	}

	// An attachment of another post can't be taken over.
	other, _ := posts.Create(NewPost{Body: "other"})
	if _, err := posts.Update(other.ID, NewPost{Body: "other", Attachments: []string{keep.ID}}); err != nil {
		t.Fatal(err)
	}
	page, _ = posts.List(Query{})
	for _, x := range page.Posts {
		if x.ID == other.ID && len(x.Attachments) != 0 {
			t.Fatalf("other post took %+v", x.Attachments)
		}
	}

	if _, err := posts.Update(p.ID, NewPost{Body: "  "}); err == nil {
		t.Fatal("an edit leaving the post empty should be refused")
	}
	if err := posts.Delete(p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := posts.Update(p.ID, NewPost{Body: "too late"}); err == nil {
		t.Fatal("editing a deleted post should be refused")
	}
}

func TestRepliesAndRetweets(t *testing.T) {
	posts, _, _ := openTest(t)
	root, _ := posts.Create(NewPost{Body: "root"})
	r1, err := posts.Create(NewPost{Body: "first reply", ReplyTo: root.ID})
	if err != nil {
		t.Fatal(err)
	}
	if r1.ReplyTo != root.ID || r1.Ref == nil || r1.Ref.Body != "root" {
		t.Fatalf("reply = %+v", r1)
	}
	r2, _ := posts.Create(NewPost{Body: "reply to the reply", ReplyTo: r1.ID})
	other, _ := posts.Create(NewPost{Body: "not in the thread"})

	// A thread is every reply under the post that started it, whichever
	// of its posts it is opened from.
	for _, from := range []int64{root.ID, r1.ID, r2.ID} {
		page, err := posts.List(Query{View: "thread:" + strconv.FormatInt(from, 10)})
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Posts) != 3 || page.Posts[0].ID != r2.ID || page.Posts[2].ID != root.ID {
			t.Fatalf("thread from %d = %+v", from, page.Posts)
		}
		if page.Posts[2].Replies != 1 {
			t.Fatalf("root replies = %d", page.Posts[2].Replies)
		}
	}

	// A plain retweet needs no text, and retweeting it retweets the original.
	rt, err := posts.Create(NewPost{RepostOf: other.ID})
	if err != nil {
		t.Fatal(err)
	}
	if rt.Ref == nil || rt.Ref.ID != other.ID {
		t.Fatalf("retweet = %+v", rt)
	}
	rt2, _ := posts.Create(NewPost{RepostOf: rt.ID})
	if rt2.RepostOf != other.ID {
		t.Fatalf("retweet of a retweet points at %d, want %d", rt2.RepostOf, other.ID)
	}
	quote, err := posts.Create(NewPost{Body: "worth reading again", RepostOf: other.ID})
	if err != nil {
		t.Fatal(err)
	}
	// A thread takes in the quotes of its posts, but not plain retweets,
	// nor the replies to a quote, which start a thread of their own.
	rtRoot, _ := posts.Create(NewPost{RepostOf: root.ID})
	quoteRoot, _ := posts.Create(NewPost{Body: "quoting the root", RepostOf: root.ID})
	quoteR1, _ := posts.Create(NewPost{Body: "quoting the reply", RepostOf: r1.ID})
	underQuote, _ := posts.Create(NewPost{Body: "about the quote", ReplyTo: quoteR1.ID})
	page, err := posts.List(Query{View: "thread:" + strconv.FormatInt(r2.ID, 10)})
	if err != nil {
		t.Fatal(err)
	}
	got := map[int64]Post{}
	for _, x := range page.Posts {
		got[x.ID] = x
	}
	if len(page.Posts) != 5 || got[quoteRoot.ID].ID == 0 || got[quoteR1.ID].ID == 0 || got[rtRoot.ID].ID != 0 || got[underQuote.ID].ID != 0 {
		t.Fatalf("thread with quotes = %+v", page.Posts)
	}
	if got[root.ID].Quotes != 1 || got[r1.ID].Quotes != 1 || got[r2.ID].Quotes != 0 {
		t.Fatalf("quotes: root %d, r1 %d, r2 %d", got[root.ID].Quotes, got[r1.ID].Quotes, got[r2.ID].Quotes)
	}
	if got[quoteR1.ID].Replies != 1 {
		t.Fatalf("quote replies = %d", got[quoteR1.ID].Replies)
	}
	if page.Root != root.ID {
		t.Fatalf("thread root = %d, want %d", page.Root, root.ID)
	}
	// A quote's own thread starts with the quote, and holds its replies.
	qt, _ := posts.List(Query{View: "thread:" + strconv.FormatInt(underQuote.ID, 10)})
	if qt.Root != quoteR1.ID || len(qt.Posts) != 2 {
		t.Fatalf("quote's thread = root %d, %+v", qt.Root, qt.Posts)
	}
	for _, id := range []int64{rtRoot.ID, quoteRoot.ID, quoteR1.ID, underQuote.ID} {
		if err := posts.Delete(id); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := posts.Create(NewPost{Body: "x", ReplyTo: root.ID, RepostOf: other.ID}); err == nil {
		t.Fatal("a post that replies and retweets should be refused")
	}
	if _, err := posts.Update(quote.ID, NewPost{}); err != nil {
		t.Fatalf("emptying a quote leaves a retweet: %v", err)
	}
	if _, err := posts.Update(r1.ID, NewPost{}); err == nil {
		t.Fatal("emptying a reply should be refused")
	}

	// Deleting the original takes its plain retweets with it; the quote,
	// now empty too, goes as well. Restoring brings them all back.
	before, _ := posts.Counts()
	if err := posts.Delete(other.ID); err != nil {
		t.Fatal(err)
	}
	if c, _ := posts.Counts(); c.All != before.All-4 {
		t.Fatalf("after deleting the original, all = %d, want %d", c.All, before.All-4)
	}
	if _, err := posts.Create(NewPost{RepostOf: other.ID}); err == nil {
		t.Fatal("retweeting a deleted post should be refused")
	}
	if err := posts.Restore(other.ID); err != nil {
		t.Fatal(err)
	}
	if c, _ := posts.Counts(); c.All != before.All {
		t.Fatalf("after restoring, all = %d, want %d", c.All, before.All)
	}

	// A reply to a deleted post keeps its place, with nothing to show.
	if err := posts.Delete(r1.ID); err != nil {
		t.Fatal(err)
	}
	page, _ = posts.List(Query{View: "thread:" + strconv.FormatInt(r2.ID, 10)})
	if len(page.Posts) != 2 || page.Posts[0].ID != r2.ID || page.Posts[0].Ref != nil || page.Posts[0].ReplyTo != r1.ID {
		t.Fatalf("thread after deleting the middle = %+v", page.Posts)
	}
}

func TestCleanupMarksRemovedRefs(t *testing.T) {
	posts, _, _ := openTest(t)
	root, _ := posts.Create(NewPost{Body: "root"})
	reply, _ := posts.Create(NewPost{Body: "reply", ReplyTo: root.ID})
	posts.Delete(root.ID)
	if _, err := posts.s.db.Exec(`UPDATE posts SET deleted_at = 1 WHERE id = ?`, root.ID); err != nil {
		t.Fatal(err)
	}
	if err := posts.s.Cleanup(); err != nil {
		t.Fatal(err)
	}
	page, _ := posts.List(Query{})
	if len(page.Posts) != 1 || page.Posts[0].ID != reply.ID || page.Posts[0].ReplyTo != -1 {
		t.Fatalf("after cleanup = %+v", page.Posts)
	}
}

func TestMigrateFromV1(t *testing.T) {
	dir := t.TempDir()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "tori.db"))
	if err != nil {
		t.Fatal(err)
	}
	v1 := strings.NewReplacer("\treply_to   INTEGER,\n", "", "\trepost_of  INTEGER\n", "", "deleted_at INTEGER,\n", "deleted_at INTEGER\n").Replace(schema)
	if _, err := db.Exec(v1 + `INSERT INTO posts (body, created_at, updated_at) VALUES ('old', 1, 1); PRAGMA user_version = 1;`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	s, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	posts := &Posts{s}
	page, err := posts.List(Query{})
	if err != nil || len(page.Posts) != 1 || page.Posts[0].Body != "old" {
		t.Fatalf("migrated = %+v, %v", page, err)
	}
	if _, err := posts.Create(NewPost{Body: "new reply", ReplyTo: page.Posts[0].ID}); err != nil {
		t.Fatal(err)
	}
}

func TestSetTask(t *testing.T) {
	posts, _, _ := openTest(t)
	p, _ := posts.Create(NewPost{Body: "groceries\n- [ ] milk\n- [x] eggs\n1. [ ] bread\nnot - [ ] a task"})
	got, err := posts.SetTask(p.ID, 1, true)
	if err != nil {
		t.Fatal(err)
	}
	got, err = posts.SetTask(p.ID, 2, false)
	if err != nil {
		t.Fatal(err)
	}
	got, err = posts.SetTask(p.ID, 3, true)
	if err != nil {
		t.Fatal(err)
	}
	if want := "groceries\n- [x] milk\n- [ ] eggs\n1. [x] bread\nnot - [ ] a task"; got.Body != want {
		t.Fatalf("body = %q, want %q", got.Body, want)
	}
	for _, line := range []int{0, 4, 5, -1} {
		if _, err := posts.SetTask(p.ID, line, true); err == nil {
			t.Fatalf("line %d is no task and should be refused", line)
		}
	}
	posts.Delete(p.ID)
	if _, err := posts.SetTask(p.ID, 1, false); err == nil {
		t.Fatal("a deleted post's tasks should be refused")
	}
}

func TestTrash(t *testing.T) {
	posts, _, files := openTest(t)
	att, _ := files.Add("a.txt", "text/plain", []byte("hi"))
	kept, _ := posts.Create(NewPost{Body: "kept"})
	gone, _ := posts.Create(NewPost{Body: "gone", Attachments: []string{att.ID}})
	rt, _ := posts.Create(NewPost{RepostOf: gone.ID})
	reply, _ := posts.Create(NewPost{Body: "reply", ReplyTo: gone.ID})
	posts.Delete(gone.ID)

	// The trash shows the post, not the retweet that went with it.
	page, _ := posts.List(Query{View: "trash"})
	if len(page.Posts) != 1 || page.Posts[0].ID != gone.ID {
		t.Fatalf("trash = %+v", page.Posts)
	}
	if c, _ := posts.Counts(); c.All != 2 || c.Trash != 1 {
		t.Fatalf("counts = %+v", c)
	}
	if d, _ := posts.Days("trash"); len(d) != 1 || d[0].Count != 1 {
		t.Fatalf("trash days = %+v", d)
	}

	// Cleanup keeps what was deleted within trashDays.
	if err := posts.s.Cleanup(); err != nil {
		t.Fatal(err)
	}
	if c, _ := posts.Counts(); c.Trash != 1 {
		t.Fatalf("cleanup emptied a fresh trash: %+v", c)
	}

	if err := posts.purge(gone.ID); err != nil {
		t.Fatal(err)
	}
	var n int
	posts.s.db.QueryRow(`SELECT COUNT(*) FROM posts WHERE id IN (?, ?)`, gone.ID, rt.ID).Scan(&n)
	if n != 0 {
		t.Fatal("the post and its retweet should be gone for good")
	}
	if _, err := os.Stat(filepath.Join(posts.s.files, att.ID+".txt")); !os.IsNotExist(err) {
		t.Fatalf("attachment file left behind: %v", err)
	}
	page, _ = posts.List(Query{})
	if len(page.Posts) != 2 || page.Posts[0].ID != reply.ID || page.Posts[0].ReplyTo != -1 || page.Posts[1].ID != kept.ID {
		t.Fatalf("after deleting forever = %+v", page.Posts)
	}

	// A retweet removed on its own shows in the trash, and empties with it.
	other, _ := posts.Create(NewPost{Body: "other"})
	rt2, _ := posts.Create(NewPost{RepostOf: other.ID})
	posts.Delete(rt2.ID)
	posts.Delete(kept.ID)
	if c, _ := posts.Counts(); c.Trash != 2 {
		t.Fatalf("counts = %+v", c)
	}
	if err := posts.emptyTrash(); err != nil {
		t.Fatal(err)
	}
	if c, _ := posts.Counts(); c.Trash != 0 || c.All != 2 {
		t.Fatalf("after emptying = %+v", c)
	}
}

func TestVideoSize(t *testing.T) {
	posts, _, files := openTest(t)
	att, _ := files.Add("clip.mp4", "video/mp4", []byte("not really a video"))
	if err := files.SetSize(att.ID, 0, 1920); err == nil {
		t.Fatal("a zero width should be refused")
	}
	if err := files.SetSize(att.ID, 1080, 1920); err != nil {
		t.Fatal(err)
	}
	p, err := posts.Create(NewPost{Attachments: []string{att.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if a := p.Attachments[0]; a.Width != 1080 || a.Height != 1920 {
		t.Fatalf("attachment = %+v", a)
	}
}

func TestMigrateFromV2(t *testing.T) {
	dir := t.TempDir()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "tori.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(schema + schemaV2 + `INSERT INTO attachments (id, kind, name, mime, size, created_at) VALUES ('a_1', 'file', 'x', 'video/mp4', 1, 1); PRAGMA user_version = 2;`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	s, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := (&Files{s}).SetSize("a_1", 640, 480); err != nil {
		t.Fatal(err)
	}
}
