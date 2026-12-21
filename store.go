package main

import (
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"modernc.org/sqlite"
)

// Every connection, the app's and the CLI's, can count a post's open tasks.
func init() {
	sqlite.MustRegisterDeterministicScalarFunction("open_tasks", 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		switch v := args[0].(type) {
		case string:
			return int64(openTasks(v)), nil
		case []byte:
			return int64(openTasks(string(v))), nil
		}
		return int64(0), nil
	})
}

// Store is Tori's local database, its library: a SQLite file and a folder
// of attachments in one directory, the app's user data directory unless
// Settings moved it.
//
// Every call holds mu for reading while it uses db or files, and moving the
// library holds it for writing while it swaps them.
type Store struct {
	mu       sync.RWMutex
	db       *sql.DB
	dir      string // the library
	files    string // its attachments folder
	deviceID string
	agents   *Agents // only the app runs agents
}

// read locks the store for a call and returns the unlock, for
// `defer s.read()()`. Calls that hold it must not call others that do.
func (s *Store) read() func() {
	s.mu.RLock()
	return s.mu.RUnlock
}

const schemaVersion = 9

const schema = `
CREATE TABLE IF NOT EXISTS sync_meta (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS tags (
	id         TEXT PRIMARY KEY,
	name       TEXT NOT NULL,
	icon       TEXT NOT NULL,
	color      TEXT NOT NULL,
	position   TEXT NOT NULL,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL,
	deleted_at INTEGER,
	hlc        TEXT NOT NULL DEFAULT '',
	sync_state INTEGER NOT NULL DEFAULT 1
);
CREATE UNIQUE INDEX IF NOT EXISTS tags_name ON tags(name COLLATE NOCASE) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS tags_dirty ON tags(sync_state) WHERE sync_state != 0;

CREATE TABLE IF NOT EXISTS posts (
	id         TEXT PRIMARY KEY,
	body       TEXT NOT NULL,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL,
	deleted_at INTEGER,
	purged_at  INTEGER,
	reply_to   TEXT,
	favorite   INTEGER NOT NULL DEFAULT 0 CHECK (favorite IN (0, 1)),
	pinned     INTEGER NOT NULL DEFAULT 0 CHECK (pinned IN (0, 1)),
	title      TEXT NOT NULL DEFAULT '',
	author     TEXT NOT NULL DEFAULT '',
	hlc        TEXT NOT NULL DEFAULT '',
	sync_state INTEGER NOT NULL DEFAULT 1
);
CREATE INDEX IF NOT EXISTS posts_created ON posts(created_at, id);
CREATE INDEX IF NOT EXISTS posts_reply_to ON posts(reply_to) WHERE reply_to IS NOT NULL;
CREATE INDEX IF NOT EXISTS posts_dirty ON posts(sync_state) WHERE sync_state != 0;

CREATE TABLE IF NOT EXISTS post_tags (
	post_id    TEXT NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
	tag_id     TEXT NOT NULL REFERENCES tags(id) ON DELETE CASCADE,
	updated_at INTEGER NOT NULL,
	deleted_at INTEGER,
	hlc        TEXT NOT NULL DEFAULT '',
	sync_state INTEGER NOT NULL DEFAULT 1,
	PRIMARY KEY (post_id, tag_id)
);
CREATE INDEX IF NOT EXISTS post_tags_tag ON post_tags(tag_id) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS post_tags_dirty ON post_tags(sync_state) WHERE sync_state != 0;

CREATE TABLE IF NOT EXISTS attachments (
	id         TEXT PRIMARY KEY,
	post_id    TEXT REFERENCES posts(id) ON DELETE CASCADE,
	kind       TEXT NOT NULL,
	name       TEXT NOT NULL,
	mime       TEXT NOT NULL,
	size       INTEGER NOT NULL,
	file       TEXT NOT NULL DEFAULT '',
	sha256     TEXT NOT NULL DEFAULT '',
	text       TEXT NOT NULL DEFAULT '',
	width      INTEGER NOT NULL DEFAULT 0,
	height     INTEGER NOT NULL DEFAULT 0,
	position   INTEGER NOT NULL DEFAULT 0,
	blob_state TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL,
	deleted_at INTEGER,
	hlc        TEXT NOT NULL DEFAULT '',
	sync_state INTEGER NOT NULL DEFAULT 1
);
CREATE INDEX IF NOT EXISTS attachments_post ON attachments(post_id) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS attachments_dirty ON attachments(sync_state) WHERE sync_state != 0;
`

