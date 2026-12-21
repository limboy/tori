package main

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"tori/modules/cloudsync"
)

// One tag record lives in the ToriTags zone, reusing the ToriPost record type.
type cloudTag struct {
	Version  int    `json:"version"`
	ID       string `json:"id"`
	HLC      string `json:"hlc"`
	Name     string `json:"name"`
	Icon     string `json:"icon"`
	Color    string `json:"color"`
	Position string `json:"position"`
	Created  int64  `json:"createdAt"`
	Updated  int64  `json:"updatedAt"`
	Deleted  *int64 `json:"deletedAt,omitempty"`
	dirty    bool
}

type cloudTagBase struct {
	System []byte
	HLC    string
}

func readCloudTag(tx *sql.Tx, id string) (cloudTag, error) {
	t := cloudTag{Version: 1, ID: id}
	err := tx.QueryRow(`SELECT hlc,name,icon,color,position,created_at,updated_at,deleted_at,sync_state!=0
 FROM tags WHERE id=?`, id).
		Scan(&t.HLC, &t.Name, &t.Icon, &t.Color, &t.Position, &t.Created, &t.Updated, &t.Deleted, &t.dirty)
	return t, err
}

func (t cloudTag) validate() error {
	ms, c, d, ok := parseHLC(t.HLC)
	_, invalidDevice := hex.DecodeString(d)
	if t.Version != 1 || !validTagID(t.ID) || !ok || len(d) != 16 || invalidDevice != nil || formatHLC(ms, c, d) != t.HLC {
		return errors.New("invalid or unsupported CloudKit tag")
	}
	if t.Deleted != nil {
		return nil
	}
	if t.Name == "" || strings.ContainsRune(t.Name, 0) || utf8.RuneCountInString(t.Name) > 250 ||
		t.Icon == "" || utf8.RuneCountInString(t.Icon) > 8 ||
		!colorRe.MatchString(t.Color) ||
		!validPosKey(t.Position) {
		return errors.New("invalid CloudKit tag fields")
	}
	return nil
}

func (t cloudTag) record(base cloudTagBase) (cloudsync.Record, error) {
	if err := t.validate(); err != nil {
		return cloudsync.Record{}, err
	}
	payload, err := json.Marshal(t)
	if err != nil {
		return cloudsync.Record{}, err
	}
	return cloudsync.Record{Name: t.ID, Payload: payload, System: base.System}, nil
}

func decodeCloudTag(r cloudsync.Record) (cloudTag, error) {
	var t cloudTag
	if err := json.Unmarshal(r.Payload, &t); err != nil {
		return t, err
	}
	if t.ID != r.Name || len(r.Assets) != 0 || len(r.System) == 0 {
		return t, errors.New("incomplete CloudKit tag record")
	}
	if err := t.validate(); err != nil {
		return t, err
	}
	return t, nil
}

func putCloudTag(tx *sql.Tx, t cloudTag) error {
	_, err := tx.Exec(`INSERT INTO tags(id,name,icon,color,position,created_at,updated_at,deleted_at,hlc,sync_state)
 VALUES(?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET
 name=excluded.name,icon=excluded.icon,color=excluded.color,position=excluded.position,
 created_at=excluded.created_at,updated_at=excluded.updated_at,deleted_at=excluded.deleted_at,
 hlc=excluded.hlc,sync_state=excluded.sync_state`,
		t.ID, t.Name, t.Icon, t.Color, t.Position, t.Created, t.Updated, t.Deleted, t.HLC, t.dirty)
	if err != nil {
		return err
	}
	if t.Deleted != nil {
		_, err = tx.Exec(`UPDATE post_tags SET deleted_at=?,updated_at=?,hlc=?,sync_state=1 WHERE tag_id=? AND deleted_at IS NULL`,
			*t.Deleted, t.Updated, t.HLC, t.ID)
	}
	return err
}

func sortedUniqueStrings(in []string) []string {
	out := make([]string, len(in))
	copy(out, in)
	slices.Sort(out)
	return slices.Compact(out)
}

