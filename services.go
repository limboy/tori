package main

import (
	"database/sql"
	"errors"
	"fmt"
	"mime"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo"
)

// Tag is a first-class tag: a name, an icon and a colour, with the number of
// posts that carry it.
type Tag struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Icon  string `json:"icon"`
	Color string `json:"color"`
	Count int    `json:"count"`
}

// TagInput is what the page sends to create or change a tag.
type TagInput struct {
	Name  string `json:"name"`
	Icon  string `json:"icon"`
	Color string `json:"color"`
}

// AttachmentKind says how an attachment is shown.
type AttachmentKind string

const (
	KindImage AttachmentKind = "image"
	KindFile  AttachmentKind = "file"
	KindText  AttachmentKind = "text"
)

// Attachment is a file, an image or a long pasted text that belongs to a
// post, or to the composer until it is posted.
type Attachment struct {
	ID   string         `json:"id"`
	Kind AttachmentKind `json:"kind"`
	Name string         `json:"name"`
	Mime string         `json:"mime"`
	Size int64          `json:"size"`
	// URL loads the file; empty for pasted text.
	URL string `json:"url,omitempty"`
	// Text is the content of pasted text.
	Text string `json:"text,omitempty"`
}

// Post is one post of the feed.
type Post struct {
	ID int64 `json:"id"`
	// Body is the post's text, in light Markdown.
	Body string `json:"body"`
	// CreatedAt is in milliseconds since the Unix epoch.
	CreatedAt   int64        `json:"createdAt"`
	Tags        []string     `json:"tags"`
	Attachments []Attachment `json:"attachments"`
}

// NewPost is what the composer sends.
type NewPost struct {
	Body        string   `json:"body"`
	Tags        []string `json:"tags"`
	Attachments []string `json:"attachments"`
}

// Query selects a page of the feed.
type Query struct {
	// View is "all", "untagged" or a tag's ID.
	View   string `json:"view"`
	Search string `json:"search"`
	// BeforeTime and BeforeID, from the oldest post of the previous page,
	// ask for older posts; zero asks for the newest.
	BeforeTime int64 `json:"beforeTime"`
	BeforeID   int64 `json:"beforeID"`
	Limit      int   `json:"limit"`
}

// FeedPage is a page of the feed, newest first.
type FeedPage struct {
	Posts   []Post `json:"posts"`
	HasMore bool   `json:"hasMore"`
}

// Counts are the numbers beside All posts and Untagged.
type Counts struct {
	All      int `json:"all"`
	Untagged int `json:"untagged"`
}

// Change tells every window what changed, so that it reloads.
type Change struct {
	What string `json:"what"` // "posts" or "tags"
}

// Changed is broadcast after every change to the data.
var Changed = mygo.NewEvent[Change]("tori:changed")

const maxBody = 10000
const maxUpload = 50 << 20

var colorRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// ---- Tags ----

// Tags manages the tag list.
type Tags struct{ s *Store }

// List returns every tag, in the user's order, with its post count.
func (t *Tags) List() ([]Tag, error) {
	defer t.s.read()()
	return t.s.tags()
}