const favoritesIndex = `CREATE INDEX IF NOT EXISTS posts_favorites ON posts(created_at, id)
	WHERE favorite = 1 AND deleted_at IS NULL AND purged_at IS NULL`

type starterTag struct {
	ID       string
	Position string
	TagInput
}

// starterTags are created the first time Tori opens, so the sidebar shows
// what tags are for. They use deterministic IDs and positions so multiple
// devices converge cleanly, and can be renamed or deleted like any other.
var starterTags = []starterTag{
	{ID: "t_starter_ideas", Position: "a", TagInput: TagInput{Name: "Ideas", Icon: "💡", Color: "#7d5bd0"}},
	{ID: "t_starter_reading", Position: "b", TagInput: TagInput{Name: "Reading", Icon: "📖", Color: "#5f7fa8"}},
	{ID: "t_starter_questions", Position: "c", TagInput: TagInput{Name: "Questions", Icon: "⁉️", Color: "#3f9b5c"}},
	{ID: "t_starter_decisions", Position: "d", TagInput: TagInput{Name: "Decisions", Icon: "🧭", Color: "#c4473a"}},
}

// OpenStore opens (or creates) the database in dir.
func OpenStore(dir string) (*Store, error) {
	files := filepath.Join(dir, "attachments")
	if err := os.MkdirAll(files, 0o755); err != nil {
		return nil, err
	}
	// Write transactions take the lock before reading, including when both
	// the app and CLI open a library that needs upgrading.
	dsn := "file:" + filepath.Join(dir, "tori.db") +
		"?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)&_txlock=immediate"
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
	if v != schemaVersion {
		if err := s.upgradeSchema(); err != nil {
			return err
		}
	}
	var dev string
	err := s.db.QueryRow(`SELECT value FROM sync_meta WHERE key = 'device_id'`).Scan(&dev)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && dev == "") {
		dev = newDeviceID()
		if _, err := s.db.Exec(`INSERT OR REPLACE INTO sync_meta (key, value) VALUES ('device_id', ?)`, dev); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	s.deviceID = dev
	return s.restoreTagParents()
}