// One post and its ordered attachments form an atomic CloudKit record.
// Paths, sync state and the device's settings never enter the payload.
type cloudPost struct {
	Version  int         `json:"version"`
	ID       string      `json:"id"`
	HLC      string      `json:"hlc"`
	Created  int64       `json:"createdAt"`
	Updated  int64       `json:"updatedAt"`
	Deleted  *int64      `json:"deletedAt,omitempty"`
	Purged   *int64      `json:"purgedAt,omitempty"`
	Favorite bool        `json:"favorite"`
	Pinned   bool        `json:"pinned,omitempty"`
	Reply    string      `json:"replyTo,omitempty"`
	Author   string      `json:"author,omitempty"`
	Title    string      `json:"title,omitempty"`
	Body     string      `json:"body,omitempty"`
	Tags     *[]string   `json:"tags,omitempty"`
	Files    []cloudFile `json:"attachments,omitempty"`
	dirty    bool
}

type cloudFile struct {
	ID         string         `json:"id"`
	Kind       AttachmentKind `json:"kind"`
	Name       string         `json:"name"`
	Mime       string         `json:"mime"`
	Size       int64          `json:"size"`
	Hash       string         `json:"sha256"`
	Width      int            `json:"width,omitempty"`
	Height     int            `json:"height,omitempty"`
	Created    int64          `json:"createdAt"`
	path, text string
}

// Keep the server version for conditional writes and a digest for three-way
// merges. No second copy of post contents survives a purge in sync_meta.
type cloudBase struct {
	System                    []byte
	HLC, Content              string
	Favorite, Pinned, Trashed bool
	TagsSynced                bool
	Tags                      []string
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (p cloudPost) base(system []byte) cloudBase {
	b := cloudBase{System: system, HLC: p.HLC, Favorite: p.Favorite, Pinned: p.Pinned, Trashed: p.Deleted != nil}
	if p.Tags != nil {
		b.TagsSynced = true
		b.Tags = sortedUniqueStrings(*p.Tags)
	}
	p.HLC, p.Updated, p.Deleted, p.Favorite, p.Pinned, p.Tags = "", 0, nil, false, false, nil
	// Media dimensions are a cache, not an edit to the content.
	p.Files = append([]cloudFile(nil), p.Files...)
	for i := range p.Files {
		p.Files[i].Width, p.Files[i].Height = 0, 0
	}
	data, _ := json.Marshal(p)
	b.Content = digest(data)
	return b
}

func readCloudMeta(tx *sql.Tx, key string, out any) error {
	var data string
	err := tx.QueryRow("SELECT value FROM sync_meta WHERE key=?", "cloud."+key).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(data), out)
}

func writeCloudMeta(tx *sql.Tx, key string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = tx.Exec("INSERT OR REPLACE INTO sync_meta(key,value) VALUES(?,?)", "cloud."+key, string(data))
	return err
}

func readCloudPost(tx *sql.Tx, id string) (cloudPost, error) {
	p := cloudPost{Version: 1, ID: id}
	err := tx.QueryRow(`SELECT hlc,created_at,updated_at,deleted_at,purged_at,favorite,pinned,
 COALESCE(reply_to,''),author,title,body,sync_state!=0 FROM posts WHERE id=?`, id).
		Scan(&p.HLC, &p.Created, &p.Updated, &p.Deleted, &p.Purged, &p.Favorite, &p.Pinned, &p.Reply, &p.Author, &p.Title, &p.Body, &p.dirty)
	if err != nil {
		return p, err
	}
	rows, err := tx.Query(`SELECT id,kind,name,mime,size,sha256,width,height,created_at,file,text
 FROM attachments WHERE post_id=? AND deleted_at IS NULL ORDER BY position,id`, id)
	if err != nil {
		return p, err
	}
	defer rows.Close()
	for rows.Next() {
		var a cloudFile
		if err := rows.Scan(&a.ID, &a.Kind, &a.Name, &a.Mime, &a.Size, &a.Hash, &a.Width, &a.Height, &a.Created, &a.path, &a.text); err != nil {
			return p, err
		}
		if a.Kind == KindText {
			a.Hash = digest([]byte(a.text))
		}
		p.Files = append(p.Files, a)
	}
	if p.Purged == nil {
		trows, err := tx.Query(`SELECT pt.tag_id FROM post_tags pt JOIN tags t ON t.id = pt.tag_id
 WHERE pt.post_id=? AND pt.deleted_at IS NULL AND t.deleted_at IS NULL ORDER BY pt.tag_id`, id)
		if err != nil {
			return p, err
		}
		ids := []string{}
		for trows.Next() {
			var tid string
			if err := trows.Scan(&tid); err != nil {
				trows.Close()
				return p, err
			}
			ids = append(ids, tid)
		}
		trows.Close()
		if err := trows.Err(); err != nil {
			return p, err
		}
		p.Tags = &ids
	}
	return p, rows.Err()
}