// tags lists the tags for List and the export; the caller holds the lock.
func (s *Store) tags() ([]Tag, error) {
	rows, err := s.db.Query(`
		SELECT t.id, t.name, t.icon, t.color,
			(SELECT COUNT(*) FROM post_tags pt JOIN posts p ON p.id = pt.post_id
			 WHERE pt.tag_id = t.id AND p.deleted_at IS NULL)
		FROM tags t ORDER BY t.position, t.created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Tag{}
	for rows.Next() {
		var g Tag
		if err := rows.Scan(&g.ID, &g.Name, &g.Icon, &g.Color, &g.Count); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func cleanTag(in TagInput) (TagInput, error) {
	in.Name = strings.Join(strings.Fields(in.Name), " ")
	in.Icon = strings.TrimSpace(in.Icon)
	if in.Name == "" {
		return in, errors.New("give the tag a name")
	}
	if utf8.RuneCountInString(in.Name) > 40 {
		return in, errors.New("tag names are 40 characters at most")
	}
	if in.Icon == "" {
		in.Icon = "🏷️"
	}
	if utf8.RuneCountInString(in.Icon) > 8 {
		return in, errors.New("the icon is one emoji")
	}
	if !colorRe.MatchString(in.Color) {
		in.Color = "#55555c"
	}
	return in, nil
}

func isDuplicate(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE")
}

// Create adds a tag at the end of the list.
func (t *Tags) Create(in TagInput) (Tag, error) {
	defer t.s.read()()
	in, err := cleanTag(in)
	if err != nil {
		return Tag{}, err
	}
	g := Tag{ID: newID("t"), Name: in.Name, Icon: in.Icon, Color: in.Color}
	_, err = t.s.db.Exec(`INSERT INTO tags (id, name, icon, color, position, created_at)
		VALUES (?, ?, ?, ?, (SELECT COALESCE(MAX(position), -1) + 1 FROM tags), ?)`,
		g.ID, g.Name, g.Icon, g.Color, nowMs())
	if isDuplicate(err) {
		return Tag{}, fmt.Errorf("there is already a tag named %q", in.Name)
	}
	if err != nil {
		return Tag{}, err
	}
	Changed.Broadcast(Change{What: "tags"})
	return g, nil
}

// Update renames a tag or changes its icon or colour. Posts refer to tags
// by ID, so every post shows the change at once.
func (t *Tags) Update(id string, in TagInput) error {
	defer t.s.read()()
	in, err := cleanTag(in)
	if err != nil {
		return err
	}
	res, err := t.s.db.Exec(`UPDATE tags SET name = ?, icon = ?, color = ? WHERE id = ?`, in.Name, in.Icon, in.Color, id)
	if isDuplicate(err) {
		return fmt.Errorf("there is already a tag named %q", in.Name)
	}
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errNotFound
	}
	Changed.Broadcast(Change{What: "tags"})
	return nil
}

// Delete removes a tag from the list and from its posts. The posts stay.
func (t *Tags) Delete(id string) error {
	defer t.s.read()()
	if _, err := t.s.db.Exec(`DELETE FROM tags WHERE id = ?`, id); err != nil {
		return err
	}
	Changed.Broadcast(Change{What: "tags"})
	return nil
}

// Reorder sets the order of the tag list.
func (t *Tags) Reorder(ids []string) error {
	defer t.s.read()()
	tx, err := t.s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for i, id := range ids {
		if _, err := tx.Exec(`UPDATE tags SET position = ? WHERE id = ?`, i, id); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	Changed.Broadcast(Change{What: "tags"})
	return nil
}

// ---- Posts ----

// Posts manages the feed.
type Posts struct{ s *Store }

// Counts returns how many posts there are, and how many have no tag.
func (p *Posts) Counts() (Counts, error) {
	defer p.s.read()()
	var c Counts
	err := p.s.db.QueryRow(`SELECT COUNT(*),
		COALESCE(SUM(NOT EXISTS (SELECT 1 FROM post_tags pt WHERE pt.post_id = posts.id)), 0)
		FROM posts WHERE deleted_at IS NULL`).Scan(&c.All, &c.Untagged)
	return c, err
}

// List returns a page of posts, newest first.
func (p *Posts) List(q Query) (FeedPage, error) {
	defer p.s.read()()
	if q.Limit <= 0 || q.Limit > 200 {
		q.Limit = 50
	}
	where := []string{"p.deleted_at IS NULL"}
	args := []any{}
	switch q.View {
	case "", "all":
	case "untagged":
		where = append(where, "NOT EXISTS (SELECT 1 FROM post_tags pt WHERE pt.post_id = p.id)")
	default:
		where = append(where, "EXISTS (SELECT 1 FROM post_tags pt WHERE pt.post_id = p.id AND pt.tag_id = ?)")
		args = append(args, q.View)
	}
	if s := strings.TrimSpace(q.Search); s != "" {
		esc := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
		where = append(where, `(p.body LIKE ? ESCAPE '\' OR EXISTS (SELECT 1 FROM attachments a WHERE a.post_id = p.id AND a.name LIKE ? ESCAPE '\'))`)
		args = append(args, "%"+esc+"%", "%"+esc+"%")
	}
	if q.BeforeTime > 0 {
		where = append(where, "(p.created_at < ? OR (p.created_at = ? AND p.id < ?))")
		args = append(args, q.BeforeTime, q.BeforeTime, q.BeforeID)
	}
	args = append(args, q.Limit+1)
	rows, err := p.s.db.Query(`SELECT p.id, p.body, p.created_at FROM posts p WHERE `+
		strings.Join(where, " AND ")+` ORDER BY p.created_at DESC, p.id DESC LIMIT ?`, args...)
	if err != nil {
		return FeedPage{}, err
	}
	page := FeedPage{Posts: []Post{}}
	for rows.Next() {
		var x Post
		if err := rows.Scan(&x.ID, &x.Body, &x.CreatedAt); err != nil {
			rows.Close()
			return FeedPage{}, err
		}
		x.Tags, x.Attachments = []string{}, []Attachment{}
		page.Posts = append(page.Posts, x)
	}
	rows.Close()
	if len(page.Posts) > q.Limit {
		page.Posts, page.HasMore = page.Posts[:q.Limit], true
	}
	if err := p.s.fill(page.Posts); err != nil {
		return FeedPage{}, err
	}
	return page, nil
}

// fill loads the tags and attachments of posts.
func (s *Store) fill(posts []Post) error {
	if len(posts) == 0 {
		return nil
	}
	ids := make([]any, len(posts))
	at := map[int64]int{}
	for i, x := range posts {
		ids[i] = x.ID
		at[x.ID] = i
	}
	in := placeholders(len(ids))
	rows, err := s.db.Query(`SELECT pt.post_id, pt.tag_id FROM post_tags pt JOIN tags t ON t.id = pt.tag_id
		WHERE pt.post_id IN (`+in+`) ORDER BY t.position`, ids...)
	if err != nil {
		return err
	}
	for rows.Next() {
		var pid int64
		var tid string
		if err := rows.Scan(&pid, &tid); err != nil {
			rows.Close()
			return err
		}
		posts[at[pid]].Tags = append(posts[at[pid]].Tags, tid)
	}
	rows.Close()
	rows, err = s.db.Query(`SELECT post_id, id, kind, name, mime, size, file, text FROM attachments
		WHERE post_id IN (`+in+`) ORDER BY position`, ids...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var pid int64
		var a Attachment
		var file string
		if err := rows.Scan(&pid, &a.ID, &a.Kind, &a.Name, &a.Mime, &a.Size, &file, &a.Text); err != nil {
			return err
		}
		a.URL = attachmentURL(file)
		posts[at[pid]].Attachments = append(posts[at[pid]].Attachments, a)
	}
	return rows.Err()
}

// Create publishes a post with its tags and the attachments the composer
// added.
func (p *Posts) Create(in NewPost) (Post, error) {
	defer p.s.read()()
	body := strings.TrimSpace(in.Body)
	if body == "" && len(in.Attachments) == 0 {
		return Post{}, errors.New("a post needs some text or an attachment")
	}
	if utf8.RuneCountInString(body) > maxBody {
		return Post{}, fmt.Errorf("posts are %d characters at most", maxBody)
	}
	tx, err := p.s.db.Begin()
	if err != nil {
		return Post{}, err
	}
	defer tx.Rollback()
	now := nowMs()
	res, err := tx.Exec(`INSERT INTO posts (body, created_at, updated_at) VALUES (?, ?, ?)`, body, now, now)
	if err != nil {
		return Post{}, err
	}
	id, _ := res.LastInsertId()
	if err := setTags(tx, id, in.Tags); err != nil {
		return Post{}, err
	}
	for i, aid := range in.Attachments {
		if _, err := tx.Exec(`UPDATE attachments SET post_id = ?, position = ? WHERE id = ? AND post_id IS NULL`, id, i, aid); err != nil {
			return Post{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Post{}, err
	}
	posts := []Post{{ID: id, Body: body, CreatedAt: now, Tags: []string{}, Attachments: []Attachment{}}}
	if err := p.s.fill(posts); err != nil {
		return Post{}, err
	}
	Changed.Broadcast(Change{What: "posts"})
	return posts[0], nil
}

func setTags(tx *sql.Tx, postID int64, tags []string) error {
	if _, err := tx.Exec(`DELETE FROM post_tags WHERE post_id = ?`, postID); err != nil {
		return err
	}
	for _, t := range tags {
		if _, err := tx.Exec(`INSERT OR IGNORE INTO post_tags (post_id, tag_id) SELECT ?, id FROM tags WHERE id = ?`, postID, t); err != nil {
			return err
		}
	}
	return nil
}

// Update replaces a post's text, tags and attachments with what the edit
// form sends: Attachments lists, in order, those it keeps and those added
// while editing. The ones it leaves out go back to being unattached, and
// Cleanup removes them with their files the next time Tori starts.
func (p *Posts) Update(id int64, in NewPost) (Post, error) {
	defer p.s.read()()
	body := strings.TrimSpace(in.Body)
	if body == "" && len(in.Attachments) == 0 {
		return Post{}, errors.New("a post needs some text or an attachment")
	}
	if utf8.RuneCountInString(body) > maxBody {
		return Post{}, fmt.Errorf("posts are %d characters at most", maxBody)
	}
	tx, err := p.s.db.Begin()
	if err != nil {
		return Post{}, err
	}
	defer tx.Rollback()
	post := Post{ID: id, Body: body, Tags: []string{}, Attachments: []Attachment{}}
	err = tx.QueryRow(`UPDATE posts SET body = ?, updated_at = ? WHERE id = ? AND deleted_at IS NULL RETURNING created_at`,
		body, nowMs(), id).Scan(&post.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Post{}, errors.New("this post was deleted")
	}
	if err != nil {
		return Post{}, err
	}
	if err := setTags(tx, id, in.Tags); err != nil {
		return Post{}, err
	}
	if _, err := tx.Exec(`UPDATE attachments SET post_id = NULL WHERE post_id = ?`, id); err != nil {
		return Post{}, err
	}
	for i, aid := range in.Attachments {
		if _, err := tx.Exec(`UPDATE attachments SET post_id = ?, position = ? WHERE id = ? AND post_id IS NULL`, id, i, aid); err != nil {
			return Post{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Post{}, err
	}
	posts := []Post{post}
	if err := p.s.fill(posts); err != nil {
		return Post{}, err
	}
	Changed.Broadcast(Change{What: "posts"})
	return posts[0], nil
}

// Delete moves a post to the trash, from which Restore brings it back. The
// trash empties itself an hour later, the next time Tori starts.
func (p *Posts) Delete(id int64) error {
	defer p.s.read()()
	if _, err := p.s.db.Exec(`UPDATE posts SET deleted_at = ? WHERE id = ?`, nowMs(), id); err != nil {
		return err
	}
	Changed.Broadcast(Change{What: "posts"})
	return nil
}

// Restore brings back a deleted post.
func (p *Posts) Restore(id int64) error {
	defer p.s.read()()
	if _, err := p.s.db.Exec(`UPDATE posts SET deleted_at = NULL WHERE id = ?`, id); err != nil {
		return err
	}
	Changed.Broadcast(Change{What: "posts"})
	return nil
}

// ---- Attachments ----

// Files stores what the composer attaches, before it is posted.
type Files struct{ s *Store }

// Add saves a file the user attached or pasted, and returns it for the
// composer to show.
func (f *Files) Add(name string, mimeType string, data []byte) (Attachment, error) {
	defer f.s.read()()
	if len(data) > maxUpload {
		return Attachment{}, fmt.Errorf("attachments are %d MB at most", maxUpload>>20)
	}
	name = filepath.Base(strings.TrimSpace(name))
	if name == "" || name == "." || name == "/" {
		name = "file"
	}
	ext := strings.ToLower(filepath.Ext(name))
	if mimeType == "" {
		mimeType = mime.TypeByExtension(ext)
	}
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	kind := KindFile
	if strings.HasPrefix(mimeType, "image/") {
		kind = KindImage
	}
	id := newID("a")
	file := id + ext
	if err := os.WriteFile(filepath.Join(f.s.files, file), data, 0o644); err != nil {
		return Attachment{}, err
	}
	a := Attachment{ID: id, Kind: kind, Name: name, Mime: mimeType, Size: int64(len(data)), URL: attachmentURL(file)}
	if _, err := f.s.db.Exec(`INSERT INTO attachments (id, kind, name, mime, size, file, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		a.ID, a.Kind, a.Name, a.Mime, a.Size, file, nowMs()); err != nil {
		os.Remove(filepath.Join(f.s.files, file))
		return Attachment{}, err
	}
	return a, nil
}

// AddText keeps a long pasted text as an attachment, as chat apps do.
func (f *Files) AddText(text string) (Attachment, error) {
	defer f.s.read()()
	if len(text) > maxUpload {
		return Attachment{}, errors.New("the pasted text is too long")
	}
	a := Attachment{ID: newID("a"), Kind: KindText, Name: "Pasted text", Mime: "text/plain", Size: int64(len(text)), Text: text}
	_, err := f.s.db.Exec(`INSERT INTO attachments (id, kind, name, mime, size, text, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		a.ID, a.Kind, a.Name, a.Mime, a.Size, a.Text, nowMs())
	return a, err
}

// Open opens an attachment's file with its default application.
func (f *Files) Open(id string) error {
	defer f.s.read()()
	var file string
	if err := f.s.db.QueryRow(`SELECT file FROM attachments WHERE id = ?`, id).Scan(&file); err != nil {
		return err
	}
	if file == "" {
		return errors.New("this attachment has no file")
	}
	return mygo.Shell.OpenPath(filepath.Join(f.s.files, file))
}

// Discard removes an attachment the user took out of the composer.
func (f *Files) Discard(id string) error {
	defer f.s.read()()
	var file string
	err := f.s.db.QueryRow(`SELECT file FROM attachments WHERE id = ? AND post_id IS NULL`, id).Scan(&file)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := f.s.db.Exec(`DELETE FROM attachments WHERE id = ?`, id); err != nil {
		return err
	}
	if file != "" {
		os.Remove(filepath.Join(f.s.files, file))
	}
	return nil
}