// Flat-tag libraries can have a path like Work/Ideas without a Work
// row. Fill in the missing parents once, keeping the leaf IDs and links.
func (s *Store) restoreTagParents() error {
	var done bool
	if err := s.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM sync_meta WHERE key = 'nested_tags')`).Scan(&done); err != nil || done {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	ids, err := queryStrings(tx, `SELECT id FROM tags WHERE deleted_at IS NULL AND instr(name, '/') > 0 ORDER BY length(name), position, id`)
	if err != nil {
		return err
	}
	for _, id := range ids {
		var in TagInput
		if err := tx.QueryRow(`SELECT name, icon, color FROM tags WHERE id = ?`, id).Scan(&in.Name, &in.Icon, &in.Color); err != nil {
			return err
		}
		clean, err := cleanTag(in)
		if err != nil {
			continue // Leave legacy names that aren't valid paths alone.
		}
		now := nowMs()
		hlc, err := nextHLC(tx, s.deviceID, now)
		if err != nil {
			return err
		}
		name, _, err := ensureParents(tx, clean.Name, clean.Icon, clean.Color, now, hlc)
		if err != nil {
			return err
		}
		if name != in.Name {
			// If both "A / B" and "A/B" exist, preserve them separately.
			if _, err = tx.Exec(`UPDATE OR IGNORE tags SET name=?, updated_at=?, hlc=?, sync_state=1 WHERE id=?`, name, now, hlc, id); err != nil {
				return err
			}
		}
	}
	if _, err = tx.Exec(`INSERT OR IGNORE INTO sync_meta(key,value) VALUES('nested_tags','1')`); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) upgradeSchema() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Check again with the write lock held in case another process upgraded it.
	var v int
	if err := tx.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		return err
	}
	switch {
	case v == schemaVersion:
		return nil
	case v >= 4 && v <= 8:
		if v == 4 {
			if _, err := tx.Exec(`ALTER TABLE posts ADD COLUMN favorite INTEGER NOT NULL DEFAULT 0 CHECK (favorite IN (0, 1))`); err != nil {
				return err
			}
		}
		if v <= 5 {
			if err := dropRetweets(tx); err != nil {
				return err
			}
		}
		// v7: a post with a title is an article.
		if v <= 6 {
			if _, err := tx.Exec(`ALTER TABLE posts ADD COLUMN title TEXT NOT NULL DEFAULT ''`); err != nil {
				return err
			}
		}
		// v8: a post an agent wrote names it. v9: a post or article can be pinned.
		for _, col := range []struct{ name, def string }{
			{"author", `TEXT NOT NULL DEFAULT ''`},
			{"pinned", `INTEGER NOT NULL DEFAULT 0 CHECK (pinned IN (0, 1))`},
		} {
			var has int
			if err := tx.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('posts') WHERE name = ?`, col.name).Scan(&has); err != nil {
				return err
			}
			if has == 0 {
				if _, err := tx.Exec(`ALTER TABLE posts ADD COLUMN ` + col.name + ` ` + col.def); err != nil {
					return err
				}
			}
		}
	case v == 0:
		if _, err := tx.Exec(schema); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO sync_meta (key, value) VALUES ('device_id', ?)`, newDeviceID()); err != nil {
			return err
		}
		now := nowMs()
		for _, t := range starterTags {
			if _, err := tx.Exec(`INSERT INTO tags (id, name, icon, color, position, created_at, updated_at, hlc, sync_state) VALUES (?, ?, ?, ?, ?, ?, 0, ?, 1)`,
				t.ID, t.Name, t.Icon, t.Color, t.Position, now, starterHLC); err != nil {
				return err
			}
		}
	case v > schemaVersion:
		return fmt.Errorf("database schema v%d is newer than this version of Tori supports (v%d); update Tori", v, schemaVersion)
	default:
		return fmt.Errorf("incompatible database schema v%d (expected v%d); remove tori.db to recreate", v, schemaVersion)
	}
	if _, err := tx.Exec(favoritesIndex); err != nil {
		return err
	}
	if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, schemaVersion)); err != nil {
		return err
	}
	return tx.Commit()
}

// dropRetweets upgrades a v5 library to v6. A quote keeps its text and
// links to the post it quoted. A plain retweet is removed and its favorite
// moves to the original post. Then posts lose repost_of.
func dropRetweets(tx *sql.Tx) error {
	var dev string
	if err := tx.QueryRow(`SELECT value FROM sync_meta WHERE key = 'device_id'`).Scan(&dev); err != nil {
		return fmt.Errorf("reading the device ID: %w", err)
	}
	now := nowMs()
	hlc, err := nextHLC(tx, dev, now)
	if err != nil {
		return err
	}
	const plain = `purged_at IS NULL AND repost_of IS NOT NULL AND repost_of != '' AND body = ''
		AND NOT EXISTS (SELECT 1 FROM attachments a WHERE a.post_id = posts.id AND a.deleted_at IS NULL)`
	stamp := []any{now, hlc}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`CREATE TEMP TABLE plain_retweets AS SELECT id, repost_of, favorite FROM posts WHERE ` + plain, nil},
		// What answered or quoted a plain retweet answers or quotes its post.
		{`UPDATE posts SET reply_to = (SELECT r.repost_of FROM plain_retweets r WHERE r.id = posts.reply_to), updated_at = ?, hlc = ?, sync_state = 1
			WHERE reply_to IN (SELECT id FROM plain_retweets)`, stamp},
		{`UPDATE posts SET repost_of = (SELECT r.repost_of FROM plain_retweets r WHERE r.id = posts.repost_of), updated_at = ?, hlc = ?, sync_state = 1
			WHERE repost_of IN (SELECT id FROM plain_retweets)`, stamp},
		{`UPDATE posts SET favorite = 1, updated_at = ?, hlc = ?, sync_state = 1
			WHERE favorite = 0 AND id IN (SELECT repost_of FROM plain_retweets WHERE favorite = 1)`, stamp},
		{`UPDATE post_tags SET deleted_at = ?1, updated_at = ?1, hlc = ?2, sync_state = 1
			WHERE deleted_at IS NULL AND post_id IN (SELECT id FROM plain_retweets)`, stamp},
		{`UPDATE posts SET body = '', favorite = 0, deleted_at = COALESCE(deleted_at, ?1), purged_at = ?1, updated_at = ?1, hlc = ?2, sync_state = 1
			WHERE id IN (SELECT id FROM plain_retweets)`, stamp},
		{`DROP TABLE plain_retweets`, nil},
		// A quote links to what it quoted, unless that was deleted for good.
		{`UPDATE posts SET body = CASE WHEN body = '' THEN 'tori://post/' || repost_of ELSE body || char(10) || char(10) || 'tori://post/' || repost_of END,
			updated_at = ?, hlc = ?, sync_state = 1
			WHERE purged_at IS NULL AND repost_of IS NOT NULL AND repost_of NOT IN ('', ?)`, []any{now, hlc, deletedRef}},
		{`DROP INDEX IF EXISTS posts_repost_of`, nil},
		{`ALTER TABLE posts DROP COLUMN repost_of`, nil},
	} {
		if _, err := tx.Exec(q.sql, q.args...); err != nil {
			return err
		}
	}
	return nil
}

// trashDays is how long the trash keeps a deleted post.
const trashDays = 30

// Cleanup removes posts deleted more than trashDays ago, attachments that
// were added to the composer but never posted, and their files. It runs
// when a library opens, before any call can reach it, so it takes no lock.
func (s *Store) Cleanup() error {
	cutoff := nowMs() - int64(trashDays*24*time.Hour/time.Millisecond)
	dayAgo := nowMs() - int64(24*time.Hour/time.Millisecond)
	if err := s.purge(`deleted_at IS NOT NULL AND purged_at IS NULL AND deleted_at < ?`, cutoff); err != nil {
		return err
	}

	rows, err := s.db.Query(`SELECT id, file, hlc FROM attachments WHERE post_id IS NULL AND deleted_at IS NULL AND created_at < ?`, dayAgo)
	if err != nil {
		return err
	}
	var hardIDs, tombIDs, files []string
	for rows.Next() {
		var id, file, hlc string
		if err := rows.Scan(&id, &file, &hlc); err != nil {
			rows.Close()
			return err
		}
		if file != "" {
			files = append(files, file)
		}
		if hlc == "" {
			hardIDs = append(hardIDs, id)
		} else {
			tombIDs = append(tombIDs, id)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	if len(hardIDs) == 0 && len(tombIDs) == 0 {
		return nil
	}

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	for i := 0; i < len(hardIDs); i += 500 {
		chunk := hardIDs[i:min(i+500, len(hardIDs))]
		args := make([]any, len(chunk))
		for j, id := range chunk {
			args[j] = id
		}
		if _, err := tx.Exec(`DELETE FROM attachments WHERE id IN (`+placeholders(len(args))+`)`, args...); err != nil {
			return err
		}
	}

	if len(tombIDs) > 0 {
		now := nowMs()
		hlc, err := nextHLC(tx, s.deviceID, now)
		if err != nil {
			return err
		}
		for i := 0; i < len(tombIDs); i += 500 {
			chunk := tombIDs[i:min(i+500, len(tombIDs))]
			args := make([]any, 0, 3+len(chunk))
			args = append(args, now, now, hlc)
			for _, id := range chunk {
				args = append(args, id)
			}
			if _, err := tx.Exec(`UPDATE attachments SET deleted_at = ?, file = '', text = '', blob_state = '', updated_at = ?, hlc = ?, sync_state = 1 WHERE id IN (`+placeholders(len(chunk))+`)`, args...); err != nil {
				return err
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return err
	}
	s.removeFiles(files)
	return nil
}

// purge removes for good the posts that cond, on posts, selects, tombstoning
// them, their post_tags, attachments and files. Replies to them keep a mark
// that they had one.
func (s *Store) purge(cond string, args ...any) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	rows, err := tx.Query(`SELECT id FROM posts WHERE purged_at IS NULL AND (`+cond+`)`, args...)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	if len(ids) == 0 {
		return nil
	}

	var files []string
	for i := 0; i < len(ids); i += 500 {
		chunk := ids[i:min(i+500, len(ids))]
		idArgs := make([]any, len(chunk))
		for j, id := range chunk {
			idArgs[j] = id
		}
		f, err := scanFiles(tx.Query(`SELECT file FROM attachments WHERE file != '' AND deleted_at IS NULL AND post_id IN (`+placeholders(len(idArgs))+`)`, idArgs...))
		if err != nil {
			return err
		}
		files = append(files, f...)
	}

	now := nowMs()
	hlc, err := nextHLC(tx, s.deviceID, now)
	if err != nil {
		return err
	}

	for i := 0; i < len(ids); i += 500 {
		chunk := ids[i:min(i+500, len(ids))]
		in := placeholders(len(chunk))

		postArgs := make([]any, 0, 3+len(chunk))
		postArgs = append(postArgs, now, now, hlc)
		for _, id := range chunk {
			postArgs = append(postArgs, id)
		}
		if _, err := tx.Exec(`UPDATE posts SET body = '', title = '', favorite = 0, pinned = 0, purged_at = ?, updated_at = ?, hlc = ?, sync_state = 1 WHERE id IN (`+in+`)`, postArgs...); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE post_tags SET deleted_at = ?, updated_at = ?, hlc = ?, sync_state = 1 WHERE deleted_at IS NULL AND post_id IN (`+in+`)`, postArgs...); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE attachments SET post_id = NULL, file = '', text = '', blob_state = '', deleted_at = ?, updated_at = ?, hlc = ?, sync_state = 1 WHERE deleted_at IS NULL AND post_id IN (`+in+`)`, postArgs...); err != nil {
			return err
		}

		refArgs := make([]any, 0, 3+len(chunk))
		refArgs = append(refArgs, deletedRef, now, hlc)
		for _, id := range chunk {
			refArgs = append(refArgs, id)
		}
		if _, err := tx.Exec(`UPDATE posts SET reply_to = ?, updated_at = ?, hlc = ?, sync_state = 1 WHERE purged_at IS NULL AND reply_to IN (`+in+`)`, refArgs...); err != nil {
			return err
		}
	}

	if err := tx.Commit(); err != nil {
		return err
	}
	s.removeFiles(files)
	return nil
}

// scanFiles reads a query for attachment files.
func scanFiles(rows *sql.Rows, err error) ([]string, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var files []string
	for rows.Next() {
		var f string
		if err := rows.Scan(&f); err != nil {
			return nil, err
		}
		files = append(files, f)
	}
	return files, rows.Err()
}

func (s *Store) removeFiles(files []string) {
	for _, f := range files {
		os.Remove(filepath.Join(s.files, f))
	}
}

func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.agents != nil {
		s.agents.stopAll()
	}
	return s.db.Close()
}

// dataVersion returns SQLite's PRAGMA data_version, which increments only when
// another connection commits changes to the database.
func (s *Store) dataVersion() (int64, error) {
	defer s.read()()
	if s.db == nil {
		return 0, nil
	}
	var v int64
	err := s.db.QueryRow(`PRAGMA data_version`).Scan(&v)
	return v, err
}

func nowMs() int64 { return time.Now().UnixMilli() }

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
