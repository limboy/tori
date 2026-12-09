package main

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

// Store is Tori's local database, its library: a SQLite file and a folder
// of attachments in one directory, the app's user data directory unless
// Settings moved it. Nothing leaves the machine.
//
// Every call holds mu for reading while it uses db or files, and moving the
// library holds it for writing while it swaps them.
type Store struct {
	mu    sync.RWMutex
	db    *sql.DB
	dir   string // the library
	files string // its attachments folder
}

// read locks the store for a call and returns the unlock, for
// `defer s.read()()`. Calls that hold it must not call others that do.
func (s *Store) read() func() {
	s.mu.RLock()
	return s.mu.RUnlock
}

const schemaVersion = 1

const schema = `
CREATE TABLE IF NOT EXISTS tags (
	id         TEXT PRIMARY KEY,
	name       TEXT NOT NULL,
	icon       TEXT NOT NULL,
	color      TEXT NOT NULL,
	position   INTEGER NOT NULL,
	created_at INTEGER NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS tags_name ON tags(name COLLATE NOCASE);

CREATE TABLE IF NOT EXISTS posts (
	id         INTEGER PRIMARY KEY,
	body       TEXT NOT NULL,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL,
	deleted_at INTEGER
);
CREATE INDEX IF NOT EXISTS posts_created ON posts(created_at, id);

CREATE TABLE IF NOT EXISTS post_tags (
	post_id INTEGER NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
	tag_id  TEXT NOT NULL REFERENCES tags(id) ON DELETE CASCADE,
	PRIMARY KEY (post_id, tag_id)
);
CREATE INDEX IF NOT EXISTS post_tags_tag ON post_tags(tag_id);

CREATE TABLE IF NOT EXISTS attachments (
	id         TEXT PRIMARY KEY,
	post_id    INTEGER REFERENCES posts(id) ON DELETE CASCADE,
	kind       TEXT NOT NULL,
	name       TEXT NOT NULL,
	mime       TEXT NOT NULL,
	size       INTEGER NOT NULL,
	file       TEXT NOT NULL DEFAULT '',
	text       TEXT NOT NULL DEFAULT '',
	position   INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS attachments_post ON attachments(post_id);
`

// starterTags are created the first time Tori opens, so the sidebar shows
// what tags are for. They can be renamed or deleted like any other.
var starterTags = []TagInput{
	{Name: "Ideas", Icon: "💡", Color: "#7d5bd0"},
	{Name: "Reading", Icon: "📖", Color: "#5f7fa8"},
	{Name: "Questions", Icon: "⁉️", Color: "#3f9b5c"},
	{Name: "Decisions", Icon: "🧭", Color: "#c4473a"},
}

// OpenStore opens (or creates) the database in dir.
func OpenStore(dir string) (*Store, error) {
	files := filepath.Join(dir, "attachments")
	if err := os.MkdirAll(files, 0o755); err != nil {
		return nil, err
	}
	dsn := "file:" + filepath.Join(dir, "tori.db") +
		"?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db, dir: dir, files: files}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrating the database: %w", err)
	}
	return s, nil
}

func (s *Store) migrate() error {
	var v int
	if err := s.db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		return err
	}
	if v >= schemaVersion {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(schema); err != nil {
		return err
	}
	if v == 0 {
		now := nowMs()
		for i, t := range starterTags {
			if _, err := tx.Exec(`INSERT INTO tags (id, name, icon, color, position, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
				newID("t"), t.Name, t.Icon, t.Color, i, now); err != nil {
				return err
			}
		}
	}
	if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, schemaVersion)); err != nil {
		return err
	}
	return tx.Commit()
}

// Cleanup removes posts deleted more than an hour ago, attachments that were
// added to the composer but never posted, and their files. It runs when a
// library opens, before any call can reach it, so it takes no lock.
func (s *Store) Cleanup() error {
	hourAgo := nowMs() - int64(time.Hour/time.Millisecond)
	dayAgo := nowMs() - int64(24*time.Hour/time.Millisecond)
	rows, err := s.db.Query(`SELECT file FROM attachments WHERE file != '' AND (
		post_id IN (SELECT id FROM posts WHERE deleted_at IS NOT NULL AND deleted_at < ?)
		OR (post_id IS NULL AND created_at < ?))`, hourAgo, dayAgo)
	if err != nil {
		return err
	}
	var files []string
	for rows.Next() {
		var f string
		if err := rows.Scan(&f); err != nil {
			rows.Close()
			return err
		}
		files = append(files, f)
	}
	rows.Close()
	if _, err := s.db.Exec(`DELETE FROM posts WHERE deleted_at IS NOT NULL AND deleted_at < ?`, hourAgo); err != nil {
		return err
	}
	if _, err := s.db.Exec(`DELETE FROM attachments WHERE post_id IS NULL AND created_at < ?`, dayAgo); err != nil {
		return err
	}
	for _, f := range files {
		os.Remove(filepath.Join(s.files, f))
	}
	return nil
}

func (s *Store) Close() error { return s.db.Close() }

func nowMs() int64 { return time.Now().UnixMilli() }

func newID(prefix string) string {
	b := make([]byte, 8)
	rand.Read(b)
	return prefix + "_" + hex.EncodeToString(b)
}

// attachmentURL is where pages load an attachment's file: the tori scheme,
// which WebView2 serves at http://tori.localhost/ on Windows.
func attachmentURL(file string) string {
	if file == "" {
		return ""
	}
	if runtime.GOOS == "windows" {
		return "http://tori.localhost/" + file
	}
	return "tori://localhost/" + file
}

// placeholders returns "?, ?, ?" for n values.
func placeholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("?, ", n), ", ")
}

var errNotFound = errors.New("not found")
