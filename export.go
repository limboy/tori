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
	ID string `json:"id"`
	// Title is an article's; plain posts have none.
	Title       string               `json:"title,omitempty"`
	Body        string               `json:"body"`
	CreatedAt   time.Time            `json:"createdAt"`
	Favorite    bool                 `json:"favorite,omitempty"`
	Pinned      bool                 `json:"pinned,omitempty"`
	Tags        []string             `json:"tags"`
	Attachments []exportedAttachment `json:"attachments,omitempty"`
	// ReplyTo is the ID of the post this one replies to; "deleted" for one
	// that was removed for good.
	ReplyTo string `json:"replyTo,omitempty"`
	// Author is the agent that wrote the post; the user's own have none.
	Author string `json:"author,omitempty"`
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
	posts, err := scanPosts(s.db.Query(`SELECT ` + postCols + ` FROM posts p WHERE p.deleted_at IS NULL AND p.purged_at IS NULL ORDER BY p.created_at, p.id`))
	if err != nil {
		return err
	}
	for i := 0; i < len(posts); i += 500 {
		if err := s.fillOwn(posts[i:min(i+500, len(posts))]); err != nil {
			return err
		}
	}

	dirName := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)) + "-attachments"
	out := exportFile{App: "Tori", ExportedAt: time.Now(), Tags: tags, Posts: []exportedPost{}}
	for _, p := range posts {
		ep := exportedPost{ID: p.ID, Title: p.Title, Body: p.Body, CreatedAt: time.UnixMilli(p.CreatedAt), Favorite: p.Favorite, Pinned: p.Pinned, Tags: []string{}, ReplyTo: p.ReplyTo, Author: p.Author}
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
