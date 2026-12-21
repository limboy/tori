package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func newTestLib(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	s, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	return dir
}

func runCLIRaw(t *testing.T, stdin string, args ...string) (int, string, string) {
	t.Helper()
	t.Setenv("TORI_LIBRARY", "")
	t.Setenv("TORI_DEV", "")
	t.Setenv("TORI_FORMAT", "")
	var outBuf, errBuf bytes.Buffer
	code := runCLI(args, strings.NewReader(stdin), &outBuf, &errBuf)
	return code, outBuf.String(), errBuf.String()
}

func runCLIWith(t *testing.T, lib string, stdin string, args ...string) (int, string, string) {
	t.Helper()
	full := append([]string{"--library", lib}, args...)
	return runCLIRaw(t, stdin, full...)
}

func mustCLIJSON[T any](t *testing.T, lib string, stdin string, args ...string) T {
	t.Helper()
	code, out, errOut := runCLIWith(t, lib, stdin, args...)
	if code != exitOK {
		t.Fatalf("args %v failed with exit %d: stderr=%s stdout=%s", args, code, errOut, out)
	}
	var v T
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		t.Fatalf("unmarshal stdout for %v failed: %v\nstdout=%s", args, err, out)
	}
	return v
}

func TestShouldRunCLI(t *testing.T) {
	cases := []struct {
		name string
		args []string
		goos string
		want bool
	}{
		{"darwin app bundle no args", []string{"/Applications/Tori.app/Contents/MacOS/Tori"}, "darwin", false},
		{"darwin dev bundle no args", []string{".mygo/dev/darwin-arm64/Tori Dev.app/Contents/MacOS/Tori Dev"}, "darwin", false},
		{"darwin psn flag", []string{"/Applications/Tori.app/Contents/MacOS/Tori", "-psn_0_12345"}, "darwin", false},
		{"darwin NS flag", []string{"/Applications/Tori.app/Contents/MacOS/Tori", "-NSDocumentRevisionsDebugMode"}, "darwin", false},
		{"darwin AppleLanguages", []string{"/Applications/Tori.app/Contents/MacOS/Tori", "-AppleLanguages", "(en)"}, "darwin", false},
		{"darwin deep link", []string{"/Applications/Tori.app/Contents/MacOS/Tori", "tori://post/p_01jabcdef1234567890ghjkmn"}, "darwin", false},
		{"darwin symlink tori no args", []string{"/usr/local/bin/tori"}, "darwin", true},
		{"darwin bare tori no args", []string{"tori"}, "darwin", true},
		{"darwin app binary with subcommand", []string{"/Applications/Tori.app/Contents/MacOS/Tori", "post", "list"}, "darwin", true},
		{"darwin standalone binary no args", []string{"./tori"}, "darwin", true},
		{"darwin empty args", nil, "darwin", true},
		{"linux no args", []string{"/usr/local/bin/tori"}, "linux", false},
		{"linux deep link", []string{"/usr/local/bin/tori", "tori://post/p_01jabcdef1234567890ghjkmn"}, "linux", false},
		{"linux with command", []string{"/usr/local/bin/tori", "info"}, "linux", true},
	}
	for _, tc := range cases {
		if got := shouldRunCLI(tc.args, tc.goos); got != tc.want {
			t.Errorf("%s: shouldRunCLI(%v, %q) = %v, want %v", tc.name, tc.args, tc.goos, got, tc.want)
		}
	}
}

func TestParseTasks(t *testing.T) {
	body := strings.Join([]string{
		"Morning notes",
		"- [ ] milk",
		"* [x] eggs",
		"1. [X] bread",
		"• [ ]",
		"not - [ ] a task",
		"```md",
		"- [ ] ignored inside fence",
		"1. [x] also ignored",
		"```",
		"- [ ] after fence",
	}, "\n")

	tasks := parseTasks(body)
	if len(tasks) != 5 {
		t.Fatalf("got %d tasks, want 5: %+v", len(tasks), tasks)
	}
	want := []cliTask{
		{Line: 1, Done: false, Text: "milk"},
		{Line: 2, Done: true, Text: "eggs"},
		{Line: 3, Done: true, Text: "bread"},
		{Line: 4, Done: false, Text: ""},
		{Line: 10, Done: false, Text: "after fence"},
	}
	for i, w := range want {
		if tasks[i] != w {
			t.Errorf("task[%d] = %+v, want %+v", i, tasks[i], w)
		}
	}
}

func TestParseTimeBound(t *testing.T) {
	loc := time.FixedZone("JST", 9*3600)
	now := time.Date(2026, 12, 9, 15, 30, 0, 0, loc)

	check := func(raw string, endOfDay bool, want time.Time) {
		t.Helper()
		got, err := parseTimeBound(raw, endOfDay, now)
		if err != nil {
			t.Fatalf("parseTimeBound(%q, %v) unexpected err: %v", raw, endOfDay, err)
		}
		if got != want.UnixMilli() {
			t.Errorf("parseTimeBound(%q, %v) = %d (%v), want %d (%v)",
				raw, endOfDay, got, time.UnixMilli(got).In(loc), want.UnixMilli(), want)
		}
	}

	check("2026-12-09", false, time.Date(2026, 12, 9, 0, 0, 0, 0, loc))
	check("2026-12-09", true, time.Date(2026, 12, 10, 0, 0, 0, 0, loc))
	check("2026-12", false, time.Date(2026, 12, 1, 0, 0, 0, 0, loc))
	check("2026-12", true, time.Date(2027, 1, 1, 0, 0, 0, 0, loc))
	check("today", false, time.Date(2026, 12, 9, 0, 0, 0, 0, loc))
	check("today", true, time.Date(2026, 12, 10, 0, 0, 0, 0, loc))
	check("yesterday", false, time.Date(2026, 12, 8, 0, 0, 0, 0, loc))
	check("yesterday", true, time.Date(2026, 12, 9, 0, 0, 0, 0, loc))
	check("7d", false, now.AddDate(0, 0, -7))
	check("24h", false, now.Add(-24*time.Hour))
	check("2w", false, now.AddDate(0, 0, -14))
	check("2026-12-09T10:00:00Z", false, time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC))

	msWant := int64(1796800000000)
	if got, err := parseTimeBound(strconv.FormatInt(msWant, 10), false, now); err != nil || got != msWant {
		t.Fatalf("unix ms = %d, %v", got, err)
	}

	for _, bad := range []string{"", "not-a-date", "0d", "42", "2026-13-01"} {
		if _, err := parseTimeBound(bad, false, now); err == nil {
			t.Errorf("parseTimeBound(%q) expected error", bad)
		}
	}
}

