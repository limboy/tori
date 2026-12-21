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
	"strings"

	"tori/modules/cloudsync"
)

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
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (p cloudPost) base(system []byte) cloudBase {
	b := cloudBase{System: system, HLC: p.HLC, Favorite: p.Favorite, Pinned: p.Pinned, Trashed: p.Deleted != nil}
	p.HLC, p.Updated, p.Deleted, p.Favorite, p.Pinned = "", 0, nil, false, false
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
		if p.Deleted == nil || p.Body != "" || p.Title != "" || len(p.Files) > 0 {
			return errors.New("invalid purge marker")
		}
		return nil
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
	// Remote edits leave the local tags in place. A purge removes them.
	if p.Purged != nil {
		if err = setTags(tx, p.ID, nil, p.Updated, p.HLC); err != nil {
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
	if err = s.putCloudPost(tx, p, created); err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT INTO post_tags(post_id,tag_id,updated_at,hlc,sync_state)
		SELECT ?,tag_id,?,?,1 FROM post_tags WHERE post_id=? AND deleted_at IS NULL`, p.ID, p.Updated, p.HLC, original)
	return err
}
