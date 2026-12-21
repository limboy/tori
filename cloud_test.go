package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"tori/modules/cloudsync"
)

// One change per page, optimistic writes, and actual copies of staged files.
// The token is a log offset. As in CloudKit only the latest revision is sent.
type testCloud struct {
	account string
	dir     string
	log     []cloudsync.Record
	latest  map[string]int
	onSave  func()
	expire  bool
	// profiles holds every profile saved, with its images read back.
	profiles []testProfile
}

type testProfile struct {
	payload []byte
	images  [][]byte
}

func newTestCloud(t *testing.T) *testCloud {
	return &testCloud{account: "private-A", dir: t.TempDir(), latest: map[string]int{}}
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
	if len(server.log) != 3 {
		t.Fatalf("replay created uploads %d", len(server.log))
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