func TestCLIInfoVersionSchemaHelp(t *testing.T) {
	lib := newTestLib(t)

	info := mustCLIJSON[cliInfo](t, lib, "", "info")
	if info.Version != cliVersion() || info.LibraryPath != lib || len(info.Tags) != len(starterTags) {
		t.Fatalf("unexpected info: %+v", info)
	}

	code, out, errOut := runCLIRaw(t, "", "version")
	if code != exitOK || errOut != "" {
		t.Fatalf("version failed: code=%d err=%s", code, errOut)
	}
	var ver cliVersionInfo
	if err := json.Unmarshal([]byte(out), &ver); err != nil || ver.Version != cliVersion() || ver.SchemaVersion != schemaVersion {
		t.Fatalf("unexpected version output: %s (%v)", out, err)
	}

	code, out, _ = runCLIRaw(t, "", "schema")
	if code != exitOK {
		t.Fatalf("schema exit=%d", code)
	}
	var sc cliSchemaOutput
	if err := json.Unmarshal([]byte(out), &sc); err != nil {
		t.Fatalf("unmarshal schema: %v", err)
	}
	if sc.Name != "tori" || sc.SchemaVersion != schemaVersion || len(sc.Commands) < 20 || len(sc.GlobalFlags) == 0 {
		t.Fatalf("unexpected schema: %+v", sc)
	}

	code, out, _ = runCLIRaw(t, "", "schema", "post")
	if code != exitOK {
		t.Fatalf("schema post exit=%d", code)
	}
	if err := json.Unmarshal([]byte(out), &sc); err != nil || len(sc.Commands) == 0 {
		t.Fatalf("schema post failed: %v, %s", err, out)
	}
	for _, c := range sc.Commands {
		if c.Path[0] != "post" {
			t.Fatalf("schema post included non-post command: %v", c.Path)
		}
	}

	code, out, _ = runCLIRaw(t, "", "schema", "post", "create")
	if code != exitOK {
		t.Fatalf("schema post create exit=%d", code)
	}
	if err := json.Unmarshal([]byte(out), &sc); err != nil || len(sc.Commands) != 1 || sc.Commands[0].Path[1] != "create" {
		t.Fatalf("schema post create failed: %v, %s", err, out)
	}

	code, _, errOut = runCLIRaw(t, "", "schema", "unknown")
	if code != exitNotFound || !strings.Contains(errOut, `"not_found"`) {
		t.Fatalf("schema unknown expected exit 3, got %d stderr=%s", code, errOut)
	}

	for _, args := range [][]string{nil, {"--help"}, {"help"}, {"post", "--help"}, {"post", "create", "--help"}, {"post"}} {
		code, out, errOut := runCLIRaw(t, "", args...)
		if code != exitOK || out == "" || errOut != "" {
			t.Fatalf("help %v failed: code=%d out=%q err=%q", args, code, out, errOut)
		}
	}
}

func TestCLITags(t *testing.T) {
	lib := newTestLib(t)

	tags := mustCLIJSON[[]Tag](t, lib, "", "tag", "list")
	if len(tags) != len(starterTags) {
		t.Fatalf("got %d starter tags", len(tags))
	}

	created := mustCLIJSON[Tag](t, lib, "", "tag", "create", "Projects", "--icon", "🚀", "--color", "#3f9b5c")
	if created.Name != "Projects" || created.Icon != "🚀" || created.Color != "#3f9b5c" {
		t.Fatalf("created tag = %+v", created)
	}

	// Duplicate fails with exit 4 (conflict).
	code, _, errOut := runCLIWith(t, lib, "", "tag", "create", "projects")
	if code != exitConflict || !strings.Contains(errOut, `"conflict"`) {
		t.Fatalf("duplicate tag got exit %d stderr=%s", code, errOut)
	}

	// --if-not-exists returns existing tag cleanly.
	dup := mustCLIJSON[Tag](t, lib, "", "tag", "create", "projects", "--if-not-exists")
	if dup.ID != created.ID {
		t.Fatalf("if-not-exists returned %+v, want %+v", dup, created)
	}

	// Invalid hex color fails with exit 2.
	code, _, _ = runCLIWith(t, lib, "", "tag", "create", "BadColor", "--color", "red")
	if code != exitUsage {
		t.Fatalf("bad color expected exit 2, got %d", code)
	}

	// Patch update preserves icon and color when only --name is changed.
	updated := mustCLIJSON[Tag](t, lib, "", "tag", "update", "Projects", "--name", "Active Projects")
	if updated.Name != "Active Projects" || updated.Icon != "🚀" || updated.Color != "#3f9b5c" {
		t.Fatalf("updated tag = %+v", updated)
	}

	// Partial reorder moves specified tags to the front and keeps remaining tags.
	reordered := mustCLIJSON[[]Tag](t, lib, "", "tag", "reorder", "Active Projects", "Decisions")
	if len(reordered) != 5 || reordered[0].Name != "Active Projects" || reordered[1].Name != "Decisions" {
		t.Fatalf("reordered = %+v", reordered)
	}

	// Delete requires --yes.
	code, _, errOut = runCLIWith(t, lib, "", "tag", "delete", "Active Projects")
	if code != exitUsage || !strings.Contains(errOut, `"confirmation_required"`) {
		t.Fatalf("tag delete without --yes got exit %d stderr=%s", code, errOut)
	}

	delRes := mustCLIJSON[map[string]any](t, lib, "", "tag", "delete", "Active Projects", "--yes")
	if delRes["deleted"] != true {
		t.Fatalf("tag delete res = %+v", delRes)
	}
	after := mustCLIJSON[[]Tag](t, lib, "", "tag", "list")
	if len(after) != len(starterTags) {
		t.Fatalf("after delete got %d tags", len(after))
	}
}

