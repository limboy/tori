package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"
)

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
	// Width and Height are a video's frame size in pixels, 0 until known.
	Width  int `json:"width,omitempty"`
	Height int `json:"height,omitempty"`
}

// Post is one post of the feed.
type Post struct {
	ID string `json:"id"`
	// Title makes the post an article: long-form text, read on its own page.
	// A plain post has none.
	Title string `json:"title,omitempty"`
	// Author is the agent that wrote the post, as a reply to a post that
	// mentioned it; "" for the user's own posts.
	Author string `json:"author,omitempty"`
	// Body is the post's text, in light Markdown.
	Body string `json:"body"`
	// CreatedAt is in milliseconds since the Unix epoch.
	CreatedAt   int64        `json:"createdAt"`
	Favorite    bool         `json:"favorite"`
	Pinned      bool         `json:"pinned"`
	Attachments []Attachment `json:"attachments"`
	// ReplyTo is the post this one replies to: "" for none, "deleted" for
	// one that was removed for good.
	ReplyTo string `json:"replyTo"`
	// Ref is the post ReplyTo names, to show with this one. It is missing
	// when that post was deleted.
	Ref *Post `json:"ref,omitempty"`
	// Links are the other posts this one links to, tori://post/<id>, in the
	// order it names them, to show as cards with it; those deleted are left
	// out.
	Links []Post `json:"links,omitempty"`
	// Replies counts the replies to this post.
	Replies int `json:"replies"`
}

// NewPost is what the composer, or the article editor, sends. ReplyTo only
// counts when the post is created: an edit keeps what the post replied to.
// Title, given when it is created, makes the post an article, and an
// article's edits must keep one; a plain post's edits ignore it.
type NewPost struct {
	Title       string   `json:"title"`
	Body        string   `json:"body"`
	Attachments []string `json:"attachments"`
	ReplyTo     string   `json:"replyTo"`
}

// Query selects a page of the feed.
type Query struct {
	// View is "all", "activities" (no replies), "posts" (top-level posts only),
	// "articles", "favorites", "tasks", "trash", or "thread:<post ID>" for that post's conversation.
	View   string `json:"view"`
	Search string `json:"search"`
	// From and To, in milliseconds since the Unix epoch, keep posts written
	// at or after From and before To; zero leaves that end open.
	From int64 `json:"from"`
	To   int64 `json:"to"`
	// BeforeTime, BeforeID and BeforePinned, from the oldest post of the
	// previous page, ask for older posts; zero/empty/false asks for the
	// newest. Pinned posts come first, newest first among themselves.
	BeforeTime   int64  `json:"beforeTime"`
	BeforeID     string `json:"beforeID"`
	BeforePinned bool   `json:"beforePinned"`
	Limit        int    `json:"limit"`
}

// FeedPage is a page of the feed, newest first.
type FeedPage struct {
	Posts   []Post `json:"posts"`
	HasMore bool   `json:"hasMore"`
	// Root is the post that started a thread, for a thread's view: the
	// conversation is it and the replies under it.
	Root string `json:"root,omitempty"`
}

// Counts are the numbers beside the built-in views.
type Counts struct {
	// All counts posts and articles; Posts and Articles each.
	// Posts leaves out comments and replies.
	All int `json:"all"`
	// Activities counts only top-level posts and articles.
	Activities int `json:"activities"`
	Posts      int `json:"posts"`
	Articles   int `json:"articles"`
	Favorites  int `json:"favorites"`
	// Tasks counts the open tasks, not the posts that hold them.
	Tasks int `json:"tasks"`
	Trash int `json:"trash"`
}

// Change tells every window what changed, so that it reloads.
type Change struct {
	What string `json:"what"` // "posts", "library", …
}

// Changed is broadcast after every change to the data.
var Changed = mygo.NewEvent[Change]("tori:changed")

// onLocalChange runs after posts change on this Mac; main points it at the
// cloud worker.
var onLocalChange = func() {}

// postsChanged has every window reload after a change made on this Mac, and
// has iCloud sync upload it soon.
func postsChanged() {
	Changed.Broadcast(Change{What: "posts"})
	onLocalChange()
}

const maxBody = 10000

// An article's text can be much longer than a post's, and its title is one line.
const maxArticleBody = 100000
const maxTitle = 200
const maxUpload = 50 << 20

// ---- Posts ----

// Posts manages the feed.
type Posts struct{ s *Store }

