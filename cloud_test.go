package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"tori/modules/cloudsync"
)

// One change per page, optimistic writes, and actual copies of staged files.
// The token is a log offset. As in CloudKit only the latest revision is sent.
type testCloud struct {
	account    string
	dir        string
	log        []cloudsync.Record
	latest     map[string]int
	tagLog     []cloudsync.Record
	tagLatest  map[string]int
	onSave     func()
	expire     bool
	tagsExpire bool
	// profiles holds every profile saved, with its images read back.
	profiles []testProfile
}

type testProfile struct {
	payload []byte
	images  [][]byte
}

func newTestCloud(t *testing.T) *testCloud {
	return &testCloud{account: "private-A", dir: t.TempDir(), latest: map[string]int{}, tagLatest: map[string]int{}}
}
func (f *testCloud) Account(context.Context) (string, error) { return f.account, nil }
func (f *testCloud) Fetch(ctx context.Context, account string, token []byte, dir string) (cloudsync.Page, error) {
	if account != f.account {
		return cloudsync.Page{}, errors.New("account mismatch")
	}
	if f.expire && len(token) > 0 {
		f.expire = false
		return cloudsync.Page{Expired: true}, nil
	}
	i, _ := strconv.Atoi(string(token))
	page := cloudsync.Page{}
	for i < len(f.log) {
		r := f.log[i]
		i++
		if f.latest[r.Name] != i {
			continue
		}
		page.Records = []cloudsync.Record{r}
		break
	}
	page.Token = []byte(strconv.Itoa(i))
	page.More = i < len(f.log)
	return page, nil
}
func (f *testCloud) Save(ctx context.Context, account string, r cloudsync.Record) ([]byte, error) {
	if account != f.account {
		return nil, errors.New("account mismatch")
	}
	if f.onSave != nil {
		fn := f.onSave
		f.onSave = nil
		fn()
	}
	if i := f.latest[r.Name]; i > 0 && string(r.System) != strconv.Itoa(i) {
		return nil, errors.New("stale revision")
	}
	i := len(f.log) + 1
	for j, a := range r.Assets {
		path := filepath.Join(f.dir, fmt.Sprintf("%d-%d", i, j))
		if err := copyFile(a, path); err != nil {
			return nil, err
		}
		r.Assets[j] = path
	}
	r.System = []byte(strconv.Itoa(i))
	f.log = append(f.log, r)
	f.latest[r.Name] = i
	return r.System, nil
}

func (f *testCloud) SaveProfile(ctx context.Context, account string, r cloudsync.Record) error {
	if account != f.account {
		return errors.New("account mismatch")
	}
	p := testProfile{payload: r.Payload}
	for _, a := range r.Assets {
		data, err := os.ReadFile(a)
		if err != nil {
			return err
		}
		p.images = append(p.images, data)
	}
	f.profiles = append(f.profiles, p)
	return nil
}

func (f *testCloud) FetchTags(ctx context.Context, account string, token []byte) (cloudsync.Page, error) {
	if account != f.account {
		return cloudsync.Page{}, errors.New("account mismatch")
	}
	if f.tagsExpire && len(token) > 0 {
		f.tagsExpire = false
		return cloudsync.Page{Expired: true}, nil
	}
	i, _ := strconv.Atoi(string(token))
	page := cloudsync.Page{}
	for i < len(f.tagLog) {
		r := f.tagLog[i]
		i++
		if f.tagLatest[r.Name] != i {
			continue
		}
		page.Records = []cloudsync.Record{r}
		break
	}
	page.Token = []byte(strconv.Itoa(i))
	page.More = i < len(f.tagLog)
	return page, nil
}