func TestCLIPostsCRUDAndSearch(t *testing.T) {
	lib := newTestLib(t)

	// Positional body + --tag by name
	p1 := mustCLIJSON[cliPost](t, lib, "", "post", "create", "first idea note", "--tag", "Ideas")
	if p1.Body != "first idea note" || p1.URL != "tori://post/"+p1.ID || len(p1.Tags) != 1 || p1.Tags[0].Name != "Ideas" {
		t.Fatalf("p1 = %+v", p1)
	}

	// Leading dash via --body and --, plus #Tag and --create-tags
	p2 := mustCLIJSON[cliPost](t, lib, "", "post", "create", "--body", "- [ ] milk", "--tag", "#Reading", "--tag", "Errands", "--create-tags")
	if p2.Body != "- [ ] milk" || len(p2.Tags) != 2 || len(p2.Tasks) != 1 || p2.Tasks[0].Text != "milk" {
		t.Fatalf("p2 = %+v", p2)
	}

	p3 := mustCLIJSON[cliPost](t, lib, "", "post", "create", "--", "- [ ] bread")
	if p3.Body != "- [ ] bread" || len(p3.Tags) != 0 {
		t.Fatalf("p3 = %+v", p3)
	}

	// --body-file and --stdin and '-'
	bodyFile := filepath.Join(t.TempDir(), "note.md")
	if err := os.WriteFile(bodyFile, []byte("from body file"), 0o644); err != nil {
		t.Fatal(err)
	}
	p4 := mustCLIJSON[cliPost](t, lib, "", "post", "create", "--body-file", bodyFile)
	if p4.Body != "from body file" {
		t.Fatalf("p4 = %+v", p4)
	}
	p5 := mustCLIJSON[cliPost](t, lib, "from stdin flag", "post", "create", "--stdin")
	if p5.Body != "from stdin flag" {
		t.Fatalf("p5 = %+v", p5)
	}
	p6 := mustCLIJSON[cliPost](t, lib, "from dash stdin", "post", "create", "-")
	if p6.Body != "from dash stdin" {
		t.Fatalf("p6 = %+v", p6)
	}

	// Unknown tag without --create-tags -> exit 3
	code, _, _ := runCLIWith(t, lib, "", "post", "create", "bad tag", "--tag", "MissingTag")
	if code != exitNotFound {
		t.Fatalf("unknown tag expected exit 3, got %d", code)
	}

	// post get by id and tori://post/<id>
	got := mustCLIJSON[cliPost](t, lib, "", "post", "get", p1.ID)
	gotLink := mustCLIJSON[cliPost](t, lib, "", "post", "get", p1.URL)
	if got.ID != p1.ID || gotLink.ID != p1.ID {
		t.Fatalf("post get mismatch: %+v / %+v", got, gotLink)
	}
	code, _, _ = runCLIWith(t, lib, "", "post", "get", "p_00000000000000000000000000")
	if code != exitNotFound {
		t.Fatalf("missing post expected exit 3, got %d", code)
	}
	code, _, _ = runCLIWith(t, lib, "", "post", "get", "999999")
	if code != exitUsage {
		t.Fatalf("numeric post id expected exit 2, got %d", code)
	}

	// post list pagination with --limit & --cursor
	page1 := mustCLIJSON[cliFeedPage](t, lib, "", "post", "list", "--limit", "2")
	if len(page1.Posts) != 2 || !page1.HasMore || page1.NextCursor == "" || page1.Posts[0].ID != p6.ID {
		t.Fatalf("page1 = %+v", page1)
	}
	page2 := mustCLIJSON[cliFeedPage](t, lib, "", "post", "list", "--limit", "2", "--cursor", page1.NextCursor)
	if len(page2.Posts) != 2 || !page2.HasMore || page2.Posts[0].ID != p4.ID {
		t.Fatalf("page2 = %+v", page2)
	}

	// Filter by tag, untagged, search, date
	byTag := mustCLIJSON[cliFeedPage](t, lib, "", "post", "list", "--tag", "Errands")
	if len(byTag.Posts) != 1 || byTag.Posts[0].ID != p2.ID {
		t.Fatalf("byTag = %+v", byTag)
	}
	untagged := mustCLIJSON[cliFeedPage](t, lib, "", "post", "list", "--view", "untagged")
	if len(untagged.Posts) != 4 {
		t.Fatalf("untagged = %d, want 4", len(untagged.Posts))
	}
	searched := mustCLIJSON[cliFeedPage](t, lib, "", "search", "stdin flag")
	if len(searched.Posts) != 1 || searched.Posts[0].ID != p5.ID {
		t.Fatalf("searched = %+v", searched)
	}
	today := mustCLIJSON[cliFeedPage](t, lib, "", "post", "list", "--on", "today")
	if len(today.Posts) != 6 {
		t.Fatalf("today = %d, want 6", len(today.Posts))
	}
	yest := mustCLIJSON[cliFeedPage](t, lib, "", "post", "list", "--on", "yesterday")
	if len(yest.Posts) != 0 {
		t.Fatalf("yesterday = %d, want 0", len(yest.Posts))
	}

	// post update: patch preserves tags, --add-tag, --remove-tag, --clear-tags, --tag
	u1 := mustCLIJSON[cliPost](t, lib, "", "post", "update", p2.ID, "--body", "- [ ] oat milk")
	if u1.Body != "- [ ] oat milk" || len(u1.Tags) != 2 {
		t.Fatalf("u1 = %+v", u1)
	}
	u2 := mustCLIJSON[cliPost](t, lib, "", "post", "update", p2.ID, "--add-tag", "Ideas", "--remove-tag", "Errands")
	if len(u2.Tags) != 2 || u2.Tags[0].Name != "Ideas" && u2.Tags[1].Name != "Ideas" {
		t.Fatalf("u2 tags = %+v", u2.Tags)
	}
	u3 := mustCLIJSON[cliPost](t, lib, "", "post", "update", p2.ID, "--clear-tags")
	if len(u3.Tags) != 0 {
		t.Fatalf("u3 tags = %+v", u3.Tags)
	}
	u4 := mustCLIJSON[cliPost](t, lib, "", "post", "update", p2.ID, "--tag", "Decisions")
	if len(u4.Tags) != 1 || u4.Tags[0].Name != "Decisions" {
		t.Fatalf("u4 tags = %+v", u4.Tags)
	}

	// Conflicting flags & no-op update -> exit 2
	code, _, _ = runCLIWith(t, lib, "", "post", "update", p2.ID)
	if code != exitUsage {
		t.Fatalf("no-op update expected exit 2, got %d", code)
	}
	code, _, _ = runCLIWith(t, lib, "", "post", "update", p2.ID, "--tag", "Ideas", "--add-tag", "Reading")
	if code != exitUsage {
		t.Fatalf("conflicting tag flags expected exit 2, got %d", code)
	}
}