func (p cloudPost) validate() error {
	ms, c, d, ok := parseHLC(p.HLC)
	_, invalidDevice := hex.DecodeString(d)
	if p.Version != 1 || !validPostID(p.ID) || !ok || len(d) != 16 || invalidDevice != nil || formatHLC(ms, c, d) != p.HLC ||
		(p.Reply != "" && p.Reply != deletedRef && !validPostID(p.Reply)) {
		return errors.New("invalid or unsupported CloudKit post")
	}
	if p.Purged != nil {
		if p.Deleted == nil || p.Body != "" || p.Title != "" || len(p.Files) > 0 || (p.Tags != nil && len(*p.Tags) > 0) {
			return errors.New("invalid purge marker")
		}
		return nil
	}
	if p.Tags != nil {
		seenTags := map[string]bool{}
		for _, tid := range *p.Tags {
			if !validTagID(tid) || seenTags[tid] {
				return errors.New("invalid CloudKit post tag")
			}
			seenTags[tid] = true
		}
	}
	if err := checkPost(p.Title, p.Body, len(p.Files)); err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, a := range p.Files {
		if !strings.HasPrefix(a.ID, "a_") || !validPostID("p_"+a.ID[2:]) || seen[a.ID] || a.Size < 0 || a.Size > maxUpload ||
			(a.Kind != KindText && a.Kind != KindImage && a.Kind != KindFile) || filepath.Base(a.Name) != a.Name {
			return errors.New("invalid CloudKit attachment")
		}
		seen[a.ID] = true
	}
	return nil
}

func readCloudFile(path string, size int64) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return readCappedReader(file, size+1)
}

// Stage a stable snapshot before leaving the library lock. A CLI edit during
// the upload will have a different HLC, so it remains dirty after the ACK.
func (p cloudPost) record(files, dir string, base cloudBase) (cloudsync.Record, error) {
	r := cloudsync.Record{Name: p.ID, System: base.System}
	if err := p.validate(); err != nil {
		return r, err
	}
	for _, a := range p.Files {
		data := []byte(a.text)
		if a.Kind != KindText {
			if a.path == "" || filepath.Base(a.path) != a.path {
				return r, errors.New("invalid attachment path")
			}
			var err error
			data, err = readCloudFile(filepath.Join(files, a.path), a.Size)
			if err != nil {
				return r, err
			}
		}
		if int64(len(data)) != a.Size || digest(data) != a.Hash {
			return r, fmt.Errorf("attachment %s changed on disk", a.ID)
		}
		path := filepath.Join(dir, a.ID)
		if err := os.WriteFile(path, data, 0600); err != nil {
			return r, err
		}
		r.Assets = append(r.Assets, path)
	}
	payload, err := json.Marshal(p)
	r.Payload = payload
	return r, err
}

func decodeCloudPost(r cloudsync.Record) (cloudPost, error) {
	var p cloudPost
	if err := json.Unmarshal(r.Payload, &p); err != nil {
		return p, err
	}
	if p.ID != r.Name || len(r.Assets) != len(p.Files) || len(r.System) == 0 {
		return p, errors.New("incomplete CloudKit record")
	}
	if err := p.validate(); err != nil {
		return p, err
	}
	for i, path := range r.Assets {
		a := &p.Files[i]
		data, err := readCloudFile(path, a.Size)
		if err != nil {
			return p, err
		}
		if int64(len(data)) != a.Size || digest(data) != a.Hash {
			return p, fmt.Errorf("damaged iCloud attachment %s", a.ID)
		}
		if a.Kind == KindText {
			a.text = string(data)
		} else {
			a.path = path
		}
	}
	return p, nil
}