func (f *testCloud) SaveTag(ctx context.Context, account string, r cloudsync.Record) ([]byte, error) {
	if account != f.account {
		return nil, errors.New("account mismatch")
	}
	if i := f.tagLatest[r.Name]; i > 0 && string(r.System) != strconv.Itoa(i) {
		return nil, errors.New("stale tag revision")
	}
	i := len(f.tagLog) + 1
	r.System = []byte(strconv.Itoa(i))
	r.Assets = nil
	f.tagLog = append(f.tagLog, r)
	f.tagLatest[r.Name] = i
	return r.System, nil
}

func runSync(t *testing.T, s *Store, f *testCloud) {
	t.Helper()
	r := cloudRun{s: s, db: s.db, client: f}
	if err := r.sync(t.Context(), func() error { return nil }); err != nil {
		t.Fatal(err)
	}
}

func TestCloudRoundTrip(t *testing.T) {
	a, files := openTest(t)
	b, _ := openTest(t)
	server := newTestCloud(t)
	image, err := files.Add("Photo.JPG", "image/jpeg", []byte("photo"))
	if err != nil {
		t.Fatal(err)
	}
	text, err := files.AddText("pasted")
	if err != nil {
		t.Fatal(err)
	}
	p, err := a.Create(NewPost{Body: "first", Attachments: []string{image.ID, text.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.Create(NewPost{Body: "reply", ReplyTo: p.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err = files.AddText("unsent draft"); err != nil {
		t.Fatal(err)
	}
	runSync(t, a.s, server)
	if len(server.log) != 2 || strings.Contains(string(server.log[0].Payload), a.s.files) {
		t.Fatal("unexpected uploads")
	}
	runSync(t, b.s, server)
	page, err := b.List(Query{View: "activities"})
	if err != nil || len(page.Posts) != 1 || len(page.Posts[0].Attachments) != 2 || page.Posts[0].Replies != 1 {
		t.Fatalf("%+v %v", page, err)
	}
	media := page.Posts[0].Attachments
	data, err := os.ReadFile(filepath.Join(b.s.files, filepath.Base(media[0].URL)))
	if err != nil || string(data) != "photo" || media[1].Text != "pasted" {
		t.Fatalf("media %v %s %v", media, data, err)
	}
	tag := starterTags[0].ID
	if _, err = b.Update(p.ID, NewPost{Body: p.Body, Attachments: []string{image.ID, text.ID}, Tags: []string{tag}}); err != nil {
		t.Fatal(err)
	}
	if err = b.SetFavorite(p.ID, true); err != nil {
		t.Fatal(err)
	}
	if err = b.SetPinned(p.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err = a.Update(p.ID, NewPost{Body: "edited", Attachments: []string{image.ID, text.ID}}); err != nil {
		t.Fatal(err)
	}
	runSync(t, a.s, server)
	runSync(t, b.s, server)
	runSync(t, a.s, server)
	page, err = a.List(Query{View: "activities"})
	if err != nil || len(page.Posts) != 1 || !page.Posts[0].Favorite || !page.Posts[0].Pinned || page.Posts[0].Body != "edited" {
		t.Fatalf("merge %+v %v", page, err)
	}
	if tagged, err := a.List(Query{View: tag}); err != nil || len(tagged.Posts) != 1 || tagged.Posts[0].Body != "edited" {
		t.Fatalf("tag did not sync to a: %+v %v", tagged, err)
	}
	if tagged, err := b.List(Query{View: tag}); err != nil || len(tagged.Posts) != 1 || tagged.Posts[0].Body != "edited" {
		t.Fatalf("remote edit lost local tag: %+v %v", tagged, err)
	}
	if err = a.Delete(p.ID); err != nil {
		t.Fatal(err)
	}
	runSync(t, a.s, server)
	runSync(t, b.s, server)
	if counts, err := b.Counts(); err != nil || counts.Trash != 1 {
		t.Fatalf("trash %+v %v", counts, err)
	}
	if err = b.Restore(p.ID); err != nil {
		t.Fatal(err)
	}
	runSync(t, b.s, server)
	runSync(t, a.s, server)
	if counts, err := a.Counts(); err != nil || counts.Trash != 0 {
		t.Fatalf("restore %+v %v", counts, err)
	}
	if err = a.Delete(p.ID); err != nil {
		t.Fatal(err)
	}
	if err = a.purge(p.ID); err != nil {
		t.Fatal(err)
	}
	runSync(t, a.s, server)
	runSync(t, b.s, server)
	if items, err := os.ReadDir(b.s.files); err != nil || len(items) != 0 {
		t.Fatalf("purged media %v %v", items, err)
	}
	var n int
	if err = b.s.db.QueryRow("SELECT COUNT(*) FROM post_tags WHERE deleted_at IS NULL").Scan(&n); err != nil || n != 0 {
		t.Fatal("remote purge left active tags", n, err)
	}
	if err = b.s.db.QueryRow("SELECT COUNT(*) FROM posts WHERE purged_at IS NOT NULL AND body='' AND favorite=0 AND pinned=0").Scan(&n); err != nil || n != 1 {
		t.Fatal("purge lost", n, err)
	}
}

func TestCloudConflictAndReplay(t *testing.T) {
	a, files := openTest(t)
	b, _ := openTest(t)
	server := newTestCloud(t)
	file, err := files.Add("photo.png", "image/png", []byte("image"))
	if err != nil {
		t.Fatal(err)
	}
	makePost := func(label string) NewPost {
		return NewPost{Title: "Article", Body: label + " ![](tori://file/" + file.ID + ")", Attachments: []string{file.ID}}
	}
	post, err := a.Create(makePost("original"))
	if err != nil {
		t.Fatal(err)
	}
	runSync(t, a.s, server)
	runSync(t, b.s, server)
	if _, err = a.Update(post.ID, makePost("one")); err != nil {
		t.Fatal(err)
	}
	local := makePost("two")
	local.Tags = []string{starterTags[0].ID}
	if _, err = b.Update(post.ID, local); err != nil {
		t.Fatal(err)
	}
	runSync(t, a.s, server)
	runSync(t, b.s, server)
	// 1: original, 2: A's edit, 3: B's conflict copy, 4: B's merged tag on original.
	beforeReplay := len(server.log)
	if beforeReplay != 4 {
		t.Fatalf("expected 4 uploads before replay, got %d", beforeReplay)
	}
	server.expire = true
	runSync(t, a.s, server)
	runSync(t, b.s, server)
	for _, posts := range []*Posts{a, b} {
		page, err := posts.List(Query{View: "articles"})
		if err != nil || len(page.Posts) != 2 {
			t.Fatalf("%+v %v", page, err)
		}
		labels := map[string]bool{}
		for _, p := range page.Posts {
			labels[strings.Fields(p.Body)[0]] = true
			if len(p.Attachments) != 1 || !strings.Contains(p.Body, p.Attachments[0].ID) {
				t.Fatalf("broken conflict copy %+v", p)
			}
		}
		if !labels["one"] || !labels["two"] {
			t.Fatal(labels)
		}
	}
	if tagged, err := b.List(Query{View: local.Tags[0]}); err != nil || len(tagged.Posts) != 2 {
		t.Fatalf("conflict copy lost local tags: %+v %v", tagged, err)
	}
	if tagged, err := a.List(Query{View: local.Tags[0]}); err != nil || len(tagged.Posts) != 2 {
		t.Fatalf("conflict tags did not sync to a: %+v %v", tagged, err)
	}
	if len(server.log) != beforeReplay {
		t.Fatalf("replay created uploads %d (want %d)", len(server.log), beforeReplay)
	}
}

func TestCloudFailureSafety(t *testing.T) {
	a, files := openTest(t)
	b, _ := openTest(t)
	server := newTestCloud(t)
	file, err := files.Add("photo.png", "image/png", []byte("image"))
	if err != nil {
		t.Fatal(err)
	}
	post, err := a.Create(NewPost{Body: "first", Attachments: []string{file.ID}})
	if err != nil {
		t.Fatal(err)
	}
	server.onSave = func() {
		if _, err := a.Update(post.ID, NewPost{Body: "edited during upload", Attachments: []string{file.ID}}); err != nil {
			t.Fatal(err)
		}
	}
	runSync(t, a.s, server)
	runSync(t, a.s, server)
	if len(server.log) != 2 || !strings.Contains(string(server.log[1].Payload), "edited during upload") {
		t.Fatal("lost concurrent edit")
	}
	path := server.log[1].Assets[0]
	if err = os.WriteFile(path, []byte("wrong"), 0600); err != nil {
		t.Fatal(err)
	}
	r := cloudRun{s: b.s, db: b.s.db, client: server}
	if err = r.sync(t.Context(), func() error { return nil }); err == nil {
		t.Fatal("accepted corrupt asset")
	}
	if err = os.WriteFile(path, []byte("image"), 0600); err != nil {
		t.Fatal(err)
	}
	runSync(t, b.s, server)
	if counts, err := b.Counts(); err != nil || counts.All != 1 {
		t.Fatal("lost retry", counts, err)
	}
	server.account = "private-B"
	if err = r.sync(t.Context(), nil); err == nil || !strings.Contains(err.Error(), "different iCloud") {
		t.Fatal("account change", err)
	}
	server.account = "private-A"
	if err = b.s.relocate(t.TempDir(), false); err != nil {
		t.Fatal(err)
	}
	if err = r.sync(t.Context(), nil); err == nil {
		t.Fatal("accepted switched library")
	}
}

func TestCloudOptIn(t *testing.T) {
	a, _ := openTest(t)
	cfg := loadConfig(filepath.Join(t.TempDir(), "settings.json"))
	c := CloudSync{s: a.s, cfg: cfg, ctx: t.Context(), client: newTestCloud(t)}
	if err := c.Now(); err != nil || c.Status().Running || c.Status().Enabled {
		t.Fatal("unexpected automatic sync", err)
	}
	if err := c.SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for c.Status().Running && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if status := c.Status(); status.Error != "" || !status.Enabled || status.LastSync == 0 {
		t.Fatalf("enable %+v", status)
	}
	if err := c.SetEnabled(false); err != nil || loadConfig(cfg.path).get().CloudLibrary != "" {
		t.Fatal("disable", err)
	}
}

func TestCloudConcurrentAttachmentRemoval(t *testing.T) {
	a, files := openTest(t)
	b, other := openTest(t)
	server := newTestCloud(t)
	attachment, err := files.Add("memo.txt", "text/plain", []byte("memo"))
	if err != nil {
		t.Fatal(err)
	}
	in := NewPost{Body: "first", Attachments: []string{attachment.ID}}
	p, err := a.Create(in)
	if err != nil {
		t.Fatal(err)
	}
	runSync(t, a.s, server)
	runSync(t, b.s, server)
	in.Body = "with file"
	if _, err = a.Update(p.ID, in); err != nil {
		t.Fatal(err)
	}
	if _, err = b.Update(p.ID, NewPost{Body: "without file"}); err != nil {
		t.Fatal(err)
	}
	if err = other.Discard(attachment.ID); err != nil {
		t.Fatal(err)
	}
	runSync(t, a.s, server)
	runSync(t, b.s, server)
	page, err := b.List(Query{View: "all"})
	if err != nil || len(page.Posts) != 2 {
		t.Fatal(page, err)
	}
	for _, p := range page.Posts {
		if (p.Body == "with file") != (len(p.Attachments) == 1) {
			t.Fatalf("unexpected attachments %+v", p)
		}
	}
}

func TestCloudRacingSave(t *testing.T) {
	a, _ := openTest(t)
	b, _ := openTest(t)
	server := newTestCloud(t)
	post, err := a.Create(NewPost{Body: "initial"})
	if err != nil {
		t.Fatal(err)
	}
	runSync(t, a.s, server)
	runSync(t, b.s, server)
	if _, err = a.Update(post.ID, NewPost{Body: "mac"}); err != nil {
		t.Fatal(err)
	}
	if _, err = b.Update(post.ID, NewPost{Body: "phone"}); err != nil {
		t.Fatal(err)
	}
	server.onSave = func() { runSync(t, b.s, server) }
	r := cloudRun{s: a.s, db: a.s.db, client: server}
	if err = r.sync(t.Context(), nil); err == nil || err.Error() != "stale revision" {
		t.Fatalf("stale save: %v", err)
	}
	runSync(t, a.s, server)
	runSync(t, b.s, server)
	if counts, err := b.Counts(); err != nil || counts.All != 2 {
		t.Fatalf("lost conflict after retry: %+v %v", counts, err)
	}
}

func TestCloudProfile(t *testing.T) {
	a, _ := openTest(t)
	server := newTestCloud(t)
	png := "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("me"))
	agentPNG := "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("bot"))
	run := func(p Profile, agents []AgentConfig) {
		t.Helper()
		r := cloudRun{s: a.s, db: a.s.db, client: server, profile: p, agents: agents}
		if err := r.sync(t.Context(), func() error { return nil }); err != nil {
			t.Fatal(err)
		}
	}
	agents := []AgentConfig{{Name: "astra", Avatar: agentPNG}, {Name: "plain"}}
	run(Profile{Username: "Li", Avatar: png}, agents)
	if len(server.profiles) != 1 {
		t.Fatalf("uploads: %d", len(server.profiles))
	}
	var got cloudProfile
	if err := json.Unmarshal(server.profiles[0].payload, &got); err != nil {
		t.Fatal(err)
	}
	images := server.profiles[0].images
	if got.Username != "Li" || got.Avatar != 0 || string(images[0]) != "me" || len(got.Agents) != 2 ||
		got.Agents[0].Name != "astra" || string(images[got.Agents[0].Avatar]) != "bot" || got.Agents[1].Avatar != -1 {
		t.Fatalf("%+v %q", got, images)
	}
	// Unchanged: no upload. Changed: one more.
	run(Profile{Username: "Li", Avatar: png}, agents)
	if len(server.profiles) != 1 {
		t.Fatal("uploaded an unchanged profile")
	}
	run(Profile{Username: "Li Z"}, agents)
	if len(server.profiles) != 2 {
		t.Fatal("didn't upload a changed profile")
	}
}

func TestCloudTagSyncLifecycle(t *testing.T) {
	a, ta, _ := openTestWithTags(t)
	b, tb, _ := openTestWithTags(t)
	server := newTestCloud(t)

	// Create nested tag on A, verify parent + child sync to B.
	novels, err := ta.Create(TagInput{Name: "Reading/Books/Novels", Icon: "📚", Color: "#3f9b5c"})
	if err != nil {
		t.Fatal(err)
	}
	p, err := a.Create(NewPost{Body: "sci-fi", Tags: []string{novels.ID}})
	if err != nil {
		t.Fatal(err)
	}
	runSync(t, a.s, server)
	runSync(t, b.s, server)

	bByName := tagByName(t, tb)
	if bByName["Reading/Books"].Count != 1 || bByName["Reading/Books/Novels"].ID != novels.ID {
		t.Fatalf("b tags after sync: %+v", bByName)
	}

	// Rename parent on B, verify cascading rename syncs to A.
	if err := tb.Update(bByName["Reading/Books"].ID, TagInput{Name: "Reading/Shelf", Icon: "📖", Color: "#5f7fa8"}); err != nil {
		t.Fatal(err)
	}
	runSync(t, b.s, server)
	runSync(t, a.s, server)
	aByName := tagByName(t, ta)
	if g, ok := aByName["Reading/Shelf/Novels"]; !ok || g.ID != novels.ID || g.Count != 1 {
		t.Fatalf("a tags after rename sync: %+v", aByName)
	}

	// Reorder on A syncs to B.
	listA, err := ta.List()
	if err != nil {
		t.Fatal(err)
	}
	wantOrder := make([]string, len(listA))
	for i := range listA {
		wantOrder[i] = listA[len(listA)-1-i].ID
	}
	if err := ta.Reorder(wantOrder); err != nil {
		t.Fatal(err)
	}
	runSync(t, a.s, server)
	runSync(t, b.s, server)
	listB, err := tb.List()
	if err != nil {
		t.Fatal(err)
	}
	gotOrder := make([]string, len(listB))
	for i, g := range listB {
		gotOrder[i] = g.ID
	}
	if !slices.Equal(gotOrder, wantOrder) {
		t.Fatalf("order after sync = %v, want %v", gotOrder, wantOrder)
	}

	// Delete is terminal even against a concurrent edit on the other device.
	if err := ta.Delete(novels.ID); err != nil {
		t.Fatal(err)
	}
	if err := tb.Update(novels.ID, TagInput{Name: "Reading/Shelf/Fiction", Icon: "📕", Color: "#c4473a"}); err != nil {
		t.Fatal(err)
	}
	runSync(t, b.s, server)
	runSync(t, a.s, server)
	runSync(t, b.s, server)
	if _, ok := tagByName(t, tb)["Reading/Shelf/Fiction"]; ok {
		t.Fatalf("concurrent edit resurrected deleted tag on b: %+v", tagByName(t, tb))
	}
	if _, ok := tagByName(t, ta)["Reading/Shelf/Novels"]; ok {
		t.Fatalf("deleted tag survived on a: %+v", tagByName(t, ta))
	}
	page, err := b.List(Query{View: "all"})
	if err != nil || len(page.Posts) != 1 || page.Posts[0].ID != p.ID || len(page.Posts[0].Tags) != 0 {
		t.Fatalf("post tags after tag delete = %+v, %v", page.Posts, err)
	}
}

func TestCloudTagNameCollision(t *testing.T) {
	a, ta, _ := openTestWithTags(t)
	b, tb, _ := openTestWithTags(t)
	server := newTestCloud(t)

	// Sync starter tags first.
	runSync(t, a.s, server)
	runSync(t, b.s, server)

	// Both devices create "Work" offline with distinct IDs and tag separate posts.
	wa, err := ta.Create(TagInput{Name: "Work", Icon: "💻", Color: "#5f7fa8"})
	if err != nil {
		t.Fatal(err)
	}
	wb, err := tb.Create(TagInput{Name: "work", Icon: "💼", Color: "#3f9b5c"})
	if err != nil {
		t.Fatal(err)
	}
	pa, err := a.Create(NewPost{Body: "from a", Tags: []string{wa.ID}})
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.Create(NewPost{Body: "from b", Tags: []string{wb.ID}})
	if err != nil {
		t.Fatal(err)
	}

	runSync(t, a.s, server)
	runSync(t, b.s, server)
	runSync(t, a.s, server)
	runSync(t, b.s, server)

	winnerID := wa.ID
	if wb.ID < wa.ID {
		winnerID = wb.ID
	}
	for label, pair := range map[string]struct {
		posts *Posts
		tags  *Tags
	}{"a": {a, ta}, "b": {b, tb}} {
		list, err := pair.tags.List()
		if err != nil {
			t.Fatal(err)
		}
		matches := 0
		for _, g := range list {
			if equalTagName(g.Name, "work") {
				matches++
				if g.ID != winnerID || g.Count != 2 {
					t.Fatalf("%s winner = %+v, want id=%s count=2", label, g, winnerID)
				}
			}
		}
		if matches != 1 {
			t.Fatalf("%s work tags count = %d, list = %+v", label, matches, list)
		}
		page, err := pair.posts.List(Query{View: winnerID})
		if err != nil || len(page.Posts) != 2 {
			t.Fatalf("%s winner view = %+v, %v", label, page.Posts, err)
		}
		gotIDs := []string{page.Posts[0].ID, page.Posts[1].ID}
		slices.Sort(gotIDs)
		wantIDs := []string{pa.ID, pb.ID}
		slices.Sort(wantIDs)
		if !slices.Equal(gotIDs, wantIDs) {
			t.Fatalf("%s tagged posts = %v, want %v", label, gotIDs, wantIDs)
		}
	}
}

func TestCloudTagRenameChain(t *testing.T) {
	a, ta, _ := openTestWithTags(t)
	b, tb, _ := openTestWithTags(t)
	server := newTestCloud(t)

	tagA, err := ta.Create(TagInput{Name: "Alpha", Icon: "💡", Color: "#5f7fa8"})
	if err != nil {
		t.Fatal(err)
	}
	tagB, err := ta.Create(TagInput{Name: "Beta", Icon: "📖", Color: "#3f9b5c"})
	if err != nil {
		t.Fatal(err)
	}
	runSync(t, a.s, server)
	runSync(t, b.s, server)

	// Rename Beta -> Gamma and Alpha -> Beta on A; push so B receives chain in one pull.
	if err := ta.Update(tagB.ID, TagInput{Name: "Gamma", Icon: "📖", Color: "#3f9b5c"}); err != nil {
		t.Fatal(err)
	}
	if err := ta.Update(tagA.ID, TagInput{Name: "Beta", Icon: "💡", Color: "#5f7fa8"}); err != nil {
		t.Fatal(err)
	}
	runSync(t, a.s, server)
	// Reverse the tag records on the server so Alpha->Beta arrives before Beta->Gamma.
	n := len(server.tagLog)
	if server.tagLog[n-2].Name == tagB.ID && server.tagLog[n-1].Name == tagA.ID {
		server.tagLog[n-2], server.tagLog[n-1] = server.tagLog[n-1], server.tagLog[n-2]
		server.tagLatest[tagA.ID] = n - 1
		server.tagLatest[tagB.ID] = n
	}
	runSync(t, b.s, server)

	got := tagByName(t, tb)
	if got["Beta"].ID != tagA.ID || got["Gamma"].ID != tagB.ID {
		t.Fatalf("rename chain on b = %+v", got)
	}
	if _, ok := got["Alpha"]; ok {
		t.Fatalf("old name Alpha survived on b: %+v", got)
	}
}

func TestCloudPostTagThreeWayMerge(t *testing.T) {
	a, ta, _ := openTestWithTags(t)
	b, tb, _ := openTestWithTags(t)
	server := newTestCloud(t)

	tx, err := ta.Create(TagInput{Name: "X", Icon: "💡", Color: "#5f7fa8"})
	if err != nil {
		t.Fatal(err)
	}
	ty, err := ta.Create(TagInput{Name: "Y", Icon: "📖", Color: "#3f9b5c"})
	if err != nil {
		t.Fatal(err)
	}
	tz, err := ta.Create(TagInput{Name: "Z", Icon: "🧭", Color: "#c4473a"})
	if err != nil {
		t.Fatal(err)
	}
	p, err := a.Create(NewPost{Body: "shared", Tags: []string{tx.ID}})
	if err != nil {
		t.Fatal(err)
	}
	runSync(t, a.s, server)
	runSync(t, b.s, server)

	// A edits body and adds Y while keeping X.
	if _, err := a.Update(p.ID, NewPost{Body: "edited body", Tags: []string{tx.ID, ty.ID}}); err != nil {
		t.Fatal(err)
	}
	// B removes X and adds Z without editing body.
	if _, err := b.Update(p.ID, NewPost{Body: "shared", Tags: []string{tz.ID}}); err != nil {
		t.Fatal(err)
	}

	runSync(t, a.s, server)
	runSync(t, b.s, server)
	runSync(t, a.s, server)

	// Should merge into 1 post with body "edited body" and tags {Y, Z}.
	for label, posts := range map[string]*Posts{"a": a, "b": b} {
		page, err := posts.List(Query{View: "all"})
		if err != nil || len(page.Posts) != 1 {
			t.Fatalf("%s posts = %+v, %v", label, page.Posts, err)
		}
		got := slices.Clone(page.Posts[0].Tags)
		slices.Sort(got)
		want := []string{ty.ID, tz.ID}
		slices.Sort(want)
		if page.Posts[0].Body != "edited body" || !slices.Equal(got, want) {
			t.Fatalf("%s post = %+v, want body='edited body' tags=%v", label, page.Posts[0], want)
		}
	}

	// Verify a pre-tag client payload (omitting "tags") preserves local tags.
	var raw map[string]any
	if err := json.Unmarshal(server.log[len(server.log)-1].Payload, &raw); err != nil {
		t.Fatal(err)
	}
	delete(raw, "tags")
	raw["hlc"] = "009999999999999-0001-aaaaaaaaaaaaaaaa"
	raw["body"] = "from legacy client"
	legacyPayload, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	i := len(server.log) + 1
	server.log = append(server.log, cloudsync.Record{Name: p.ID, Payload: legacyPayload, System: []byte(strconv.Itoa(i))})
	server.latest[p.ID] = i
	runSync(t, b.s, server)
	page, err := b.List(Query{View: "all"})
	if err != nil || len(page.Posts) != 1 || page.Posts[0].Body != "from legacy client" || len(page.Posts[0].Tags) != 2 {
		t.Fatalf("legacy client clobbered local tags: %+v, %v", page.Posts, err)
	}
	_ = tb
}

func TestCloudTagUpgradeMigration(t *testing.T) {
	a, ta, _ := openTestWithTags(t)
	b, tb, _ := openTestWithTags(t)
	server := newTestCloud(t)

	tag, err := ta.Create(TagInput{Name: "Archive", Icon: "📦", Color: "#55555c"})
	if err != nil {
		t.Fatal(err)
	}
	p, err := a.Create(NewPost{Body: "existing post", Tags: []string{tag.ID}})
	if err != nil {
		t.Fatal(err)
	}
	// Simulate an already-linked library before tag sync existed: clear tagsMigrated and mark rows clean.
	if _, err := a.s.db.Exec(`DELETE FROM sync_meta WHERE key='cloud.tagsMigrated';
		UPDATE tags SET sync_state=0;
		UPDATE posts SET sync_state=0;
		UPDATE post_tags SET sync_state=0;
		INSERT OR REPLACE INTO sync_meta(key,value) VALUES('cloud.account', ?)`, `"private-A"`); err != nil {
		t.Fatal(err)
	}
	// First push the post as a pre-tag record (without tags) so peer already has the post with old HLC,
	// and record its synced base metadata on A as a previously synced library would have.
	var oldPayload []byte
	tx, err := a.s.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	cp, err := readCloudPost(tx, p.ID)
	if err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	cp.Tags = nil
	if err := writeCloudMeta(tx, p.ID, cp.base([]byte("1"))); err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	oldPayload, err = json.Marshal(cp)
	if err != nil {
		t.Fatal(err)
	}
	server.log = append(server.log, cloudsync.Record{Name: p.ID, Payload: oldPayload, System: []byte("1")})
	server.latest[p.ID] = 1
	runSync(t, b.s, server)

	// Now A runs sync with the new code: tagsMigrated triggers uploading tags and advancing post HLC.
	runSync(t, a.s, server)
	runSync(t, b.s, server)

	if g, ok := tagByName(t, tb)["Archive"]; !ok || g.ID != tag.ID || g.Count != 1 {
		t.Fatalf("b tags after upgrade migration = %+v", tagByName(t, tb))
	}
	page, err := b.List(Query{View: tag.ID})
	if err != nil || len(page.Posts) != 1 || page.Posts[0].ID != p.ID {
		t.Fatalf("b tagged post after upgrade migration = %+v, %v", page.Posts, err)
	}
}