func TestCLIRepliesThreads(t *testing.T) {
	lib := newTestLib(t)

	root := mustCLIJSON[cliPost](t, lib, "", "post", "create", "thread root")
	reply := mustCLIJSON[cliPost](t, lib, "", "post", "create", "first reply", "--reply-to", root.ID)
	if reply.ReplyTo != root.ID || reply.Ref == nil || reply.Ref.ID != root.ID {
		t.Fatalf("reply = %+v", reply)
	}
	other := mustCLIJSON[cliPost](t, lib, "", "post", "create", "elsewhere")
	if code, _, _ := runCLIWith(t, lib, "", "post", "create", "x", "--repost-of", other.ID); code != exitUsage {
		t.Fatalf("--repost-of should be unknown now, exit %d", code)
	}

	th := mustCLIJSON[cliThread](t, lib, "", "post", "thread", reply.ID)
	if th.Root != root.ID || len(th.Posts) != 2 || th.Posts[0].ID != root.ID || th.Posts[1].ID != reply.ID {
		t.Fatalf("thread = %+v", th)
	}

	// A link names its target without adding the linking post to the thread.
	linker := mustCLIJSON[cliPost](t, lib, "", "post", "create", "see "+reply.URL)
	if len(linker.LinksTo) != 1 || linker.LinksTo[0] != reply.ID {
		t.Fatalf("linker linksTo = %v", linker.LinksTo)
	}
	th = mustCLIJSON[cliThread](t, lib, "", "post", "thread", root.ID)
	if len(th.Posts) != 2 || th.Posts[0].ID != root.ID || th.Posts[1].ID != reply.ID || th.HasMore {
		t.Fatalf("thread after linking to a reply = %+v", th)
	}

	nested := mustCLIJSON[cliPost](t, lib, "", "post", "create", "follow-up", "--reply-to", reply.ID)
	// Thread cursor pagination returns newest slice first (in chronological order),
	// then follows nextCursor back to the root.
	th1 := mustCLIJSON[cliThread](t, lib, "", "post", "thread", reply.ID, "--limit", "2")
	if !th1.HasMore || th1.NextCursor == "" || len(th1.Posts) != 2 || th1.Posts[0].ID != reply.ID || th1.Posts[1].ID != nested.ID {
		t.Fatalf("thread page 1 = %+v", th1)
	}
	th2 := mustCLIJSON[cliThread](t, lib, "", "post", "thread", reply.ID, "--limit", "2", "--cursor", th1.NextCursor)
	if th2.HasMore || len(th2.Posts) != 1 || th2.Posts[0].ID != root.ID {
		t.Fatalf("thread page 2 = %+v", th2)
	}

	code, _, _ := runCLIWith(t, lib, "", "post", "thread", "p_00000000000000000000000000")
	if code != exitNotFound {
		t.Fatalf("missing thread expected exit 3, got %d", code)
	}
}

func TestCLITasks(t *testing.T) {
	lib := newTestLib(t)

	p := mustCLIJSON[cliPost](t, lib, "", "post", "create", "List:\n- [ ] alpha\n- [x] beta\n```\n- [ ] in code\n```", "--tag", "Ideas")
	openTasks := mustCLIJSON[cliTaskList](t, lib, "", "task", "list")
	if len(openTasks.Tasks) != 1 || openTasks.Tasks[0].PostID != p.ID || openTasks.Tasks[0].Line != 1 || openTasks.Tasks[0].Text != "alpha" {
		t.Fatalf("openTasks = %+v", openTasks)
	}
	inView := mustCLIJSON[cliFeedPage](t, lib, "", "post", "list", "--view", "tasks")
	if len(inView.Posts) != 1 || inView.Posts[0].ID != p.ID {
		t.Fatalf("post list --view tasks = %+v", inView)
	}
	allTasks := mustCLIJSON[cliTaskList](t, lib, "", "task", "list", "--status", "all", "--tag", "Ideas")
	if len(allTasks.Tasks) != 2 {
		t.Fatalf("allTasks = %+v", allTasks)
	}

	// Mark line 1 done via post task, toggle via task set, undone via post task
	t1 := mustCLIJSON[cliPost](t, lib, "", "post", "task", p.ID, "--line", "1", "--done")
	if !t1.Tasks[0].Done {
		t.Fatalf("expected task 0 done: %+v", t1.Tasks)
	}
	t2 := mustCLIJSON[cliPost](t, lib, "", "task", "set", p.ID, "--line", "1", "--toggle")
	if t2.Tasks[0].Done {
		t.Fatalf("expected task 0 undone after toggle: %+v", t2.Tasks)
	}
	t3 := mustCLIJSON[cliPost](t, lib, "", "post", "task", p.ID, "--line", "2", "--undone")
	if t3.Tasks[1].Done {
		t.Fatalf("expected task 1 undone: %+v", t3.Tasks)
	}

	// Lines inside fenced code blocks must be refused for --done, --undone, and --toggle.
	for _, mode := range []string{"--done", "--undone", "--toggle"} {
		code, _, _ := runCLIWith(t, lib, "", "post", "task", p.ID, "--line", "4", mode)
		if code != exitUsage {
			t.Fatalf("fenced task %s expected exit 2, got %d", mode, code)
		}
	}
}

func TestCLIAttachments(t *testing.T) {
	lib := newTestLib(t)
	tmp := t.TempDir()
	imgPath := filepath.Join(tmp, "sample.png")
	if err := os.WriteFile(imgPath, []byte("fake png bytes"), 0o644); err != nil {
		t.Fatal(err)
	}

	p := mustCLIJSON[cliPost](t, lib, "", "post", "create", "with attachments", "--attach", imgPath, "--attach-text", "long snippet")
	if len(p.Attachments) != 2 {
		t.Fatalf("attachments = %+v", p.Attachments)
	}
	if p.Attachments[0].Kind != KindImage || p.Attachments[0].Path == "" {
		t.Fatalf("expected file path on attachment: %+v", p.Attachments[0])
	}
	if _, err := os.Stat(p.Attachments[0].Path); err != nil {
		t.Fatalf("attachment path does not exist on disk: %v", err)
	}

	// Failed post create must roll back uploaded attachments so none leak.
	code, _, _ := runCLIWith(t, lib, "", "post", "create", "fails", "--attach", imgPath, "--tag", "DoesNotExist")
	if code != exitNotFound {
		t.Fatalf("expected exit 3, got %d", code)
	}
	files, _ := os.ReadDir(filepath.Join(lib, "attachments"))
	if len(files) != 1 {
		t.Fatalf("expected only 1 file in attachments after rollback, got %d", len(files))
	}

	// Stand-alone attachment add / get / discard & conflict when attached
	code, _, errOut := runCLIWith(t, lib, "", "attachment", "discard", p.Attachments[0].ID)
	if code != exitConflict || !strings.Contains(errOut, `"conflict"`) {
		t.Fatalf("discarding attached item expected exit 4, got %d stderr=%s", code, errOut)
	}

	standalone := mustCLIJSON[cliAttachment](t, lib, "", "attachment", "add", imgPath, "--name", "custom.png")
	if standalone.Name != "custom.png" || standalone.Path == "" {
		t.Fatalf("standalone = %+v", standalone)
	}
	fetched := mustCLIJSON[cliAttachment](t, lib, "", "attachment", "get", standalone.ID)
	if fetched.ID != standalone.ID || fetched.Path != standalone.Path {
		t.Fatalf("fetched = %+v", fetched)
	}

	// Attach via post update --add-attach-id, then remove via --remove-attach
	u1 := mustCLIJSON[cliPost](t, lib, "", "post", "update", p.ID, "--add-attach-id", standalone.ID)
	if len(u1.Attachments) != 3 {
		t.Fatalf("expected 3 attachments, got %d", len(u1.Attachments))
	}
	u2 := mustCLIJSON[cliPost](t, lib, "", "post", "update", p.ID, "--remove-attach", standalone.ID)
	if len(u2.Attachments) != 2 {
		t.Fatalf("expected 2 attachments after removal, got %d", len(u2.Attachments))
	}
	disc := mustCLIJSON[map[string]any](t, lib, "", "attachment", "discard", standalone.ID)
	if disc["discarded"] != true {
		t.Fatalf("discard = %+v", disc)
	}

	// attachment add-text with --text (tests command flag precedence over global --text)
	txtAtt := mustCLIJSON[cliAttachment](t, lib, "", "attachment", "add-text", "--text", "hello snippet")
	if txtAtt.Kind != KindText || txtAtt.Text != "hello snippet" {
		t.Fatalf("txtAtt = %+v", txtAtt)
	}
}