// Insert a complete snapshot. New filenames keep rollback safe even when an
// existing attachment is being replaced. Only local paths are ever opened.
func (s *Store) putCloudPost(tx *sql.Tx, p cloudPost, created *[]string) error {
	_, err := tx.Exec(`INSERT INTO posts(id,hlc,created_at,updated_at,deleted_at,purged_at,favorite,pinned,reply_to,author,title,body,sync_state)
 VALUES(?,?,?,?,?,?,?,?,NULLIF(?,''),?,?,?,?) ON CONFLICT(id) DO UPDATE SET
 hlc=excluded.hlc,created_at=excluded.created_at,updated_at=excluded.updated_at,deleted_at=excluded.deleted_at,
 purged_at=excluded.purged_at,favorite=excluded.favorite,pinned=excluded.pinned,reply_to=excluded.reply_to,author=excluded.author,
 title=excluded.title,body=excluded.body,sync_state=excluded.sync_state`, p.ID, p.HLC, p.Created, p.Updated, p.Deleted, p.Purged, p.Favorite, p.Pinned, p.Reply, p.Author, p.Title, p.Body, p.dirty)
	if err != nil {
		return err
	}
	// A purge clears tags; a tagged payload syncs them; a pre-tag client leaves local tags in place.
	if p.Purged != nil {
		if err = setTags(tx, p.ID, nil, p.Updated, p.HLC); err != nil {
			return err
		}
	} else if p.Tags != nil {
		if err = setTags(tx, p.ID, *p.Tags, p.Updated, p.HLC); err != nil {
			return err
		}
	}
	if _, err = tx.Exec("DELETE FROM attachments WHERE post_id=?", p.ID); err != nil {
		return err
	}
	for i, a := range p.Files {
		file := ""
		if a.Kind != KindText {
			file = newID("a") + strings.ToLower(filepath.Ext(a.Name))
			*created = append(*created, file)
			if err = copyFile(a.path, filepath.Join(s.files, file)); err != nil {
				return err
			}
		}
		_, err = tx.Exec(`INSERT INTO attachments(id,post_id,kind,name,mime,size,file,sha256,text,width,height,position,created_at,updated_at,hlc,sync_state)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, a.ID, p.ID, a.Kind, a.Name, a.Mime, a.Size, file, a.Hash, a.text, a.Width, a.Height, i, a.Created, p.Updated, p.HLC, p.dirty)
		if err != nil {
			return err
		}
	}
	return nil
}

// Preserve both versions of competing content edits. The server version
// keeps the original ID and replies. The local copy gets independent media.
func (s *Store) copyConflict(tx *sql.Tx, p cloudPost, created *[]string) error {
	original := p.ID
	p.ID = newID("p")
	p.Created = nowMs()
	p.Updated = p.Created
	p.Deleted = nil
	var err error
	p.HLC, err = nextHLC(tx, s.deviceID, p.Created)
	if err != nil {
		return err
	}
	p.Files = append([]cloudFile(nil), p.Files...)
	for i := range p.Files {
		a := &p.Files[i]
		id := newID("a")
		p.Body = strings.ReplaceAll(p.Body, "tori://file/"+a.ID, "tori://file/"+id)
		a.ID = id
		if a.path != "" {
			a.path = filepath.Join(s.files, a.path)
		}
	}
	p.Tags = nil
	if err = s.putCloudPost(tx, p, created); err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT INTO post_tags(post_id,tag_id,updated_at,hlc,sync_state)
		SELECT ?,tag_id,?,?,1 FROM post_tags WHERE post_id=? AND deleted_at IS NULL`, p.ID, p.Updated, p.HLC, original)
	return err
}