// Counts returns the number of posts in each built-in view.
func (p *Posts) Counts() (Counts, error) {
	defer p.s.read()()
	var c Counts
	err := p.s.db.QueryRow(`SELECT COUNT(*),
		COUNT(*) FILTER (WHERE reply_to IS NULL),
		COALESCE(SUM(title = '' AND reply_to IS NULL), 0),
		COALESCE(SUM(title != ''), 0),
		COALESCE(SUM(favorite), 0),
		COALESCE(SUM(CASE WHEN `+mayHaveTasks+` THEN open_tasks(body) END), 0),
		(SELECT COUNT(*) FROM posts p WHERE `+inTrash+`)
		FROM posts WHERE deleted_at IS NULL AND purged_at IS NULL`).Scan(&c.All, &c.Activities, &c.Posts, &c.Articles, &c.Favorites, &c.Tasks, &c.Trash)
	return c, err
}

// inTrash selects, of posts as p, those the trash shows: the deleted ones.
const inTrash = `p.deleted_at IS NOT NULL AND p.purged_at IS NULL`

// List returns a page of posts, newest first.
func (p *Posts) List(q Query) (FeedPage, error) {
	defer p.s.read()()
	if q.Limit <= 0 || q.Limit > 200 {
		q.Limit = 50
	}
	view := q.View
	if view == "activities" && strings.TrimSpace(q.Search) != "" {
		// Searching Activities includes comments and replies, not just the
		// top-level posts and articles the view lists.
		view = "all"
	}
	where, args, err := p.s.viewWhere(view)
	if err != nil {
		return FeedPage{}, err
	}
	if s := strings.TrimSpace(q.Search); s != "" {
		esc := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
		where = append(where, `(p.body LIKE ? ESCAPE '\' OR p.title LIKE ? ESCAPE '\' OR EXISTS (SELECT 1 FROM attachments a WHERE a.post_id = p.id AND a.deleted_at IS NULL AND a.name LIKE ? ESCAPE '\'))`)
		args = append(args, "%"+esc+"%", "%"+esc+"%", "%"+esc+"%")
	}
	if q.From > 0 {
		where = append(where, "p.created_at >= ?")
		args = append(args, q.From)
	}
	if q.To > 0 {
		where = append(where, "p.created_at < ?")
		args = append(args, q.To)
	}
	order := `p.created_at DESC, p.id DESC`
	pinnedFirst := view != "trash" && !strings.HasPrefix(view, "thread:")
	if pinnedFirst {
		order = `p.pinned DESC, p.created_at DESC, p.id DESC`
		if q.BeforeTime > 0 {
			where = append(where, `(p.pinned < ? OR (p.pinned = ? AND (p.created_at < ? OR (p.created_at = ? AND p.id < ?))))`)
			beforePinned := 0
			if q.BeforePinned {
				beforePinned = 1
			}
			args = append(args, beforePinned, beforePinned, q.BeforeTime, q.BeforeTime, q.BeforeID)
		}
	} else if q.BeforeTime > 0 {
		where = append(where, "(p.created_at < ? OR (p.created_at = ? AND p.id < ?))")
		args = append(args, q.BeforeTime, q.BeforeTime, q.BeforeID)
	}
	args = append(args, q.Limit+1)
	list, err := scanPosts(p.s.db.Query(`SELECT `+postCols+` FROM posts p WHERE `+
		strings.Join(where, " AND ")+` ORDER BY `+order+` LIMIT ?`, args...))
	if err != nil {
		return FeedPage{}, err
	}
	page := FeedPage{Posts: list}
	if root, ok, _ := p.s.threadOf(q.View); ok {
		page.Root = root
	}
	if len(page.Posts) > q.Limit {
		page.Posts, page.HasMore = page.Posts[:q.Limit], true
	}
	if err := p.s.fill(page.Posts); err != nil {
		return FeedPage{}, err
	}
	return page, nil
}