func TestCLITrashAndPurge(t *testing.T) {
	lib := newTestLib(t)

	p1 := mustCLIJSON[cliPost](t, lib, "", "post", "create", "delete me")
	p2 := mustCLIJSON[cliPost](t, lib, "", "post", "create", "empty me")

	del1 := mustCLIJSON[map[string]any](t, lib, "", "post", "delete", p1.ID)
	if del1["trashed"] != true {
		t.Fatalf("del1 = %+v", del1)
	}
	delAgain := mustCLIJSON[map[string]any](t, lib, "", "post", "delete", p1.ID)
	if delAgain["alreadyDeleted"] != true {
		t.Fatalf("delAgain = %+v", delAgain)
	}

	gotTrashed := mustCLIJSON[cliPost](t, lib, "", "post", "get", p1.ID)
	if !gotTrashed.Deleted || gotTrashed.DeletedAt == "" {
		t.Fatalf("expected trashed metadata on post get: %+v", gotTrashed)
	}

	trash := mustCLIJSON[cliFeedPage](t, lib, "", "trash", "list")
	if len(trash.Posts) != 1 || trash.Posts[0].ID != p1.ID {
		t.Fatalf("trash = %+v", trash)
	}

	// Purge requires --yes and requires post to be in trash
	code, _, errOut := runCLIWith(t, lib, "", "post", "purge", p1.ID)
	if code != exitUsage || !strings.Contains(errOut, `"confirmation_required"`) {
		t.Fatalf("purge without --yes got exit %d stderr=%s", code, errOut)
	}
	code, _, _ = runCLIWith(t, lib, "", "post", "purge", p2.ID, "--yes")
	if code != exitUsage {
		t.Fatalf("purge active post expected exit 2, got %d", code)
	}

	// Restore p1, delete p2, trash purge, trash empty
	restored := mustCLIJSON[cliPost](t, lib, "", "trash", "restore", p1.ID)
	if restored.Deleted {
		t.Fatalf("expected restored post to be active: %+v", restored)
	}
	mustCLIJSON[map[string]any](t, lib, "", "post", "delete", p1.ID)
	mustCLIJSON[map[string]any](t, lib, "", "post", "delete", p2.ID)

	purged := mustCLIJSON[map[string]any](t, lib, "", "trash", "purge", p1.ID, "--yes")
	if purged["purged"] != true {
		t.Fatalf("purged = %+v", purged)
	}

	code, _, _ = runCLIWith(t, lib, "", "trash", "empty")
	if code != exitUsage {
		t.Fatalf("trash empty without --yes expected exit 2, got %d", code)
	}
	emptied := mustCLIJSON[map[string]any](t, lib, "", "trash", "empty", "--yes")
	if emptied["purgedCount"] != float64(1) {
		t.Fatalf("emptied = %+v", emptied)
	}
}

func TestCLIFavorites(t *testing.T) {
	lib := newTestLib(t)
	post := mustCLIJSON[cliPost](t, lib, "", "post", "create", "keep this")

	for _, id := range []string{post.URL, post.ID} {
		result := mustCLIJSON[map[string]any](t, lib, "", "post", "favorite", id)
		if result["id"] != post.ID || result["favorite"] != true {
			t.Fatalf("favorite %q = %+v", id, result)
		}
	}
	page := mustCLIJSON[cliFeedPage](t, lib, "", "post", "list", "--view", "favorites")
	if len(page.Posts) != 1 || page.Posts[0].ID != post.ID || !page.Posts[0].Favorite {
		t.Fatalf("favorite posts = %+v", page.Posts)
	}

	for _, id := range []string{post.ID, post.URL} {
		result := mustCLIJSON[map[string]any](t, lib, "", "post", "unfavorite", id)
		if result["id"] != post.ID || result["favorite"] != false {
			t.Fatalf("unfavorite %q = %+v", id, result)
		}
	}
	page = mustCLIJSON[cliFeedPage](t, lib, "", "post", "list", "--view", "favorites")
	if len(page.Posts) != 0 {
		t.Fatalf("favorite posts after removal = %+v", page.Posts)
	}

	code, _, errOut := runCLIWith(t, lib, "", "post", "favorite", "p_missing")
	if code != exitNotFound || !strings.Contains(errOut, `"not_found"`) {
		t.Fatalf("favorite missing post exit=%d stderr=%s", code, errOut)
	}
	mustCLIJSON[map[string]any](t, lib, "", "post", "delete", post.ID)
	code, _, errOut = runCLIWith(t, lib, "", "post", "unfavorite", post.URL)
	if code != exitNotFound || !strings.Contains(errOut, `"not_found"`) {
		t.Fatalf("unfavorite trashed post exit=%d stderr=%s", code, errOut)
	}
}

