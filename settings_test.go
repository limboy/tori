package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRelocateMovesAndSwitches(t *testing.T) {
	root := t.TempDir()
	a, b, c := filepath.Join(root, "a"), filepath.Join(root, "b"), filepath.Join(root, "c")
	s, err := OpenStore(a)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	posts, files := &Posts{s}, &Files{s}

	img, err := files.Add("dot.png", "image/png", []byte("not really a png"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := posts.Create(NewPost{Body: "moves with the library", Attachments: []string{img.ID}}); err != nil {
		t.Fatal(err)
	}

	// Move a → b: everything goes, nothing stays behind.
	if err := s.relocate(b, true); err != nil {
		t.Fatal(err)
	}
	if s.Dir() != b || !isLibrary(b) || isLibrary(a) {
		t.Fatalf("after the move: dir %s, b is library %v, a is library %v", s.Dir(), isLibrary(b), isLibrary(a))
	}
	if left, _ := os.ReadDir(filepath.Join(a, "attachments")); len(left) != 0 {
		t.Fatalf("attachments left behind: %v", left)
	}
	page, err := posts.List(Query{View: "all", Limit: 10})
	if err != nil || len(page.Posts) != 1 || len(page.Posts[0].Attachments) != 1 {
		t.Fatalf("posts after the move = %+v, %v", page.Posts, err)
	}
	if _, err := os.Stat(filepath.Join(b, "attachments", filepath.Base(page.Posts[0].Attachments[0].URL))); err != nil {
		t.Fatalf("the attachment's file did not move: %v", err)
	}

	// A folder that already has something of the same name is refused, and
	// the library stays usable where it was.
	os.MkdirAll(filepath.Join(c, "attachments"), 0o755)
	if err := s.relocate(c, true); err == nil {
		t.Fatal("moving onto an existing attachments folder should fail")
	}
	if s.Dir() != b {
		t.Fatalf("dir after a failed move = %s", s.Dir())
	}
	if _, err := posts.Counts(); err != nil {
		t.Fatalf("the library should be open again after a failed move: %v", err)
	}
	if !isLibrary(b) {
		t.Fatal("a failed move must leave the library in place")
	}

	// Switching to another library opens it without moving this one.
	other, err := OpenStore(filepath.Join(root, "other"))
	if err != nil {
		t.Fatal(err)
	}
	(&Posts{other}).Create(NewPost{Body: "one"})
	(&Posts{other}).Create(NewPost{Body: "two"})
	other.Close()
	if err := s.relocate(filepath.Join(root, "other"), false); err != nil {
		t.Fatal(err)
	}
	if n, _ := posts.Counts(); n.All != 2 {
		t.Fatalf("the other library has %d posts, want 2", n.All)
	}
	if !isLibrary(b) {
		t.Fatal("switching must leave the previous library where it was")
	}
}

func TestConfigRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	c := loadConfig(path)
	if l := c.look(); l != (Look{AppearanceSystem, FontSystem, defaultFontSize}) {
		t.Fatalf("default look = %+v", l)
	}
	if err := c.update(func(d *configData) {
		d.Appearance, d.Font, d.FontSize, d.Library = AppearanceDark, FontSerif, 19, "/x/Tori"
	}); err != nil {
		t.Fatal(err)
	}
	if got := loadConfig(path).get(); got.Appearance != AppearanceDark || got.Font != FontSerif || got.FontSize != 19 || got.Library != "/x/Tori" {
		t.Fatalf("reloaded = %+v", got)
	}
	// Values a hand-edited file may hold fall back to the defaults.
	os.WriteFile(path, []byte(`{"font":"comic","fontSize":99}`), 0o644)
	if l := loadConfig(path).look(); l.Font != FontSystem || l.FontSize != defaultFontSize {
		t.Fatalf("bad values gave %+v", l)
	}
}

func TestWithin(t *testing.T) {
	for _, tc := range []struct {
		path, dir string
		want      bool
	}{
		{"/a/b", "/a", true},
		{"/a", "/a", true},
		{"/ab", "/a", false},
		{"/", "/a", false},
		{"/a/..b", "/a", true},
	} {
		if got := within(tc.path, tc.dir); got != tc.want {
			t.Errorf("within(%q, %q) = %v", tc.path, tc.dir, got)
		}
	}
}