// viewWhere is the condition, on posts as p, that selects a view's posts:
// "all", "activities", "posts", "articles", "favorites", "tasks", "trash", or
// "thread:<post ID>". Any other view has no posts.
func (s *Store) viewWhere(view string) ([]string, []any, error) {
	if view == "trash" {
		return []string{inTrash}, nil, nil
	}
	where := []string{"p.deleted_at IS NULL", "p.purged_at IS NULL"}
	switch view {
	case "", "all":
	case "activities":
		where = append(where, "p.reply_to IS NULL")
	case "posts":
		where = append(where, "p.title = ''", "p.reply_to IS NULL")
	case "articles":
		where = append(where, "p.title != ''")
	case "favorites":
		where = append(where, "p.favorite = 1")
	case "tasks":
		where = append(where, "p."+mayHaveTasks+" AND open_tasks(p.body) > 0")
	default:
		if root, ok, err := s.threadOf(view); ok || err != nil {
			if err != nil {
				return nil, nil, err
			}
			// The post that started it and every reply under it.
			where = append(where, `p.id IN (WITH RECURSIVE t(id) AS (`+threadTree+`) SELECT id FROM t)`)
			return where, []any{root}, nil
		}
		where = append(where, "0")
	}
	return where, nil, nil
}

// threadTree, with a thread's root as its argument, is the recursive query
// for the posts of its conversation: the root and every reply under it,
// deleted ones among them, so that the replies under those still count.
const threadTree = `SELECT ? UNION SELECT c.id FROM posts c JOIN t ON c.reply_to = t.id WHERE c.purged_at IS NULL`

// DayCount is how many posts were written on a day.
type DayCount struct {
	// Day is the date in local time, as "2006-01-02".
	Day   string `json:"day"`
	Count int    `json:"count"`
}

