package main

import (
	"context"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/egoist/mygo"
)

// Post links: tori://post/<id> names a post of the library, to paste in
// another post or another app. Opening one shows the post's thread in a
// main window, opening one when there is none. Attachments are served from
// tori://localhost/ inside the app's pages, which never navigate to a post
// link: they open its thread instead.

// PostLink asks a window to show a post's thread.
type PostLink struct {
	ID string `json:"id"`
}

// OpenPost is sent to the window that shows a post link.
var OpenPost = mygo.NewEvent[PostLink]("tori:open-post")

// postLinkID is the post a link names, if it is a post link.
func postLinkID(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(u.Scheme, "tori") || u.Host != "post" {
		return "", false
	}
	id := strings.Trim(u.Path, "/")
	if !validPostID(id) {
		return "", false
	}
	return id, true
}

// postLinkRe finds post links in a post's text, as the timeline makes them
// clickable, and inlineCodeRe the `code` spans that keep one from being a link.
var (
	postLinkRe   = regexp.MustCompile(`tori://post/(p_[0-9a-zA-Z][0-9a-zA-Z_-]{0,60}[0-9a-zA-Z])`)
	inlineCodeRe = regexp.MustCompile("`[^`\n]+`")
)

// postLinks lists the posts a post's text links to, each once, in the order
// it first names them. Links in code, a ``` block or a `span`, are code.
// src/markdown.tsx reads links the same way, to show them as cards.
func postLinks(body string) []string {
	var out []string
	inCode := false
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			inCode = !inCode
			continue
		}
		if inCode || !strings.Contains(line, "tori://post/") {
			continue
		}
		for _, m := range postLinkRe.FindAllStringSubmatch(inlineCodeRe.ReplaceAllString(line, ""), -1) {
			if !slices.Contains(out, m[1]) {
				out = append(out, m[1])
			}
		}
	}
	return out
}

// mains are the main windows, oldest first. A window's page asks for the
// link it was opened for once it has loaded (Links.Take); until then, links
// for it wait in pending.
var mains struct {
	sync.Mutex
	ready   bool
	early   string // a link that came before the app was ready
	list    []*mygo.Window
	loaded  map[*mygo.Window]bool
	pending map[*mygo.Window]string
}

// trackMain adds a main window, for the post it opens on, if any.
func trackMain(w *mygo.Window, post string) {
	mains.Lock()
	defer mains.Unlock()
	if mains.loaded == nil {
		mains.loaded = map[*mygo.Window]bool{}
		mains.pending = map[*mygo.Window]string{}
	}
	mains.list = append(mains.list, w)
	if post != "" {
		mains.pending[w] = post
	}
	w.OnClosed(func() {
		mains.Lock()
		defer mains.Unlock()
		mains.list = slices.DeleteFunc(mains.list, func(x *mygo.Window) bool { return x == w })
		delete(mains.loaded, w)
		delete(mains.pending, w)
	})
}

// mainsReady opens the first window, on the post a link asked for while
// the app was starting.
func mainsReady() {
	mains.Lock()
	mains.ready = true
	post := mains.early
	mains.early = ""
	mains.Unlock()
	openWindow(post)
}

// mainWindow is the focused main window, or the newest one, or nil when
// there is none. The caller holds mains.
func mainWindow() *mygo.Window {
	if f := mygo.FocusedWindow(); slices.Contains(mains.list, f) {
		return f
	}
	if n := len(mains.list); n > 0 {
		return mains.list[n-1]
	}
	return nil
}

// Command asks a window to do what a menu item says.
type Command struct {
	Name string `json:"name"` // "new-post", "new-article" or "shortcuts"
}

// Commanded is sent to the window a menu item is for.
var Commanded = mygo.NewEvent[Command]("tori:command")

// sendCommand has a main window do what a menu item says. With none open, it
// opens one, which starts out ready for a new post.
func sendCommand(name string) {
	mains.Lock()
	w := mainWindow()
	loaded := w != nil && mains.loaded[w]
	mains.Unlock()
	if w == nil {
		openWindow("")
		return
	}
	if w.IsMinimized() {
		w.Restore()
	}
	w.Show()
	w.Focus()
	if loaded {
		Commanded.Emit(w, Command{Name: name})
	}
}

// openPostLink shows the post a link names: in the focused main window, or
// the newest one, or a new one.
func openPostLink(raw string) {
	id, ok := postLinkID(raw)
	if !ok {
		return
	}
	mains.Lock()
	if !mains.ready {
		mains.early = id
		mains.Unlock()
		return
	}
	w := mainWindow()
	if w == nil {
		mains.Unlock()
		openWindow(id)
		return
	}
	loaded := mains.loaded[w]
	if !loaded {
		mains.pending[w] = id
	}
	mains.Unlock()
	if w.IsMinimized() {
		w.Restore()
	}
	w.Show()
	w.Focus()
	if loaded {
		OpenPost.Emit(w, PostLink{ID: id})
	}
}

// Links hands windows the post links they were opened for.
type Links struct{}

// Take returns the post the calling window was opened to show, or "". From
// then on the window gets post links as OpenPost events.
func (Links) Take(ctx context.Context) string {
	w := mygo.CallerWindow(ctx)
	mains.Lock()
	defer mains.Unlock()
	if w == nil || !slices.Contains(mains.list, w) {
		return ""
	}
	mains.loaded[w] = true
	id := mains.pending[w]
	delete(mains.pending, w)
	return id
}
