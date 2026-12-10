package main

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"os"
	"path/filepath"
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
	if len(list) != len(starterTags) {
		t.Fatalf("starter tags count = %d, want %d: %+v", len(list), len(starterTags), list)
	}
	for i, want := range starterTags {
		if list[i].ID != want.ID || list[i].Name != want.Name {
			t.Fatalf("starter[%d] = %+v, want %+v", i, list[i], want)
		}
		var pos, hlc string
		var syncState int
		if err := tags.s.db.QueryRow(`SELECT position, hlc, sync_state FROM tags WHERE id = ?`, want.ID).Scan(&pos, &hlc, &syncState); err != nil {
			t.Fatal(err)
		}
		if pos != want.Position || hlc != starterHLC || syncState != 1 {
			t.Fatalf("starter[%d] meta = (%q, %q, %d), want (%q, %q, 1)", i, pos, hlc, syncState, want.Position, starterHLC)
		}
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

	// Renaming a tag keeps it on its posts; deleting it tombstones tag + post_tags,
	// leaves posts untagged, and allows re-creating the same name.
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
	var tagDeletedAt sql.NullInt64
	if err := tags.s.db.QueryRow(`SELECT deleted_at FROM tags WHERE id = ?`, reading.ID).Scan(&tagDeletedAt); err != nil || !tagDeletedAt.Valid {
		t.Fatalf("deleted tag should be tombstoned: err=%v deleted_at=%+v", err, tagDeletedAt)
	}
	var livePT int
	if err := tags.s.db.QueryRow(`SELECT COUNT(*) FROM post_tags WHERE tag_id = ? AND deleted_at IS NULL`, reading.ID).Scan(&livePT); err != nil || livePT != 0 {
		t.Fatalf("post_tags for deleted tag should be tombstoned, live=%d err=%v", livePT, err)
	}
	recreated, err := tags.Create(TagInput{Name: "Reading list", Icon: "📘", Color: "#5f7fa8"})
	if err != nil {
		t.Fatalf("re-creating a deleted tag name failed: %v", err)
	}
	if recreated.ID == reading.ID {
		t.Fatalf("recreated tag reused old ID %q", recreated.ID)
	}
}