func TestCLIPins(t *testing.T) {
	lib := newTestLib(t)
	p1 := mustCLIJSON[cliPost](t, lib, "", "post", "create", "first")
	p2 := mustCLIJSON[cliPost](t, lib, "", "post", "create", "second")
	p3 := mustCLIJSON[cliPost](t, lib, "", "post", "create", "third")
	art := mustCLIJSON[cliPost](t, lib, "", "post", "create", "--title", "Pinned article", "--body", "essay")
	reply := mustCLIJSON[cliPost](t, lib, "", "post", "create", "reply", "--reply-to", p1.ID)

	for _, id := range []string{p1.URL, p2.ID, art.ID} {
		result := mustCLIJSON[map[string]any](t, lib, "", "post", "pin", id)
		wantID := id
		if id == p1.URL {
			wantID = p1.ID
		}
		if result["id"] != wantID || result["pinned"] != true {
			t.Fatalf("pin %q = %+v", id, result)
		}
	}
	page := mustCLIJSON[cliFeedPage](t, lib, "", "post", "list", "--view", "posts")
	if len(page.Posts) != 3 || page.Posts[0].ID != p2.ID || !page.Posts[0].Pinned || page.Posts[1].ID != p1.ID || page.Posts[2].ID != p3.ID {
		t.Fatalf("pinned posts = %+v", page.Posts)
	}
	articles := mustCLIJSON[cliFeedPage](t, lib, "", "post", "list", "--view", "articles")
	if len(articles.Posts) != 1 || articles.Posts[0].ID != art.ID || !articles.Posts[0].Pinned {
		t.Fatalf("pinned articles = %+v", articles.Posts)
	}

	// Paging crosses from pinned to unpinned posts with its cursor.
	page1 := mustCLIJSON[cliFeedPage](t, lib, "", "post", "list", "--view", "posts", "--limit", "1")
	page2 := mustCLIJSON[cliFeedPage](t, lib, "", "post", "list", "--view", "posts", "--limit", "1", "--cursor", page1.NextCursor)
	page3 := mustCLIJSON[cliFeedPage](t, lib, "", "post", "list", "--view", "posts", "--limit", "1", "--cursor", page2.NextCursor)
	if len(page1.Posts) != 1 || page1.Posts[0].ID != p2.ID || page2.Posts[0].ID != p1.ID || page3.Posts[0].ID != p3.ID || page3.HasMore {
		t.Fatalf("pinned paging = %+v / %+v / %+v", page1, page2, page3)
	}

	for _, id := range []string{p2.ID, p2.URL} {
		result := mustCLIJSON[map[string]any](t, lib, "", "post", "unpin", id)
		if result["id"] != p2.ID || result["pinned"] != false {
			t.Fatalf("unpin %q = %+v", id, result)
		}
	}

	code, out, errOut := runCLIWith(t, lib, "", "--text", "post", "get", p1.ID)
	if code != exitOK || errOut != "" || !strings.Contains(out, "· pinned") {
		t.Fatalf("pinned text output (exit %d, stderr %s):\n%s", code, errOut, out)
	}

	code, _, errOut = runCLIWith(t, lib, "", "post", "pin", "p_missing")
	if code != exitNotFound || !strings.Contains(errOut, `"not_found"`) {
		t.Fatalf("pin missing post exit=%d stderr=%s", code, errOut)
	}
	code, _, errOut = runCLIWith(t, lib, "", "post", "pin", reply.ID)
	if code != exitUsage || !strings.Contains(errOut, "only posts and articles") {
		t.Fatalf("pin reply exit=%d stderr=%s", code, errOut)
	}
	mustCLIJSON[map[string]any](t, lib, "", "post", "delete", p1.ID)
	code, _, errOut = runCLIWith(t, lib, "", "post", "unpin", p1.URL)
	if code != exitNotFound || !strings.Contains(errOut, `"not_found"`) {
		t.Fatalf("unpin trashed post exit=%d stderr=%s", code, errOut)
	}

	exp := mustCLIJSON[cliExportStdout](t, lib, "", "export", "--stdout")
	var exportedArt *cliPost
	for i := range exp.Posts {
		if exp.Posts[i].ID == art.ID {
			exportedArt = &exp.Posts[i]
		}
	}
	if exportedArt == nil || !exportedArt.Pinned {
		t.Fatalf("export pinned = %+v", exportedArt)
	}
}

func TestCLIDaysAndExport(t *testing.T) {
	lib := newTestLib(t)
	attFile := filepath.Join(t.TempDir(), "doc.txt")
	if err := os.WriteFile(attFile, []byte("attachment body"), 0o644); err != nil {
		t.Fatal(err)
	}
	post := mustCLIJSON[cliPost](t, lib, "", "post", "create", "hello export", "--tag", "Ideas", "--attach", attFile)
	mustCLIJSON[map[string]any](t, lib, "", "post", "favorite", post.ID)
	page := mustCLIJSON[cliFeedPage](t, lib, "", "search", "export", "--view", "favorites")
	if len(page.Posts) != 1 || page.Posts[0].ID != post.ID || !page.Posts[0].Favorite {
		t.Fatalf("favorite search results = %+v", page)
	}

	days := mustCLIJSON[[]DayCount](t, lib, "", "days", "--view", "favorites")
	if len(days) != 1 || days[0].Count != 1 {
		t.Fatalf("days = %+v", days)
	}

	outPath := filepath.Join(t.TempDir(), "backup.json")
	expRes := mustCLIJSON[cliExportResult](t, lib, "", "export", "--out", outPath)
	if expRes.Posts != 1 || expRes.Path != outPath {
		t.Fatalf("expRes = %+v", expRes)
	}
	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	var exported exportFile
	if err := json.Unmarshal(data, &exported); err != nil || len(exported.Posts) != 1 || !exported.Posts[0].Favorite {
		t.Fatalf("exported posts = %+v, %v", exported.Posts, err)
	}
	attDirEntries, err := os.ReadDir(expRes.AttachmentsDir)
	if err != nil || len(attDirEntries) != 1 {
		t.Fatalf("attachments dir entries = %v, err=%v", attDirEntries, err)
	}

	expStdout := mustCLIJSON[cliExportStdout](t, lib, "", "export", "--stdout")
	if expStdout.App != "Tori" || len(expStdout.Posts) != 1 || !expStdout.Posts[0].Favorite || len(expStdout.Posts[0].Attachments) != 1 {
		t.Fatalf("expStdout = %+v", expStdout)
	}
}

