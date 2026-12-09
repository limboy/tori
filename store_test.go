package main

import (
	"testing"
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
