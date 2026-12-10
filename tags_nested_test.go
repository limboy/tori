package main

import (
	"strings"
	"testing"
)

func tagByName(t *testing.T, tags *Tags) map[string]Tag {
	t.Helper()
	list, err := tags.List()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]Tag{}
	for _, g := range list {
		out[g.Name] = g
	}
	return out
}

func TestNestedTags(t *testing.T) {
	posts, tags, _ := openTest(t)

	// A nested tag makes its missing parents, spelled as existing ones are.
	books, err := tags.Create(TagInput{Name: " reading /  Books ", Icon: "📚", Color: "#3f9b5c"})
	if err != nil {
		t.Fatal(err)
	}
	if books.Name != "Reading/Books" {
		t.Fatalf("name = %q, want it under the starter tag Reading", books.Name)
	}
	novels, err := tags.Create(TagInput{Name: "Reading/Books/Novels"})
	if err != nil {
		t.Fatal(err)
	}
	film, err := tags.Create(TagInput{Name: "Watching/Film", Icon: "🎬", Color: "#c4473a"})
	if err != nil {
		t.Fatal(err)
	}
	all := tagByName(t, tags)
	watching, ok := all["Watching"]
	if !ok || watching.Icon != "🎬" || watching.Color != "#c4473a" {
		t.Fatalf("parent Watching = %+v, want made with the child's icon and colour", watching)
	}

	for _, bad := range []string{"a//b", "/a", "a/", "a/b/c/d/e/f", "a/" + strings.Repeat("x", 41)} {
		if _, err := tags.Create(TagInput{Name: bad}); err == nil {
			t.Fatalf("Create(%q) should fail", bad)
		}
	}

	// A parent's view and count take in its nested tags' posts, once each.
	reading := all["Reading"]
	mk := func(body string, ids ...string) {
		if _, err := posts.Create(NewPost{Body: body, Tags: ids}); err != nil {
			t.Fatal(err)
		}
	}
	mk("own", reading.ID)
	mk("book", books.ID)
	mk("novel", novels.ID)
	mk("both", reading.ID, novels.ID)
	mk("film", film.ID)
	all = tagByName(t, tags)
	if c := all["Reading"].Count; c != 4 {
		t.Fatalf("Reading count = %d, want 4", c)
	}
	if c := all["Reading/Books"].Count; c != 3 {
		t.Fatalf("Reading/Books count = %d, want 3", c)
	}
	page, err := posts.List(Query{View: books.ID, Search: "o"})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Posts) != 3 {
		t.Fatalf("Reading/Books view with search = %d posts, want 3", len(page.Posts))
	}

	// Renaming takes the nested tags along, and may move a tag elsewhere.
	if err := tags.Update(books.ID, TagInput{Name: "Reading/Shelf", Icon: "📚"}); err != nil {
		t.Fatal(err)
	}
	all = tagByName(t, tags)
	if _, ok := all["Reading/Shelf/Novels"]; !ok {
		t.Fatalf("nested tag not renamed: %v", all)
	}
	if err := tags.Update(books.ID, TagInput{Name: "Library/Shelf"}); err != nil {
		t.Fatal(err)
	}
	all = tagByName(t, tags)
	if _, ok := all["Library"]; !ok {
		t.Fatal("moving a tag should make its new parent")
	}
	if g := all["Library/Shelf/Novels"]; g.ID != novels.ID || g.Count != 2 {
		t.Fatalf("moved nested tag = %+v", g)
	}
	if c := all["Reading"].Count; c != 2 {
		t.Fatalf("Reading count after the move = %d, want 2", c)
	}
	if err := tags.Update(books.ID, TagInput{Name: "Library/Shelf/Novels/Old"}); err == nil {
		t.Fatal("a tag can't move inside itself")
	}
	if err := tags.Update(film.ID, TagInput{Name: "Library/Shelf"}); err == nil {
		t.Fatal("renaming onto an existing tag should fail")
	}

	// Deleting a tag deletes the tags nested under it; the posts stay.
	if err := tags.Delete(all["Library"].ID); err != nil {
		t.Fatal(err)
	}
	all = tagByName(t, tags)
	for name := range all {
		if strings.HasPrefix(name, "Library") {
			t.Fatalf("%q survived its parent's deletion", name)
		}
	}
	c, err := posts.Counts()
	if err != nil {
		t.Fatal(err)
	}
	if c.All != 5 || c.Untagged != 2 {
		t.Fatalf("counts = %+v, want 5 posts, 2 now untagged", c)
	}

	// A name that merely starts the same isn't nested.
	if _, err := tags.Create(TagInput{Name: "Watchingly"}); err != nil {
		t.Fatal(err)
	}
	mk("other", tagByName(t, tags)["Watchingly"].ID)
	if c := tagByName(t, tags)["Watching"].Count; c != 1 {
		t.Fatalf("Watching count = %d, want 1", c)
	}
}