func TestCLITextAndPrettyFormatting(t *testing.T) {
	lib := newTestLib(t)
	created := mustCLIJSON[cliPost](t, lib, "", "post", "create", "- [ ] check text output", "--tag", "Ideas")

	code, out, errOut := runCLIWith(t, lib, "", "--text", "info")
	if code != exitOK || errOut != "" || !strings.Contains(out, "Library:") || !strings.Contains(out, "Posts: 1 active") {
		t.Fatalf("--text info unexpected: code=%d out=%q err=%q", code, out, errOut)
	}

	code, out, errOut = runCLIWith(t, lib, "", "post", "list", "--text")
	if code != exitOK || errOut != "" || !strings.Contains(out, created.ID) || !strings.Contains(out, "#Ideas") {
		t.Fatalf("--text post list unexpected: code=%d out=%q err=%q", code, out, errOut)
	}

	code, out, errOut = runCLIWith(t, lib, "", "task", "list", "--text")
	if code != exitOK || errOut != "" || !strings.Contains(out, "[ ] "+created.ID+":0 check text output") {
		t.Fatalf("--text task list unexpected: code=%d out=%q err=%q", code, out, errOut)
	}

	code, out, errOut = runCLIWith(t, lib, "", "--pretty", "version")
	if code != exitOK || errOut != "" || !strings.Contains(out, "\n  \"version\":") {
		t.Fatalf("--pretty version unexpected: code=%d out=%q err=%q", code, out, errOut)
	}

	// Structured JSON error on stderr by default, plain text with --text.
	code, _, errOut = runCLIWith(t, lib, "", "post", "get", "p_00000000000000000000000000")
	if code != exitNotFound || !strings.Contains(errOut, `"error":{"code":"not_found"`) {
		t.Fatalf("json stderr error unexpected: code=%d err=%q", code, errOut)
	}
	code, _, errOut = runCLIWith(t, lib, "", "--text", "post", "get", "p_00000000000000000000000000")
	if code != exitNotFound || !strings.HasPrefix(errOut, "error: ") {
		t.Fatalf("text stderr error unexpected: code=%d err=%q", code, errOut)
	}
	code, _, _ = runCLIWith(t, lib, "", "post", "get", "9999")
	if code != exitUsage {
		t.Fatalf("numeric id expected exit 2, got %d", code)
	}
}

func TestCLIMissingConfiguredLibrary(t *testing.T) {
	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(fakeHome, ".config"))

	cfgDir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	appDir := filepath.Join(cfgDir, "Tori")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	missingLib := filepath.Join(fakeHome, "DisconnectedDrive", "Tori")
	cfg := loadConfig(filepath.Join(appDir, "settings.json"))
	if err := cfg.update(func(c *configData) { c.Library = missingLib }); err != nil {
		t.Fatal(err)
	}

	code, _, errOut := runCLIRaw(t, "", "info")
	if code != exitNotFound || !strings.Contains(errOut, `"not_found"`) {
		t.Fatalf("missing library expected exit 3, got %d stderr=%s", code, errOut)
	}
	if _, err := os.Stat(missingLib); !os.IsNotExist(err) {
		t.Fatalf("missing library directory must not be created automatically")
	}
}

func TestStoreDataVersionDetectsExternalWrite(t *testing.T) {
	dir := t.TempDir()
	guiStore, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { guiStore.Close() })

	v0, err := guiStore.dataVersion()
	if err != nil {
		t.Fatal(err)
	}

	// Own write on guiStore must NOT change guiStore's PRAGMA data_version.
	if _, err := (&Posts{guiStore}).Create(NewPost{Body: "from gui"}); err != nil {
		t.Fatal(err)
	}
	v1, err := guiStore.dataVersion()
	if err != nil {
		t.Fatal(err)
	}
	if v1 != v0 {
		t.Fatalf("own write changed data_version from %d to %d", v0, v1)
	}

	// External CLI write on a separate connection MUST change guiStore's data_version.
	cliStore, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (&Posts{cliStore}).Create(NewPost{Body: "from cli"}); err != nil {
		cliStore.Close()
		t.Fatal(err)
	}
	cliStore.Close()

	v2, err := guiStore.dataVersion()
	if err != nil {
		t.Fatal(err)
	}
	if v2 == v1 {
		t.Fatalf("external write did not increment data_version (stayed %d)", v2)
	}
}

func TestCLILibraryRequiresExistingAndInit(t *testing.T) {
	missingDir := filepath.Join(t.TempDir(), "typo-library")

	code, _, errOut := runCLIWith(t, missingDir, "", "info")
	if code != exitNotFound || !strings.Contains(errOut, `"not_found"`) {
		t.Fatalf("expected exit 3 for missing --library, got %d stderr=%s", code, errOut)
	}
	if _, err := os.Stat(missingDir); !os.IsNotExist(err) {
		t.Fatalf("--library must not create missing directory %s", missingDir)
	}

	emptyDir := t.TempDir()
	code, _, errOut = runCLIWith(t, emptyDir, "", "info")
	if code != exitNotFound || !strings.Contains(errOut, `"not_found"`) {
		t.Fatalf("expected exit 3 for empty --library dir without tori.db, got %d stderr=%s", code, errOut)
	}
	if _, err := os.Stat(filepath.Join(emptyDir, "tori.db")); !os.IsNotExist(err) {
		t.Fatalf("--library must not create tori.db in empty directory")
	}

	// `tori init --library <dir>` creates it and reports created=true.
	code, out, errOut := runCLIRaw(t, "", "init", "--library", missingDir)
	if code != exitOK || errOut != "" {
		t.Fatalf("init failed: code=%d err=%s", code, errOut)
	}
	var initRes map[string]any
	if err := json.Unmarshal([]byte(out), &initRes); err != nil || initRes["created"] != true {
		t.Fatalf("unexpected init output: %s (%v)", out, err)
	}

	// Calling init again on an existing library is idempotent (created=false).
	code, out, errOut = runCLIRaw(t, "", "init", missingDir)
	if code != exitOK || errOut != "" {
		t.Fatalf("second init failed: code=%d err=%s", code, errOut)
	}
	if err := json.Unmarshal([]byte(out), &initRes); err != nil || initRes["created"] != false {
		t.Fatalf("unexpected second init output: %s (%v)", out, err)
	}

	info := mustCLIJSON[cliInfo](t, missingDir, "", "info")
	if info.LibraryPath != missingDir {
		t.Fatalf("info libraryPath = %q, want %q", info.LibraryPath, missingDir)
	}
}

func TestCLIExportStdoutLargeLibrary(t *testing.T) {
	lib := t.TempDir()
	s, err := OpenStore(lib)
	if err != nil {
		t.Fatal(err)
	}
	posts := &Posts{s}
	for i := 0; i < 550; i++ {
		if _, err := posts.Create(NewPost{Body: "post #" + strconv.Itoa(i)}); err != nil {
			s.Close()
			t.Fatal(err)
		}
	}
	s.Close()

	exp := mustCLIJSON[cliExportStdout](t, lib, "", "export", "--stdout")
	if len(exp.Posts) != 550 {
		t.Fatalf("export --stdout returned %d posts, want 550", len(exp.Posts))
	}
}