// Days counts a view's posts by the day they were written, in local time,
// oldest first, for the sidebar's activity heatmap.
func (p *Posts) Days(view string) ([]DayCount, error) {
	defer p.s.read()()
	where, args, err := p.s.viewWhere(view)
	if err != nil {
		return nil, err
	}
	rows, err := p.s.db.Query(`SELECT p.created_at FROM posts p WHERE `+strings.Join(where, " AND ")+` ORDER BY p.created_at`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	days := []DayCount{}
	for rows.Next() {
		var ms int64
		if err := rows.Scan(&ms); err != nil {
			return nil, err
		}
		day := time.UnixMilli(ms).Local().Format(time.DateOnly)
		if n := len(days); n > 0 && days[n-1].Day == day {
			days[n-1].Count++
		} else {
			days = append(days, DayCount{Day: day, Count: 1})
		}
	}
	return days, rows.Err()
}

// postCols are the columns scanPosts reads, of posts as p.
const postCols = `p.id, p.title, p.body, p.created_at, COALESCE(p.reply_to, ''), p.favorite, p.pinned, p.author`

// scanPosts reads the rows of a query for postCols.
func scanPosts(rows *sql.Rows, err error) ([]Post, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Post{}
	for rows.Next() {
		x := Post{Attachments: []Attachment{}}
		if err := rows.Scan(&x.ID, &x.Title, &x.Body, &x.CreatedAt, &x.ReplyTo, &x.Favorite, &x.Pinned, &x.Author); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// threadOf is the post that started the thread a "thread:<post ID>" view
// shows; ok is false for any other view.
func (s *Store) threadOf(view string) (root string, ok bool, err error) {
	id, ok := strings.CutPrefix(view, "thread:")
	if !ok {
		return "", false, nil
	}
	if !validPostID(id) {
		return "", true, errors.New("no such thread")
	}
	root, err = s.threadRoot(id)
	return root, true, err
}

// threadRoot follows replies up from a post to the one that started its
// thread, through deleted posts too.
func (s *Store) threadRoot(id string) (string, error) {
	for seen := map[string]bool{}; !seen[id]; {
		seen[id] = true
		var parent string
		err := s.db.QueryRow(`SELECT COALESCE(reply_to, '') FROM posts WHERE id = ? AND purged_at IS NULL`, id).Scan(&parent)
		if errors.Is(err, sql.ErrNoRows) || err == nil && (parent == "" || parent == deletedRef) {
			break
		}
		if err != nil {
			return "", err
		}
		id = parent
	}
	return id, nil
}

// fill loads the attachments and reply counts of posts, and
// the posts they reply to and link to.
func (s *Store) fill(posts []Post) error {
	if err := s.fillOwn(posts); err != nil {
		return err
	}
	var ids []any
	seen := map[string]bool{}
	add := func(id string) {
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	links := make([][]string, len(posts))
	for i, x := range posts {
		if x.ReplyTo != "" && x.ReplyTo != deletedRef {
			add(x.ReplyTo)
		}
		for _, id := range postLinks(x.Body) {
			if id != x.ID {
				links[i] = append(links[i], id)
				add(id)
			}
		}
	}
	if len(ids) == 0 {
		return nil
	}
	refs, err := scanPosts(s.db.Query(`SELECT `+postCols+` FROM posts p
		WHERE p.deleted_at IS NULL AND p.purged_at IS NULL AND p.id IN (`+placeholders(len(ids))+`)`, ids...))
	if err != nil {
		return err
	}
	if err := s.fillOwn(refs); err != nil {
		return err
	}
	byID := map[string]*Post{}
	for i := range refs {
		byID[refs[i].ID] = &refs[i]
	}
	for i := range posts {
		posts[i].Ref = byID[posts[i].ReplyTo]
		for _, id := range links[i] {
			if r := byID[id]; r != nil {
				posts[i].Links = append(posts[i].Links, *r)
			}
		}
	}
	return nil
}

// fillOwn loads what fill does but the posts referred to.
func (s *Store) fillOwn(posts []Post) error {
	if len(posts) == 0 {
		return nil
	}
	ids := make([]any, len(posts))
	at := map[string]int{}
	for i, x := range posts {
		ids[i] = x.ID
		at[x.ID] = i
	}
	in := placeholders(len(ids))
	rows, err := s.db.Query(`SELECT post_id, id, kind, name, mime, size, file, text, width, height FROM attachments
		WHERE deleted_at IS NULL AND post_id IN (`+in+`) ORDER BY position`, ids...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var pid string
		var a Attachment
		var file string
		if err := rows.Scan(&pid, &a.ID, &a.Kind, &a.Name, &a.Mime, &a.Size, &file, &a.Text, &a.Width, &a.Height); err != nil {
			return err
		}
		a.URL = attachmentURL(file)
		posts[at[pid]].Attachments = append(posts[at[pid]].Attachments, a)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	rows, err = s.db.Query(`SELECT reply_to, COUNT(*) FROM posts
		WHERE deleted_at IS NULL AND purged_at IS NULL AND reply_to IN (`+in+`) GROUP BY reply_to`, ids...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var pid string
		var n int
		if err := rows.Scan(&pid, &n); err != nil {
			return err
		}
		posts[at[pid]].Replies = n
	}
	return rows.Err()
}

// cleanTitle is an article's title as it is kept: one line, trimmed.
func cleanTitle(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// checkPost checks what a post or an article (one with a title) would hold.
func checkPost(title, body string, attachments int) error {
	if title == "" {
		if body == "" && attachments == 0 {
			return errors.New("a post needs some text or an attachment")
		}
		if utf8.RuneCountInString(body) > maxBody {
			return fmt.Errorf("posts are %d characters at most", maxBody)
		}
		return nil
	}
	if utf8.RuneCountInString(title) > maxTitle {
		return fmt.Errorf("titles are %d characters at most", maxTitle)
	}
	if utf8.RuneCountInString(body) > maxArticleBody {
		return fmt.Errorf("articles are %d characters at most", maxArticleBody)
	}
	return nil
}

// target checks the post a new post replies to.
func target(tx *sql.Tx, id string) (string, error) {
	var found int
	err := tx.QueryRow(`SELECT 1 FROM posts WHERE id = ? AND deleted_at IS NULL AND purged_at IS NULL`, id).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return "", errors.New("that post was deleted")
	}
	if err != nil {
		return "", err
	}
	return id, nil
}

// Create publishes a post with the attachments the composer
// added. In the app, agents it mentions, or the agent whose post it
// replies to, then write their replies.
func (p *Posts) Create(in NewPost) (Post, error) {
	defer p.s.read()()
	tx, err := p.s.db.Begin()
	if err != nil {
		return Post{}, err
	}
	defer tx.Rollback()
	post, err := p.s.insertPost(tx, in, "")
	if err != nil {
		return Post{}, err
	}
	if err := tx.Commit(); err != nil {
		return Post{}, err
	}
	posts := []Post{post}
	if err := p.s.fill(posts); err != nil {
		return Post{}, err
	}
	postsChanged()
	// Register the runs before a library switch can take the write lock.
	if p.s.agents != nil {
		p.s.agents.onPost(posts[0])
	}
	return posts[0], nil
}

// insertPost writes a post and its associations in the caller's transaction.
func (s *Store) insertPost(tx *sql.Tx, in NewPost, author string) (Post, error) {
	title, body := cleanTitle(in.Title), strings.TrimSpace(in.Body)
	if err := checkPost(title, body, len(in.Attachments)); err != nil {
		return Post{}, err
	}
	if title != "" && in.ReplyTo != "" {
		return Post{}, errors.New("an article can't be a reply")
	}
	var replyTo sql.NullString
	if in.ReplyTo != "" {
		id, err := target(tx, in.ReplyTo)
		if err != nil {
			return Post{}, err
		}
		replyTo = sql.NullString{String: id, Valid: true}
	}
	now := nowMs()
	id := newIDAt("p", now)
	hlc, err := nextHLC(tx, s.deviceID, now)
	if err != nil {
		return Post{}, err
	}
	if _, err := tx.Exec(`INSERT INTO posts (id, title, body, created_at, updated_at, reply_to, author, hlc, sync_state) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1)`,
		id, title, body, now, now, replyTo, author, hlc); err != nil {
		return Post{}, err
	}
	for i, aid := range in.Attachments {
		if _, err := tx.Exec(`UPDATE attachments SET post_id = ?, position = ?, updated_at = ?, hlc = ?, sync_state = 1 WHERE id = ? AND post_id IS NULL AND deleted_at IS NULL`,
			id, i, now, hlc, aid); err != nil {
			return Post{}, err
		}
	}
	return Post{ID: id, Title: title, Author: author, Body: body, CreatedAt: now, Attachments: []Attachment{},
		ReplyTo: replyTo.String}, nil
}

// Update replaces a post's text and attachments with what the edit
// form sends: Attachments lists, in order, those it keeps and those added
// while editing. The ones it leaves out go back to being unattached, and
// Cleanup removes them with their files the next time Tori starts.
func (p *Posts) Update(id string, in NewPost) (Post, error) {
	defer p.s.read()()
	body := strings.TrimSpace(in.Body)
	tx, err := p.s.db.Begin()
	if err != nil {
		return Post{}, err
	}
	defer tx.Rollback()
	// A post stays a post and an article an article.
	var was string
	err = tx.QueryRow(`SELECT title FROM posts WHERE id = ? AND deleted_at IS NULL AND purged_at IS NULL`, id).Scan(&was)
	if errors.Is(err, sql.ErrNoRows) {
		return Post{}, errors.New("this post was deleted")
	}
	if err != nil {
		return Post{}, err
	}
	title := ""
	if was != "" {
		if title = cleanTitle(in.Title); title == "" {
			return Post{}, errors.New("an article needs a title")
		}
	}
	if err := checkPost(title, body, len(in.Attachments)); err != nil {
		return Post{}, err
	}
	now := nowMs()
	hlc, err := nextHLC(tx, p.s.deviceID, now)
	if err != nil {
		return Post{}, err
	}
	post := Post{ID: id, Title: title, Body: body, Attachments: []Attachment{}}
	if err := tx.QueryRow(`UPDATE posts SET title = ?, body = ?, updated_at = ?, hlc = ?, sync_state = 1 WHERE id = ?
		RETURNING created_at, COALESCE(reply_to, ''), favorite, pinned, author`,
		title, body, now, hlc, id).Scan(&post.CreatedAt, &post.ReplyTo, &post.Favorite, &post.Pinned, &post.Author); err != nil {
		return Post{}, err
	}

	// Load current attachments on this post.
	rows, err := tx.Query(`SELECT id, position FROM attachments WHERE post_id = ? AND deleted_at IS NULL`, id)
	if err != nil {
		return Post{}, err
	}
	currentPos := map[string]int{}
	for rows.Next() {
		var aid string
		var pos int
		if err := rows.Scan(&aid, &pos); err != nil {
			rows.Close()
			return Post{}, err
		}
		currentPos[aid] = pos
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return Post{}, err
	}
	rows.Close()

	// Filter incoming attachment IDs to those already on this post or unattached.
	var desired []string
	desiredSet := map[string]bool{}
	if len(in.Attachments) > 0 {
		var toCheck []any
		seenIn := map[string]bool{}
		for _, aid := range in.Attachments {
			if aid == "" || seenIn[aid] {
				continue
			}
			seenIn[aid] = true
			if _, ok := currentPos[aid]; !ok {
				toCheck = append(toCheck, aid)
			}
		}
		attachable := map[string]bool{}
		for i := 0; i < len(toCheck); i += 500 {
			chunk := toCheck[i:min(i+500, len(toCheck))]
			r, err := tx.Query(`SELECT id FROM attachments WHERE post_id IS NULL AND deleted_at IS NULL AND id IN (`+placeholders(len(chunk))+`)`, chunk...)
			if err != nil {
				return Post{}, err
			}
			for r.Next() {
				var aid string
				if err := r.Scan(&aid); err != nil {
					r.Close()
					return Post{}, err
				}
				attachable[aid] = true
			}
			if err := r.Err(); err != nil {
				r.Close()
				return Post{}, err
			}
			r.Close()
		}
		for _, aid := range in.Attachments {
			if desiredSet[aid] {
				continue
			}
			if _, ok := currentPos[aid]; ok || attachable[aid] {
				desiredSet[aid] = true
				desired = append(desired, aid)
			}
		}
	}

	for aid := range currentPos {
		if !desiredSet[aid] {
			if _, err := tx.Exec(`UPDATE attachments SET post_id = NULL, updated_at = ?, hlc = ?, sync_state = 1 WHERE id = ?`,
				now, hlc, aid); err != nil {
				return Post{}, err
			}
		}
	}
	for i, aid := range desired {
		oldPos, wasAttached := currentPos[aid]
		if wasAttached && oldPos == i {
			continue
		}
		if _, err := tx.Exec(`UPDATE attachments SET post_id = ?, position = ?, updated_at = ?, hlc = ?, sync_state = 1 WHERE id = ? AND (post_id IS NULL OR post_id = ?) AND deleted_at IS NULL`,
			id, i, now, hlc, aid, id); err != nil {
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
	postsChanged()
	return posts[0], nil
}

// taskRe matches a task's line, "- [ ] text" or "1. [x] text", around the
// character that says whether it is done.
var taskRe = regexp.MustCompile(`^(\s*(?:[-*•]|\d+[.)])\s+\[)[ xX](\](?:\s|$))`)

// mayHaveTasks is true of a body, as body, that might hold an open task: a
// cheap test before open_tasks parses it.
const mayHaveTasks = `body LIKE '%[ ]%'`

// openTasks counts the tasks a post's text has left to tick, as the timeline
// shows them: those in code blocks are code. SQL has it as open_tasks(body).
func openTasks(body string) int {
	n := 0
	for _, t := range parseTasks(body) {
		if !t.Done {
			n++
		}
	}
	return n
}

// SetTask ticks or unticks the task on a line of a post's text, counting
// from 0, as the post shows it.
func (p *Posts) SetTask(id string, line int, done bool) (Post, error) {
	defer p.s.read()()
	tx, err := p.s.db.Begin()
	if err != nil {
		return Post{}, err
	}
	defer tx.Rollback()
	var body string
	err = tx.QueryRow(`SELECT body FROM posts WHERE id = ? AND deleted_at IS NULL AND purged_at IS NULL`, id).Scan(&body)
	if errors.Is(err, sql.ErrNoRows) {
		return Post{}, errors.New("this post was deleted")
	}
	if err != nil {
		return Post{}, err
	}
	lines := strings.Split(body, "\n")
	if line < 0 || line >= len(lines) || !taskRe.MatchString(lines[line]) {
		return Post{}, errors.New("this post changed; try again")
	}
	mark := " "
	if done {
		mark = "x"
	}
	lines[line] = taskRe.ReplaceAllString(lines[line], "${1}"+mark+"${2}")
	now := nowMs()
	hlc, err := nextHLC(tx, p.s.deviceID, now)
	if err != nil {
		return Post{}, err
	}
	post := Post{ID: id, Body: strings.Join(lines, "\n"), Attachments: []Attachment{}}
	if err := tx.QueryRow(`UPDATE posts SET body = ?, updated_at = ?, hlc = ?, sync_state = 1 WHERE id = ?
		RETURNING title, created_at, COALESCE(reply_to, ''), favorite, pinned, author`,
		post.Body, now, hlc, id).Scan(&post.Title, &post.CreatedAt, &post.ReplyTo, &post.Favorite, &post.Pinned, &post.Author); err != nil {
		return Post{}, err
	}
	if err := tx.Commit(); err != nil {
		return Post{}, err
	}
	posts := []Post{post}
	if err := p.s.fill(posts); err != nil {
		return Post{}, err
	}
	postsChanged()
	return posts[0], nil
}

// SetFavorite adds a post to Favorites or removes it.
func (p *Posts) SetFavorite(id string, favorite bool) error {
	return p.setFlag(id, "favorite", favorite)
}

// SetPinned pins a post or article to the top of the timeline, or unpins it.
func (p *Posts) SetPinned(id string, pinned bool) error {
	return p.setFlag(id, "pinned", pinned)
}

// setFlag updates favorite or pinned on an active post, touching only the
// comment and pin fields, never the content.
func (p *Posts) setFlag(id, column string, value bool) error {
	if column != "favorite" && column != "pinned" {
		return errors.New("unknown post flag")
	}
	defer p.s.read()()
	tx, err := p.s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var current bool
	var replyTo string
	err = tx.QueryRow(`SELECT `+column+`, COALESCE(reply_to, '') FROM posts WHERE id = ? AND deleted_at IS NULL AND purged_at IS NULL`, id).Scan(&current, &replyTo)
	if errors.Is(err, sql.ErrNoRows) {
		return errNotFound
	}
	if err != nil {
		return err
	}
	if column == "pinned" && value && replyTo != "" {
		return errors.New("only posts and articles can be pinned")
	}
	if current == value {
		return nil
	}
	now := nowMs()
	hlc, err := nextHLC(tx, p.s.deviceID, now)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE posts SET `+column+` = ?, updated_at = ?, hlc = ?, sync_state = 1 WHERE id = ?`, value, now, hlc, id); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	postsChanged()
	return nil
}

// Delete moves a post to the trash, from which Restore brings it back. The
// trash keeps it for 30 days (trashDays), until Tori starts after that.
// Replies stay, and show it was deleted.
func (p *Posts) Delete(id string) error {
	defer p.s.read()()
	tx, err := p.s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := nowMs()
	hlc, err := nextHLC(tx, p.s.deviceID, now)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE posts SET deleted_at = ?, updated_at = ?, hlc = ?, sync_state = 1 WHERE id = ? AND deleted_at IS NULL AND purged_at IS NULL`,
		now, now, hlc, id); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	postsChanged()
	return nil
}

// Restore brings back a deleted post.
func (p *Posts) Restore(id string) error {
	defer p.s.read()()
	tx, err := p.s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var at sql.NullInt64
	if err := tx.QueryRow(`SELECT deleted_at FROM posts WHERE id = ? AND purged_at IS NULL`, id).Scan(&at); err != nil {
		return err
	}
	if !at.Valid {
		return nil
	}
	now := nowMs()
	hlc, err := nextHLC(tx, p.s.deviceID, now)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE posts SET deleted_at = NULL, updated_at = ?, hlc = ?, sync_state = 1 WHERE purged_at IS NULL AND id = ?`,
		now, hlc, id); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	postsChanged()
	return nil
}

// DeleteForever removes a post in the trash for good, after asking.
func (p *Posts) DeleteForever(ctx context.Context, id string) (bool, error) {
	res, err := mygo.Dialog.Message(mygo.MessageOptions{
		Parent:  mygo.CallerWindow(ctx),
		Type:    mygo.MessageWarning,
		Message: "Delete this post forever?",
		Detail:  "You can't undo this. Its attachments are deleted too.",
		Buttons: []string{"Delete Forever", "Cancel"},
	})
	if err != nil || res.Button != 0 {
		return false, err
	}
	return true, p.purge(id)
}

// purge is DeleteForever once asked.
func (p *Posts) purge(id string) error {
	defer p.s.read()()
	err := p.s.purge(`deleted_at IS NOT NULL AND purged_at IS NULL AND id = ?`, id)
	if err != nil {
		return err
	}
	postsChanged()
	return nil
}

// EmptyTrash removes every post in the trash for good, after asking.
func (p *Posts) EmptyTrash(ctx context.Context) (bool, error) {
	c, err := p.Counts()
	if err != nil {
		return false, err
	}
	if c.Trash == 0 {
		return false, nil
	}
	res, err := mygo.Dialog.Message(mygo.MessageOptions{
		Parent:  mygo.CallerWindow(ctx),
		Type:    mygo.MessageWarning,
		Message: "Empty the trash?",
		Detail:  "The " + plural(c.Trash, "post") + " in the trash and their attachments are deleted for good. You can't undo this.",
		Buttons: []string{"Empty Trash", "Cancel"},
	})
	if err != nil || res.Button != 0 {
		return false, err
	}
	return true, p.emptyTrash()
}

// emptyTrash is EmptyTrash once asked.
func (p *Posts) emptyTrash() error {
	defer p.s.read()()
	if err := p.s.purge(`deleted_at IS NOT NULL AND purged_at IS NULL`); err != nil {
		return err
	}
	postsChanged()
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
	now := nowMs()
	id := newIDAt("a", now)
	file := id + ext
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	if err := os.WriteFile(filepath.Join(f.s.files, file), data, 0o644); err != nil {
		return Attachment{}, err
	}
	a := Attachment{ID: id, Kind: kind, Name: name, Mime: mimeType, Size: int64(len(data)), URL: attachmentURL(file)}
	if _, err := f.s.db.Exec(`INSERT INTO attachments (id, kind, name, mime, size, file, sha256, blob_state, created_at, updated_at, hlc, sync_state) VALUES (?, ?, ?, ?, ?, ?, ?, 'pending', ?, ?, '', 0)`,
		a.ID, a.Kind, a.Name, a.Mime, a.Size, file, hash, now, now); err != nil {
		os.Remove(filepath.Join(f.s.files, file))
		return Attachment{}, err
	}
	return a, nil
}

// AddText keeps a long pasted text as an attachment, as chat apps do.
func (f *Files) AddText(text string) (Attachment, error) {
	defer f.s.read()()
	return insertText(f.s.db, "Pasted text", text)
}

// insertText accepts either the composer's database or an agent's transaction.
func insertText(db interface {
	Exec(string, ...any) (sql.Result, error)
}, name, text string) (Attachment, error) {
	if len(text) > maxUpload {
		return Attachment{}, errors.New("the pasted text is too long")
	}
	now := nowMs()
	a := Attachment{ID: newIDAt("a", now), Kind: KindText, Name: name, Mime: "text/plain", Size: int64(len(text)), Text: text}
	_, err := db.Exec(`INSERT INTO attachments (id, kind, name, mime, size, text, sha256, blob_state, created_at, updated_at, hlc, sync_state) VALUES (?, ?, ?, ?, ?, ?, '', '', ?, ?, '', 0)`,
		a.ID, a.Kind, a.Name, a.Mime, a.Size, a.Text, now, now)
	return a, err
}

// Open opens an attachment's file with its default application.
func (f *Files) Open(id string) error {
	defer f.s.read()()
	var file string
	if err := f.s.db.QueryRow(`SELECT file FROM attachments WHERE id = ? AND deleted_at IS NULL`, id).Scan(&file); err != nil {
		return err
	}
	if file == "" {
		return errors.New("this attachment has no file")
	}
	return mygo.Shell.OpenPath(filepath.Join(f.s.files, file))
}

// SetSize keeps a video's frame size, once a page has loaded it, so that
// posts lay it out at its size before it loads again.
func (f *Files) SetSize(id string, width, height int) error {
	defer f.s.read()()
	if width <= 0 || height <= 0 || width > 1<<15 || height > 1<<15 {
		return errors.New("that isn't a picture's or video's size")
	}
	tx, err := f.s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var postID sql.NullString
	err = tx.QueryRow(`SELECT post_id FROM attachments WHERE id = ? AND deleted_at IS NULL`, id).Scan(&postID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	now := nowMs()
	if postID.Valid {
		hlc, err := nextHLC(tx, f.s.deviceID, now)
		if err != nil {
			return err
		}
		// The post and its attachment list share a CloudKit revision.
		if _, err := tx.Exec(`UPDATE posts SET hlc = ?, sync_state = 1 WHERE id = ?`, hlc, postID.String); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE attachments SET width = ?, height = ?, updated_at = ?, hlc = ?, sync_state = 1 WHERE id = ? AND deleted_at IS NULL`,
			width, height, now, hlc, id); err != nil {
			return err
		}
	} else {
		if _, err := tx.Exec(`UPDATE attachments SET width = ?, height = ?, updated_at = ? WHERE id = ? AND deleted_at IS NULL`,
			width, height, now, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Discard removes an attachment the user took out of the composer.
func (f *Files) Discard(id string) error {
	defer f.s.read()()
	tx, err := f.s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var file, hlc string
	err = tx.QueryRow(`SELECT file, hlc FROM attachments WHERE id = ? AND post_id IS NULL AND deleted_at IS NULL`, id).Scan(&file, &hlc)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if hlc == "" {
		if _, err := tx.Exec(`DELETE FROM attachments WHERE id = ?`, id); err != nil {
			return err
		}
	} else {
		now := nowMs()
		next, err := nextHLC(tx, f.s.deviceID, now)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE attachments SET deleted_at = ?, file = '', text = '', blob_state = '', updated_at = ?, hlc = ?, sync_state = 1 WHERE id = ?`,
			now, now, next, id); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if file != "" {
		os.Remove(filepath.Join(f.s.files, file))
	}
	return nil
}
