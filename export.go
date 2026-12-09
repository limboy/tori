package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

type exportFile struct {
	App        string         `json:"app"`
	ExportedAt time.Time      `json:"exportedAt"`
	Tags       []Tag          `json:"tags"`
	Posts      []exportedPost `json:"posts"`
}

type exportedPost struct {
	ID          int64                `json:"id"`
	Body        string               `json:"body"`
	CreatedAt   time.Time            `json:"createdAt"`
	Tags        []string             `json:"tags"`
	Attachments []exportedAttachment `json:"attachments,omitempty"`
}

type exportedAttachment struct {
	Kind AttachmentKind `json:"kind"`
	Name string         `json:"name"`
	Mime string         `json:"mime"`
	File string         `json:"file,omitempty"` // relative to the export
	Text string         `json:"text,omitempty"`
}

// export asks where to save, then writes every tag and post as JSON, with
// the attachments' files copied into a folder beside it.
func (s *Store) export(win *mygo.Window) {
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent:      win,
		DefaultPath: "tori-" + time.Now().Format("2006-01-02") + ".json",
	})
	if err != nil || path == "" {
		return
	}
	if err := s.writeExport(path); err != nil {
		mygo.Dialog.Error("Export failed", err.Error())
	}
}

func (s *Store) writeExport(path string) error {
	defer s.read()()
	tags, err := s.tags()
	if err != nil {
		return err
	}
	names := map[string]string{}
	for _, t := range tags {
		names[t.ID] = t.Name
	}
	rows, err := s.db.Query(`SELECT id, body, created_at FROM posts WHERE deleted_at IS NULL ORDER BY created_at, id`)
	if err != nil {
		return err
	}
	var posts []Post
	for rows.Next() {
		var p Post
		if err := rows.Scan(&p.ID, &p.Body, &p.CreatedAt); err != nil {
			rows.Close()
			return err
		}
		p.Tags, p.Attachments = []string{}, []Attachment{}
		posts = append(posts, p)
	}
	rows.Close()
	for i := 0; i < len(posts); i += 500 {
		if err := s.fill(posts[i:min(i+500, len(posts))]); err != nil {
			return err
		}
	}

	dirName := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)) + "-attachments"
	out := exportFile{App: "Tori", ExportedAt: time.Now(), Tags: tags, Posts: []exportedPost{}}
	for _, p := range posts {
		ep := exportedPost{ID: p.ID, Body: p.Body, CreatedAt: time.UnixMilli(p.CreatedAt), Tags: []string{}}
		for _, t := range p.Tags {
			ep.Tags = append(ep.Tags, names[t])
		}
		for _, a := range p.Attachments {
			ea := exportedAttachment{Kind: a.Kind, Name: a.Name, Mime: a.Mime, Text: a.Text}
			if a.URL != "" {
				file := filepath.Base(a.URL)
				if err := copyFile(filepath.Join(s.files, file), filepath.Join(filepath.Dir(path), dirName, file)); err != nil {
					return err
				}
				ea.File = dirName + "/" + file
			}
			ep.Attachments = append(ep.Attachments, ea)
		}
		out.Posts = append(out.Posts, ep)
	}
	data, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

func copyFile(from, to string) error {
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	src, err := os.Open(from)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.Create(to)
	if err != nil {
		return err
	}
	if _, err := io.Copy(dst, src); err != nil {
		dst.Close()
		return err
	}
	return dst.Close()
}