func TestReorderAndEdit(t *testing.T) {
	posts, tags, files := openTest(t)
	list, _ := tags.List()

	// Moving a single tag only bumps HLC on the moved tag.
	moveIDs := []string{list[0].ID, list[3].ID, list[1].ID, list[2].ID}
	if err := tags.Reorder(moveIDs); err != nil {
		t.Fatal(err)
	}
	hlcAfterMove := map[string]string{}
	for _, id := range moveIDs {
		var hlc string
		if err := tags.s.db.QueryRow(`SELECT hlc FROM tags WHERE id = ?`, id).Scan(&hlc); err != nil {
			t.Fatal(err)
		}
		hlcAfterMove[id] = hlc
	}
	if hlcAfterMove[list[3].ID] == starterHLC {
		t.Fatalf("moved tag should have new HLC, got %q", hlcAfterMove[list[3].ID])
	}
	for _, unchanged := range []string{list[0].ID, list[1].ID, list[2].ID} {
		if hlcAfterMove[unchanged] != starterHLC {
			t.Fatalf("unchanged tag %s got HLC %q, want %q", unchanged, hlcAfterMove[unchanged], starterHLC)
		}
	}

	// Full reversal works too.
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
	p, err := posts.Create(NewPost{Body: "hello", Tags: []string{ids[0], ids[1]}, Attachments: []string{keep.ID, drop.ID}})
	if err != nil {
		t.Fatal(err)
	}
	var keptTagHLC string
	if err := posts.s.db.QueryRow(`SELECT hlc FROM post_tags WHERE post_id = ? AND tag_id = ?`, p.ID, ids[1]).Scan(&keptTagHLC); err != nil {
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
	// Unchanged post_tag keeps its HLC; removed post_tag is tombstoned; re-adding clears deleted_at.
	var afterKeptHLC string
	if err := posts.s.db.QueryRow(`SELECT hlc FROM post_tags WHERE post_id = ? AND tag_id = ?`, p.ID, ids[1]).Scan(&afterKeptHLC); err != nil {
		t.Fatal(err)
	}
	if afterKeptHLC != keptTagHLC {
		t.Fatalf("unchanged post_tag HLC changed from %q to %q", keptTagHLC, afterKeptHLC)
	}
	var removedDel sql.NullInt64
	if err := posts.s.db.QueryRow(`SELECT deleted_at FROM post_tags WHERE post_id = ? AND tag_id = ?`, p.ID, ids[0]).Scan(&removedDel); err != nil || !removedDel.Valid {
		t.Fatalf("removed post_tag should be tombstoned: err=%v del=%+v", err, removedDel)
	}
	if _, err := posts.Update(p.ID, NewPost{Body: "hello again", Tags: []string{ids[0], ids[1], ids[2]}, Attachments: []string{added.ID, keep.ID}}); err != nil {
		t.Fatal(err)
	}
	if err := posts.s.db.QueryRow(`SELECT deleted_at FROM post_tags WHERE post_id = ? AND tag_id = ?`, p.ID, ids[0]).Scan(&removedDel); err != nil || removedDel.Valid {
		t.Fatalf("re-added post_tag should clear deleted_at: err=%v del=%+v", err, removedDel)
	}

	page, _ := posts.List(Query{})
	q := page.Posts[0]
	if len(q.Tags) != 3 || q.Tags[0] != ids[0] || q.Tags[1] != ids[1] || q.Tags[2] != ids[2] {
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
	for _, from := range []string{root.ID, r1.ID, r2.ID} {
		page, err := posts.List(Query{View: "thread:" + from})
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Posts) != 3 || page.Posts[0].ID != r2.ID || page.Posts[2].ID != root.ID {
			t.Fatalf("thread from %s = %+v", from, page.Posts)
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
		t.Fatalf("retweet of a retweet points at %q, want %q", rt2.RepostOf, other.ID)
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
	page, err := posts.List(Query{View: "thread:" + r2.ID})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Post{}
	for _, x := range page.Posts {
		got[x.ID] = x
	}
	if len(page.Posts) != 5 || got[quoteRoot.ID].ID == "" || got[quoteR1.ID].ID == "" || got[rtRoot.ID].ID != "" || got[underQuote.ID].ID != "" {
		t.Fatalf("thread with quotes = %+v", page.Posts)
	}
	if got[root.ID].Quotes != 1 || got[r1.ID].Quotes != 1 || got[r2.ID].Quotes != 0 {
		t.Fatalf("quotes: root %d, r1 %d, r2 %d", got[root.ID].Quotes, got[r1.ID].Quotes, got[r2.ID].Quotes)
	}
	if got[quoteR1.ID].Replies != 1 {
		t.Fatalf("quote replies = %d", got[quoteR1.ID].Replies)
	}
	if page.Root != root.ID {
		t.Fatalf("thread root = %q, want %q", page.Root, root.ID)
	}
	// A quote's own thread starts with the quote, and holds its replies.
	qt, _ := posts.List(Query{View: "thread:" + underQuote.ID})
	if qt.Root != quoteR1.ID || len(qt.Posts) != 2 {
		t.Fatalf("quote's thread = root %q, %+v", qt.Root, qt.Posts)
	}
	for _, id := range []string{rtRoot.ID, quoteRoot.ID, quoteR1.ID, underQuote.ID} {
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
	page, _ = posts.List(Query{View: "thread:" + r2.ID})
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
	if len(page.Posts) != 1 || page.Posts[0].ID != reply.ID || page.Posts[0].ReplyTo != deletedRef {
		t.Fatalf("after cleanup = %+v", page.Posts)
	}
}

func TestIncompatibleOldSchemaVersion(t *testing.T) {
	for _, oldVer := range []int{1, 2, 3} {
		dir := t.TempDir()
		db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "tori.db"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`PRAGMA user_version = ` + string(rune('0'+oldVer))); err != nil {
			t.Fatal(err)
		}
		db.Close()
		_, err = OpenStore(dir)
		if err == nil || !strings.Contains(err.Error(), "incompatible database schema") {
			t.Fatalf("old schema v%d expected incompatible error, got %v", oldVer, err)
		}
	}

	dir := t.TempDir()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "tori.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`PRAGMA user_version = ` + string(rune('0'+schemaVersion+1))); err != nil {
		t.Fatal(err)
	}
	db.Close()
	_, err = OpenStore(dir)
	if err == nil || !strings.Contains(err.Error(), "newer") || !strings.Contains(err.Error(), "update Tori") || strings.Contains(err.Error(), "remove tori.db") {
		t.Fatalf("newer schema v%d expected update error without remove advice, got %v", schemaVersion+1, err)
	}
}

func TestFavoritesMigrationFromV4(t *testing.T) {
	posts, _, _ := openTest(t)
	post, err := posts.Create(NewPost{Body: "pre-upgrade post", Tags: []string{starterTags[0].ID}})
	if err != nil {
		t.Fatal(err)
	}
	// Recreate the v4 schema around existing data.
	if _, err := posts.s.db.Exec(`DROP INDEX posts_favorites; ALTER TABLE posts DROP COLUMN favorite; PRAGMA user_version = 4`); err != nil {
		t.Fatal(err)
	}
	dir, deviceID := posts.s.dir, posts.s.deviceID
	if err := posts.s.Close(); err != nil {
		t.Fatal(err)
	}
	upgraded, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer upgraded.Close()
	if upgraded.deviceID != deviceID {
		t.Fatal("upgrade replaced the library's device ID")
	}
	posts = &Posts{upgraded}
	page, err := posts.List(Query{View: starterTags[0].ID})
	if err != nil || len(page.Posts) != 1 || page.Posts[0].ID != post.ID || page.Posts[0].Body != post.Body || page.Posts[0].Favorite {
		t.Fatalf("existing post after upgrade = %+v, %v", page, err)
	}
	if err := posts.SetFavorite(post.ID, true); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	page, err = (&Posts{reopened}).List(Query{View: "favorites"})
	if err != nil || len(page.Posts) != 1 || page.Posts[0].ID != post.ID || !page.Posts[0].Favorite {
		t.Fatalf("favorites after reopening = %+v, %v", page, err)
	}
}

func TestFavorites(t *testing.T) {
	posts, _, _ := openTest(t)
	post, err := posts.Create(NewPost{Body: "- [ ] keep this"})
	if err != nil {
		t.Fatal(err)
	}
	repost, err := posts.Create(NewPost{RepostOf: post.ID})
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := posts.SetFavorite(post.ID, true); err != nil {
			t.Fatal(err)
		}
	}
	checkFavorites := func(want int) {
		t.Helper()
		counts, err := posts.Counts()
		if err != nil || counts.Favorites != want {
			t.Fatalf("favorite count = %d, want %d, err = %v", counts.Favorites, want, err)
		}
		page, err := posts.List(Query{View: "favorites"})
		if err != nil || len(page.Posts) != want || want > 0 && (page.Posts[0].ID != post.ID || !page.Posts[0].Favorite) {
			t.Fatalf("favorites = %+v, want %d, err = %v", page, want, err)
		}
	}
	checkFavorites(1)
	page, err := posts.List(Query{Limit: 1})
	if err != nil || len(page.Posts) != 1 || page.Posts[0].ID != repost.ID || page.Posts[0].Ref == nil || !page.Posts[0].Ref.Favorite {
		t.Fatalf("retweet of favorite = %+v, %v", page, err)
	}
	if edited, err := posts.Update(post.ID, NewPost{Body: "- [ ] revised"}); err != nil || !edited.Favorite {
		t.Fatalf("favorite after editing = %+v, %v", edited, err)
	}
	if ticked, err := posts.SetTask(post.ID, 0, true); err != nil || !ticked.Favorite {
		t.Fatalf("favorite after ticking a task = %+v, %v", ticked, err)
	}
	if err := posts.Delete(post.ID); err != nil {
		t.Fatal(err)
	}
	checkFavorites(0)
	if err := posts.Restore(post.ID); err != nil {
		t.Fatal(err)
	}
	checkFavorites(1)
	if err := posts.SetFavorite(post.ID, false); err != nil {
		t.Fatal(err)
	}
	checkFavorites(0)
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

func TestTasksView(t *testing.T) {
	posts, _, _ := openTest(t)
	list, _ := posts.Create(NewPost{Body: "groceries\n- [ ] milk\n- [x] eggs\n1. [ ] bread"})
	posts.Create(NewPost{Body: "- [x] all done"})
	posts.Create(NewPost{Body: "```\n- [ ] not a task\n```"})
	posts.Create(NewPost{Body: "no tasks [ ] here"})
	other, _ := posts.Create(NewPost{Body: "* [ ] call the bank"})
	// A plain retweet of a post with tasks: the post shows, not the retweet.
	posts.Create(NewPost{RepostOf: list.ID})

	check := func(wantCount int, wantIDs ...string) {
		t.Helper()
		counts, err := posts.Counts()
		if err != nil || counts.Tasks != wantCount {
			t.Fatalf("open tasks = %d, want %d, err = %v", counts.Tasks, wantCount, err)
		}
		page, err := posts.List(Query{View: "tasks"})
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, p := range page.Posts {
			got = append(got, p.ID)
		}
		if strings.Join(got, ",") != strings.Join(wantIDs, ",") {
			t.Fatalf("tasks view = %v, want %v", got, wantIDs)
		}
		days, err := posts.Days("tasks")
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, d := range days {
			n += d.Count
		}
		if n != len(wantIDs) {
			t.Fatalf("tasks heatmap counts %d posts, want %d", n, len(wantIDs))
		}
	}
	check(3, other.ID, list.ID)

	if _, err := posts.SetTask(list.ID, 1, true); err != nil {
		t.Fatal(err)
	}
	check(2, other.ID, list.ID)
	if _, err := posts.SetTask(list.ID, 3, true); err != nil {
		t.Fatal(err)
	}
	check(1, other.ID)

	if err := posts.Delete(other.ID); err != nil {
		t.Fatal(err)
	}
	check(0)
	if err := posts.Restore(other.ID); err != nil {
		t.Fatal(err)
	}
	check(1, other.ID)
	if page, err := posts.List(Query{View: "tasks", Search: "nothing like it"}); err != nil || len(page.Posts) != 0 {
		t.Fatalf("searching tasks = %+v, %v", page, err)
	}
}

func TestTrash(t *testing.T) {
	posts, tags, files := openTest(t)
	list, _ := tags.List()
	att, _ := files.Add("a.txt", "text/plain", []byte("hi"))
	kept, _ := posts.Create(NewPost{Body: "kept"})
	gone, _ := posts.Create(NewPost{Body: "gone", Tags: []string{list[0].ID}, Attachments: []string{att.ID}})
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
	// Purged posts remain as tombstones with body cleared and purged_at set.
	for _, pid := range []string{gone.ID, rt.ID} {
		var body string
		var purgedAt sql.NullInt64
		var syncState int
		if err := posts.s.db.QueryRow(`SELECT body, purged_at, sync_state FROM posts WHERE id = ?`, pid).Scan(&body, &purgedAt, &syncState); err != nil {
			t.Fatal(err)
		}
		if body != "" || !purgedAt.Valid || syncState != 1 {
			t.Fatalf("purged post %s = (%q, %+v, %d)", pid, body, purgedAt, syncState)
		}
	}
	var ptDel, attDel sql.NullInt64
	if err := posts.s.db.QueryRow(`SELECT deleted_at FROM post_tags WHERE post_id = ?`, gone.ID).Scan(&ptDel); err != nil || !ptDel.Valid {
		t.Fatalf("purged post_tags should be tombstoned: err=%v del=%+v", err, ptDel)
	}
	if err := posts.s.db.QueryRow(`SELECT deleted_at FROM attachments WHERE id = ?`, att.ID).Scan(&attDel); err != nil || !attDel.Valid {
		t.Fatalf("purged attachment should be tombstoned: err=%v del=%+v", err, attDel)
	}
	if _, err := os.Stat(filepath.Join(posts.s.files, att.ID+".txt")); !os.IsNotExist(err) {
		t.Fatalf("attachment file left behind: %v", err)
	}
	page, _ = posts.List(Query{})
	if len(page.Posts) != 2 || page.Posts[0].ID != reply.ID || page.Posts[0].ReplyTo != deletedRef || page.Posts[1].ID != kept.ID {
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

func TestFilesSyncMetadataAndDiscard(t *testing.T) {
	posts, _, files := openTest(t)
	data := []byte("hello binary")
	sum := sha256.Sum256(data)
	wantHash := hex.EncodeToString(sum[:])

	draft, err := files.Add("doc.bin", "application/octet-stream", data)
	if err != nil {
		t.Fatal(err)
	}
	var gotHash, blobState, hlc string
	var syncState int
	if err := files.s.db.QueryRow(`SELECT sha256, blob_state, hlc, sync_state FROM attachments WHERE id = ?`, draft.ID).
		Scan(&gotHash, &blobState, &hlc, &syncState); err != nil {
		t.Fatal(err)
	}
	if gotHash != wantHash || blobState != "pending" || hlc != "" || syncState != 0 {
		t.Fatalf("draft att meta = (%q, %q, %q, %d)", gotHash, blobState, hlc, syncState)
	}

	// Discarding a never-attached draft hard-deletes the row and removes its file.
	if err := files.Discard(draft.ID); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := files.s.db.QueryRow(`SELECT COUNT(*) FROM attachments WHERE id = ?`, draft.ID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("discarded draft count = %d, err=%v", count, err)
	}
	if _, err := os.Stat(filepath.Join(files.s.files, draft.ID+".bin")); !os.IsNotExist(err) {
		t.Fatalf("discarded draft file still exists: %v", err)
	}

	// Attaching marks sync_state = 1; detaching then discarding tombstones the row.
	att, err := files.Add("keep.bin", "application/octet-stream", data)
	if err != nil {
		t.Fatal(err)
	}
	p, err := posts.Create(NewPost{Attachments: []string{att.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if err := files.s.db.QueryRow(`SELECT hlc, sync_state FROM attachments WHERE id = ?`, att.ID).Scan(&hlc, &syncState); err != nil {
		t.Fatal(err)
	}
	if hlc == "" || syncState != 1 {
		t.Fatalf("attached meta = (%q, %d)", hlc, syncState)
	}
	if _, err := posts.Update(p.ID, NewPost{Body: "now text only"}); err != nil {
		t.Fatal(err)
	}
	if err := files.Discard(att.ID); err != nil {
		t.Fatal(err)
	}
	var delAt sql.NullInt64
	var fileCol string
	if err := files.s.db.QueryRow(`SELECT deleted_at, file, blob_state, sync_state FROM attachments WHERE id = ?`, att.ID).
		Scan(&delAt, &fileCol, &blobState, &syncState); err != nil {
		t.Fatal(err)
	}
	if !delAt.Valid || fileCol != "" || blobState != "" || syncState != 1 {
		t.Fatalf("tombstoned att = (%+v, %q, %q, %d)", delAt, fileCol, blobState, syncState)
	}
	if _, err := os.Stat(filepath.Join(files.s.files, att.ID+".bin")); !os.IsNotExist(err) {
		t.Fatalf("tombstoned attachment file still exists: %v", err)
	}
}

func TestStoreAdoptAndRelocatePreserveDeviceID(t *testing.T) {
	root := t.TempDir()
	s := &Store{}
	opened, err := OpenStore(filepath.Join(root, "lib1"))
	if err != nil {
		t.Fatal(err)
	}
	if opened.deviceID == "" {
		opened.Close()
		t.Fatal("opened store has empty deviceID")
	}
	s.adopt(opened)
	t.Cleanup(func() { s.Close() })

	if s.deviceID != opened.deviceID {
		t.Fatalf("adopt deviceID = %q, want %q", s.deviceID, opened.deviceID)
	}

	// Move lib1 -> lib2 keeps deviceID and writes use it in HLC.
	movedDir := filepath.Join(root, "lib2")
	if err := s.relocate(movedDir, true); err != nil {
		t.Fatal(err)
	}
	if s.deviceID != opened.deviceID {
		t.Fatalf("after move relocate deviceID = %q, want %q", s.deviceID, opened.deviceID)
	}
	p, err := (&Posts{s}).Create(NewPost{Body: "after move"})
	if err != nil {
		t.Fatal(err)
	}
	var hlc string
	if err := s.db.QueryRow(`SELECT hlc FROM posts WHERE id = ?`, p.ID).Scan(&hlc); err != nil {
		t.Fatal(err)
	}
	if _, _, dev, ok := parseHLC(hlc); !ok || dev != s.deviceID {
		t.Fatalf("post HLC %q dev=%q, want %q", hlc, dev, s.deviceID)
	}

	// Switch to another library adopts that library's deviceID.
	otherDir := filepath.Join(root, "other")
	other, err := OpenStore(otherDir)
	if err != nil {
		t.Fatal(err)
	}
	otherDev := other.deviceID
	other.Close()
	if otherDev == s.deviceID {
		t.Fatal("expected distinct device IDs across libraries")
	}
	if err := s.relocate(otherDir, false); err != nil {
		t.Fatal(err)
	}
	if s.deviceID != otherDev {
		t.Fatalf("after switch relocate deviceID = %q, want %q", s.deviceID, otherDev)
	}
}
