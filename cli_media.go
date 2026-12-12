package main

import (
	"bytes"
	"errors"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// An article written for the CLI can place pictures and videos from disk,
// as Markdown does:
//
//	![A caption](./photos/one.jpg)
//
//	:::gallery
//	./photos/two.jpg
//	![Three](photos/three.jpg)
//	:::
//
// Each file is attached to the article and its reference rewritten to the
// tori://file/<id> the app places (see src/media.tsx). As there, only a
// line that is nothing but the picture counts, or a bare line inside a set;
// code is code. A path is read from the folder of --body-file, or else the
// current folder.

const fileRef = "tori://file/"

var (
	mediaLineRe = regexp.MustCompile(`^(\s*(?:[-*]\s+)?)!\[([^\]\n]*)\]\(([^)\n]+)\)\s*$`)
	bareLineRe  = regexp.MustCompile(`^(\s*(?:[-*]\s+)?)(\S.*?)\s*$`)
	setOpenRe   = regexp.MustCompile(`^\s*:::\s*(?:gallery|collage)(?:\s+layout="[^"\n]*")?\s*$`)
	setCloseRe  = regexp.MustCompile(`^\s*:::\s*$`)
	schemeRe    = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*:`)
	driveRe     = regexp.MustCompile(`^[a-zA-Z]:[\\/]`)
)

// localMedia is the files on disk an article's text places, in order.
type localMedia struct {
	base  string
	paths []string // resolved, each once
	data  map[string][]byte
}

// mediaBase is the folder an article's relative paths are read from.
func mediaBase(bodyFile string) string {
	if bodyFile == "" || bodyFile == "-" {
		return ""
	}
	p, err := expandTilde(bodyFile)
	if err != nil {
		return ""
	}
	return filepath.Dir(p)
}

// resolveMediaPath turns a reference into the file it names, or "" when it
// is not one on disk: a URL, a tori:// reference, or (for a bare line in a
// set, where words may stand too) a path to nothing.
func resolveMediaPath(base, ref string, strict bool) (string, error) {
	ref = strings.TrimSpace(ref)
	ref = strings.TrimSuffix(strings.TrimPrefix(ref, "<"), ">")
	if ref == "" || strings.HasPrefix(ref, "#") {
		return "", nil
	}
	// A drive letter is a path, not a scheme.
	if schemeRe.MatchString(ref) && !driveRe.MatchString(ref) {
		return "", nil
	}
	try := func(r string) (string, bool) {
		p, err := expandTilde(r)
		if err != nil {
			return "", false
		}
		if !filepath.IsAbs(p) && base != "" {
			p = filepath.Join(base, p)
		}
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
		fi, err := os.Stat(p)
		return p, err == nil && !fi.IsDir()
	}
	if p, ok := try(ref); ok {
		return p, nil
	}
	// Markdown escapes spaces as %20.
	if u, err := url.PathUnescape(ref); err == nil && u != ref {
		if p, ok := try(u); ok {
			return p, nil
		}
	}
	if strict {
		return "", notFoundErr("no file at %s, which the article places", ref)
	}
	return "", nil
}

// walkMedia calls visit for each line of body that places a file on disk,
// with the file, and joins the lines visit returns.
func walkMedia(body, base string, visit func(line, prefix, caption, path string) (string, error)) (string, error) {
	lines := strings.Split(body, "\n")
	code, inSet := false, false
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			code = !code
			continue
		}
		if code {
			continue
		}
		if setOpenRe.MatchString(line) {
			inSet = true
			continue
		}
		if inSet && setCloseRe.MatchString(line) {
			inSet = false
			continue
		}
		var prefix, caption, ref string
		strict := true
		if m := mediaLineRe.FindStringSubmatch(line); m != nil {
			prefix, caption, ref = m[1], m[2], m[3]
		} else if m := bareLineRe.FindStringSubmatch(line); inSet && m != nil {
			prefix, ref, strict = m[1], m[2], false
		} else {
			continue
		}
		path, err := resolveMediaPath(base, ref, strict)
		if err != nil {
			return "", err
		}
		if path == "" {
			continue
		}
		next, err := visit(line, prefix, caption, path)
		if err != nil {
			return "", err
		}
		lines[i] = next
	}
	return strings.Join(lines, "\n"), nil
}

// collectLocalMedia reads the files an article's text places, before
// anything is written, so a missing or oversized one stops the command.
func collectLocalMedia(body, base string) (*localMedia, error) {
	m := &localMedia{base: base, data: map[string][]byte{}}
	_, err := walkMedia(body, base, func(line, _, _, path string) (string, error) {
		if _, ok := m.data[path]; !ok {
			data, err := readCappedFile(path)
			if err != nil {
				return "", err
			}
			m.data[path] = data
			m.paths = append(m.paths, path)
		}
		return line, nil
	})
	if err != nil {
		return nil, err
	}
	return m, nil
}

// upload adds each file through batch, so a failure takes them all back,
// and returns the text with its references rewritten and the files' IDs.
func (m *localMedia) upload(body string, batch *uploadedBatch) (string, []string, error) {
	if len(m.paths) == 0 {
		return body, nil, nil
	}
	ids := map[string]string{}
	var order []string
	for _, path := range m.paths {
		data := m.data[path]
		a, err := batch.files.Add(filepath.Base(path), "", data)
		if err != nil {
			return "", nil, err
		}
		batch.ids = append(batch.ids, a.ID)
		ids[path] = a.ID
		order = append(order, a.ID)
		// A picture's size, so the app lays it out before it loads.
		if a.Kind == KindImage {
			if cfg, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil {
				_ = batch.files.SetSize(a.ID, cfg.Width, cfg.Height)
			}
		}
	}
	out, err := walkMedia(body, m.base, func(_, prefix, caption, path string) (string, error) {
		id, ok := ids[path]
		if !ok {
			return "", errors.New("a file the article places was not added")
		}
		return prefix + "![" + caption + "](" + fileRef + id + ")", nil
	})
	if err != nil {
		return "", nil, err
	}
	return out, order, nil
}
