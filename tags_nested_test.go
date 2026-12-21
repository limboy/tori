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
	posts, tags, _ := openTestWithTags(t)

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

func TestNestedTagsDepthAndCase(t *testing.T) {
	posts, tags, _ := openTestWithTags(t)

	// Renaming a parent must reject descendants exceeding maxTagDepth and roll back created parents.
	a5, err := tags.Create(TagInput{Name: "A/B/C/D/E"})
	if err != nil {
		t.Fatal(err)
	}
	a := tagByName(t, tags)["A"]
	if err := tags.Update(a.ID, TagInput{Name: "X/Y"}); err == nil {
		t.Fatal("Update pushing descendant past max depth should fail")
	}
	all := tagByName(t, tags)
	if _, ok := all["X"]; ok {
		t.Fatal("failed Update should roll back newly created parent X")
	}
	if g, ok := all["A/B/C/D/E"]; !ok || g.ID != a5.ID {
		t.Fatalf("descendant changed after failed Update: %+v", all)
	}

	// Renaming a parent where deepest descendant lands at exact maxTagDepth succeeds.
	p3, err := tags.Create(TagInput{Name: "P/Q/R"})
	if err != nil {
		t.Fatal(err)
	}
	if err := tags.Update(tagByName(t, tags)["P"].ID, TagInput{Name: "M/N/O"}); err != nil {
		t.Fatalf("Update keeping depth at %d failed: %v", maxTagDepth, err)
	}
	all = tagByName(t, tags)
	if _, ok := all["M/N"]; !ok {
		t.Fatal("expected new parent M/N")
	}
	if g, ok := all["M/N/O/Q/R"]; !ok || g.ID != p3.ID {
		t.Fatalf("moved depth-5 descendant = %+v, ok=%v", g, ok)
	}

	// Case-only parent rename updates descendants too.
	film, err := tags.Create(TagInput{Name: "Watching/Film"})
	if err != nil {
		t.Fatal(err)
	}
	if err := tags.Update(tagByName(t, tags)["Watching"].ID, TagInput{Name: "watching"}); err != nil {
		t.Fatal(err)
	}
	all = tagByName(t, tags)
	if g, ok := all["watching/Film"]; !ok || g.ID != film.ID {
		t.Fatalf("case-only parent rename did not update child: %+v", all)
	}
	if _, ok := all["Watching/Film"]; ok {
		t.Fatal("old casing Watching/Film survived case-only parent rename")
	}

	// Non-ASCII case stays distinct, matching SQLite COLLATE NOCASE.
	cafe, err := tags.Create(TagInput{Name: "Café"})
	if err != nil {
		t.Fatal(err)
	}
	latte, err := tags.Create(TagInput{Name: "CAFÉ/Latte"})
	if err != nil {
		t.Fatal(err)
	}
	all = tagByName(t, tags)
	upperCafe, ok := all["CAFÉ"]
	if !ok || upperCafe.ID == cafe.ID {
		t.Fatalf("expected distinct CAFÉ parent tag, got %+v (cafe=%+v)", upperCafe, cafe)
	}
	p1, err := posts.Create(NewPost{Body: "espresso", Tags: []string{cafe.ID}})
	if err != nil {
		t.Fatal(err)
	}
	p2, err := posts.Create(NewPost{Body: "latte", Tags: []string{latte.ID}})
	if err != nil {
		t.Fatal(err)
	}
	all = tagByName(t, tags)
	if all["Café"].Count != 1 || all["CAFÉ"].Count != 1 {
		t.Fatalf("counts Café=%d CAFÉ=%d, want 1 each", all["Café"].Count, all["CAFÉ"].Count)
	}
	page1, err := posts.List(Query{View: cafe.ID})
	if err != nil || len(page1.Posts) != 1 || page1.Posts[0].ID != p1.ID {
		t.Fatalf("Café view = %+v, err=%v", page1.Posts, err)
	}
	page2, err := posts.List(Query{View: upperCafe.ID})
	if err != nil || len(page2.Posts) != 1 || page2.Posts[0].ID != p2.ID {
		t.Fatalf("CAFÉ view = %+v, err=%v", page2.Posts, err)
	}
	if err := tags.Update(cafe.ID, TagInput{Name: "Café/Sub"}); err == nil {
		t.Fatal("self-nesting Café -> Café/Sub should fail")
	}
	if err := tags.Update(cafe.ID, TagInput{Name: "CAFÉ/Sub"}); err != nil {
		t.Fatalf("moving Café under distinct parent CAFÉ failed: %v", err)
	}
}

func TestRestoreFlatTagParents(t *testing.T) {
	dir := newTestLib(t)
	s, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	// Simulate an older library whose slash was part of a flat name.
	if _, err := s.db.Exec(`DELETE FROM sync_meta WHERE key='nested_tags';
		INSERT INTO tags (id,name,icon,color,position,created_at,updated_at)
		VALUES ('t_old','Work / Plans/Next','🌱','#55555c','e',1,1)`); err != nil {
		t.Fatal(err)
	}
	post, err := (&Posts{s}).Create(NewPost{Body: "existing", Tags: []string{"t_old"}})
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	list := tagByName(t, &Tags{reopened})
	if list["Work/Plans/Next"].ID != "t_old" || list["Work"].Count != 1 || list["Work/Plans"].Count != 1 {
		t.Fatalf("missing parents or post links: %+v", list)
	}
	posts := &Posts{reopened}
	page, err := posts.List(Query{View: list["Work"].ID})
	if err != nil || len(page.Posts) != 1 || page.Posts[0].ID != post.ID {
		t.Fatalf("restored parent view: %+v, %v", page, err)
	}
	days, err := posts.Days(list["Work"].ID)
	if err != nil || len(days) != 1 || days[0].Count != 1 {
		t.Fatalf("restored parent days: %+v, %v", days, err)
	}
}
