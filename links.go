package main

import (
	"context"
	"net/url"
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
	var w *mygo.Window
	if f := mygo.FocusedWindow(); slices.Contains(mains.list, f) {
		w = f
	} else if n := len(mains.list); n > 0 {
		w = mains.list[n-1]
	}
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