func TestCLICreateTagsRollbackOnFailure(t *testing.T) {
	lib := newTestLib(t)
	missingFile := filepath.Join(t.TempDir(), "missing.png")

	code, _, _ := runCLIWith(t, lib, "", "post", "create", "x", "--create-tags", "--tag", "GhostTag1", "--attach", missingFile)
	if code != exitNotFound {
		t.Fatalf("expected exit 3, got %d", code)
	}

	existing := mustCLIJSON[cliPost](t, lib, "", "post", "create", "base")
	code, _, _ = runCLIWith(t, lib, "", "post", "update", existing.ID, "--create-tags", "--add-tag", "GhostTag2", "--add-attach", missingFile)
	if code != exitNotFound {
		t.Fatalf("expected exit 3, got %d", code)
	}

	tags := mustCLIJSON[[]Tag](t, lib, "", "tag", "list")
	for _, tg := range tags {
		if tg.Name == "GhostTag1" || tg.Name == "GhostTag2" {
			t.Fatalf("leaked tag from failed command: %+v", tg)
		}
	}
	db, err := sql.Open("sqlite", "file:"+filepath.Join(lib, "tori.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var ghostCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM tags WHERE name IN ('GhostTag1', 'GhostTag2')`).Scan(&ghostCount); err != nil {
		t.Fatal(err)
	}
	if ghostCount != 0 {
		t.Fatalf("leaked %d dirty tag tombstone(s)", ghostCount)
	}
}

func TestCLIToriFormatPrecedence(t *testing.T) {
	runWithEnvFormat := func(args ...string) (int, string, string) {
		t.Helper()
		t.Setenv("TORI_LIBRARY", "")
		t.Setenv("TORI_DEV", "")
		t.Setenv("TORI_FORMAT", "yaml")
		var outBuf, errBuf bytes.Buffer
		code := runCLI(args, strings.NewReader(""), &outBuf, &errBuf)
		return code, outBuf.String(), errBuf.String()
	}

	code, _, errOut := runWithEnvFormat("version")
	if code != exitUsage || !strings.Contains(errOut, `"invalid_argument"`) {
		t.Fatalf("invalid TORI_FORMAT should fail with exit 2: code=%d err=%s", code, errOut)
	}

	code, out, errOut := runWithEnvFormat("--format", "json", "version")
	if code != exitOK || errOut != "" || !strings.Contains(out, `"version"`) {
		t.Fatalf("--format json override failed: code=%d out=%q err=%q", code, out, errOut)
	}

	code, out, errOut = runWithEnvFormat("--text", "version")
	if code != exitOK || errOut != "" || !strings.HasPrefix(out, "tori ") {
		t.Fatalf("--text override failed: code=%d out=%q err=%q", code, out, errOut)
	}

	code, out, errOut = runWithEnvFormat("--help")
	if code != exitOK || errOut != "" || out == "" {
		t.Fatalf("--help with bad TORI_FORMAT failed: code=%d out=%q err=%q", code, out, errOut)
	}
}

func TestCLINestedTags(t *testing.T) {
	lib := newTestLib(t)

	// Canonicalization and --if-not-exists for slash-spaced nested names.
	created := mustCLIJSON[Tag](t, lib, "", "tag", "create", "Reading / Books")
	if created.Name != "Reading/Books" {
		t.Fatalf("created name = %q, want Reading/Books", created.Name)
	}
	same := mustCLIJSON[Tag](t, lib, "", "tag", "create", "Reading / Books", "--if-not-exists")
	if same.ID != created.ID {
		t.Fatalf("--if-not-exists returned %+v, want %+v", same, created)
	}

	// task list --tag includes tasks from nested tags.
	post := mustCLIJSON[cliPost](t, lib, "", "post", "create", "- [ ] Read chapter 1", "--tag", "Reading / Books")
	tasks := mustCLIJSON[cliTaskList](t, lib, "", "task", "list", "--tag", "Reading")
	if len(tasks.Tasks) != 1 || tasks.Tasks[0].PostID != post.ID || tasks.Tasks[0].Text != "Read chapter 1" {
		t.Fatalf("task list --tag Reading = %+v", tasks.Tasks)
	}

	// Failed post create / update rolls back both leaf and auto-created parent tags.
	code, _, _ := runCLIWith(t, lib, "", "post", "create", "x", "--create-tags", "--tag", "GhostParent/Child", "--tag", "bad//tag")
	if code != exitUsage {
		t.Fatalf("expected exit 2, got %d", code)
	}
	existing := mustCLIJSON[cliPost](t, lib, "", "post", "create", "base")
	missingFile := filepath.Join(t.TempDir(), "missing.png")
	code, _, _ = runCLIWith(t, lib, "", "post", "update", existing.ID, "--create-tags", "--add-tag", "GhostParent2/Child", "--add-attach", missingFile)
	if code != exitNotFound {
		t.Fatalf("expected exit 3, got %d", code)
	}

	db, err := sql.Open("sqlite", "file:"+filepath.Join(lib, "tori.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var ghostCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM tags WHERE name IN ('GhostParent', 'GhostParent/Child', 'GhostParent2', 'GhostParent2/Child')`).Scan(&ghostCount); err != nil {
		t.Fatal(err)
	}
	if ghostCount != 0 {
		t.Fatalf("leaked %d nested tag row(s) after failed command", ghostCount)
	}

	// tag delete warns about nested tags and deletes them alongside the target.
	code, _, errOut := runCLIWith(t, lib, "", "tag", "delete", "Reading")
	if code != exitUsage || !strings.Contains(errOut, `"confirmation_required"`) || !strings.Contains(errOut, "1 nested tag") {
		t.Fatalf("tag delete without --yes got exit %d stderr=%s", code, errOut)
	}
	delRes := mustCLIJSON[map[string]any](t, lib, "", "tag", "delete", "Reading", "--yes")
	if delRes["deleted"] != true || delRes["nestedDeleted"] != float64(1) {
		t.Fatalf("tag delete res = %+v", delRes)
	}
	after := mustCLIJSON[[]Tag](t, lib, "", "tag", "list")
	for _, tg := range after {
		if tg.Name == "Reading" || tg.Name == "Reading/Books" {
			t.Fatalf("tag %q survived delete", tg.Name)
		}
	}
}
