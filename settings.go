package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
)

// Appearance is the light or dark look of the app.
type Appearance string

// Appearances.
const (
	AppearanceSystem Appearance = "system"
	AppearanceLight  Appearance = "light"
	AppearanceDark   Appearance = "dark"
)

// Font is the typeface of posts and the composer.
type Font string

// Fonts. The page maps each to a font stack.
const (
	FontSystem  Font = "system"
	FontSerif   Font = "serif"
	FontRounded Font = "rounded"
	FontMono    Font = "mono"
)

// Text sizes of posts and the composer, in CSS pixels.
const (
	minFontSize     = 12
	maxFontSize     = 24
	defaultFontSize = 15
)

// Look is how the app looks: what every window applies.
type Look struct {
	Appearance Appearance `json:"appearance"`
	Font       Font       `json:"font"`
	FontSize   int        `json:"fontSize"`
}

// LookChanged is broadcast when the appearance, font or text size changes.
var LookChanged = mygo.NewEvent[Look]("tori:look")

// config is settings.json in the app's user data directory, which stays put
// when the library moves, so that Tori can find the library again.
type config struct {
	mu   sync.Mutex
	path string
	data configData
}

type configData struct {
	// Sync consent belongs to this installation and the selected library.
	CloudLibrary string     `json:"cloudLibrary,omitempty"`
	Profile      Profile    `json:"profile,omitzero"`
	Appearance   Appearance `json:"appearance,omitempty"`
	Font         Font       `json:"font,omitempty"`
	FontSize     int        `json:"fontSize,omitempty"`
	// Library is where the library is, when it is not in the user data
	// directory.
	Library string `json:"library,omitempty"`
	// Agents are the agents posts can mention, besides the built-in @pi,
	// which an agent of that name replaces.
	Agents []AgentConfig `json:"agents,omitempty"`
	// PiPath is the pi executable the user chose, when Tori can't find it.
	PiPath string `json:"piPath,omitempty"`
}

func loadConfig(path string) *config {
	c := &config{path: path}
	if b, err := os.ReadFile(path); err == nil {
		json.Unmarshal(b, &c.data)
	}
	switch c.data.Appearance {
	case AppearanceLight, AppearanceDark:
	default:
		c.data.Appearance = AppearanceSystem
	}
	switch c.data.Font {
	case FontSerif, FontRounded, FontMono:
	default:
		c.data.Font = FontSystem
	}
	if c.data.FontSize < minFontSize || c.data.FontSize > maxFontSize {
		c.data.FontSize = defaultFontSize
	}
	return c
}

func (c *config) look() Look {
	d := c.get()
	return Look{Appearance: d.Appearance, Font: d.Font, FontSize: d.FontSize}
}

func (c *config) get() configData {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.data
}

// update changes the settings and saves them, replacing the file whole.
func (c *config) update(fn func(*configData)) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	next := c.data
	fn(&next)
	b, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	tmp := c.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, c.path); err != nil {
		return err
	}
	c.data = next
	return nil
}

// ---- The library's place ----

// libraryItems are what a library is made of, all moved together.
var libraryItems = []string{"tori.db", "tori.db-wal", "tori.db-shm", "attachments"}

func isLibrary(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, "tori.db"))
	return err == nil
}

// adopt takes over the database and folders of a store just opened.
func (s *Store) adopt(o *Store) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.adoptLocked(o)
}

// Only retire the current runs once the replacement library is ready.
func (s *Store) adoptLocked(o *Store) {
	if s.agents != nil {
		s.agents.stopAll()
	}
	s.db, s.dir, s.files, s.deviceID = o.db, o.dir, o.files, o.deviceID
}

// Dir returns the library's directory.
func (s *Store) Dir() string {
	defer s.read()()
	return s.dir
}

// relocate opens the library in dir in place of the current one, moving the
// current one there first when move is set. Calls wait meanwhile. On error
// the current library stays open where it was.
func (s *Store) relocate(dir string, move bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	from := s.dir
	if move {
		// Fold the write-ahead log into tori.db, so the move carries one file.
		s.db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
	}
	s.db.Close()
	reopen := func(cause error) error {
		if o, err := OpenStore(from); err == nil {
			s.db, s.files, s.deviceID = o.db, o.files, o.deviceID
		} else {
			cause = fmt.Errorf("%w; reopening the library in %s also failed: %v", cause, from, err)
		}
		return cause
	}
	if move {
		if err := moveLibrary(from, dir); err != nil {
			return reopen(err)
		}
	}
	o, err := OpenStore(dir)
	if err != nil {
		if move {
			if back := moveLibrary(dir, from); back != nil {
				// Both places failed: say where the data is now.
				return fmt.Errorf("opening the moved library failed (%v), and it is still in %s: %v", err, dir, back)
			}
		}
		return reopen(err)
	}
	if err := o.Cleanup(); err != nil {
		// Leftovers are harmless; the next start tries again.
		fmt.Fprintln(os.Stderr, "cleanup:", err)
	}
	s.adoptLocked(o)
	return nil
}

// moveLibrary moves a library's items from one directory to another: by
// renaming on the same volume, else by copying them all and then removing
// the originals. When any item fails, the items moved so far go back.
func moveLibrary(from, to string) error {
	if err := os.MkdirAll(to, 0o755); err != nil {
		return err
	}
	type moved struct {
		name   string
		copied bool
	}
	var done []moved
	undo := func() {
		for _, m := range done {
			src, dst := filepath.Join(from, m.name), filepath.Join(to, m.name)
			if m.copied {
				os.RemoveAll(dst)
			} else {
				os.Rename(dst, src)
			}
		}
	}
	for _, name := range libraryItems {
		src, dst := filepath.Join(from, name), filepath.Join(to, name)
		if _, err := os.Lstat(src); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if _, err := os.Lstat(dst); err == nil {
			undo()
			return fmt.Errorf("%s already has %s", to, name)
		}
		if err := os.Rename(src, dst); err == nil {
			done = append(done, moved{name, false})
			continue
		}
		// Another volume: copy, and remove the originals once all is copied.
		if err := copyAll(src, dst); err != nil {
			os.RemoveAll(dst)
			undo()
			return fmt.Errorf("copying %s: %w", name, err)
		}
		done = append(done, moved{name, true})
	}
	for _, m := range done {
		if m.copied {
			os.RemoveAll(filepath.Join(from, m.name))
		}
	}
	return nil
}

// copyAll copies a file, or a directory and everything in it.
func copyAll(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		return copyFile(path, target)
	})
}

// isEmptyDir reports whether dir has nothing in it but Finder's leftovers.
func isEmptyDir(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if e.Name() != ".DS_Store" {
			return false
		}
	}
	return true
}

// within reports whether path is dir or inside it.
func within(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// ---- The Settings service ----

// SettingsInfo is what the Settings window shows.
type SettingsInfo struct {
	Look
	// Library is the library's directory, with ~ for the home folder.
	Library string `json:"library"`
	// IsDefault reports that the library is in the app's own data folder.
	IsDefault   bool  `json:"isDefault"`
	Posts       int   `json:"posts"`
	Attachments int   `json:"attachments"`
	Size        int64 `json:"size"` // bytes, the database and attachments
}

// Settings changes the appearance and where the library is.
type Settings struct {
	s      *Store
	cfg    *config
	appDir string // the user data directory, the library's default place
}

// Get returns the current settings and what the library holds.
func (st *Settings) Get() (SettingsInfo, error) {
	defer st.s.read()()
	info := SettingsInfo{
		Look:      st.cfg.look(),
		Library:   tilde(st.s.dir),
		IsDefault: filepath.Clean(st.s.dir) == filepath.Clean(st.appDir),
	}
	err := st.s.db.QueryRow(`SELECT
		(SELECT COUNT(*) FROM posts WHERE deleted_at IS NULL AND purged_at IS NULL),
		(SELECT COUNT(*) FROM attachments a JOIN posts p ON p.id = a.post_id WHERE a.deleted_at IS NULL AND p.deleted_at IS NULL AND p.purged_at IS NULL)`).
		Scan(&info.Posts, &info.Attachments)
	if err != nil {
		return info, err
	}
	for _, name := range libraryItems {
		filepath.WalkDir(filepath.Join(st.s.dir, name), func(_ string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				if fi, err := d.Info(); err == nil {
					info.Size += fi.Size()
				}
			}
			return nil
		})
	}
	return info, nil
}

// SetAppearance makes the app light, dark, or follow the system.
func (st *Settings) SetAppearance(a Appearance) error {
	switch a {
	case AppearanceSystem, AppearanceLight, AppearanceDark:
	default:
		return fmt.Errorf("unknown appearance %q", a)
	}
	if err := st.cfg.update(func(c *configData) { c.Appearance = a }); err != nil {
		return err
	}
	mygo.Theme.SetSource(mygo.ThemeSource(a))
	LookChanged.Broadcast(st.cfg.look())
	return nil
}

// Look returns the appearance, font and text size, which every window
// applies as it opens.
func (st *Settings) Look() Look {
	return st.cfg.look()
}

// SetFont sets the typeface of posts and the composer.
func (st *Settings) SetFont(f Font) error {
	switch f {
	case FontSystem, FontSerif, FontRounded, FontMono:
	default:
		return fmt.Errorf("unknown font %q", f)
	}
	if err := st.cfg.update(func(c *configData) { c.Font = f }); err != nil {
		return err
	}
	LookChanged.Broadcast(st.cfg.look())
	return nil
}

// SetFontSize sets the text size of posts and the composer, in pixels,
// from 12 to 24.
func (st *Settings) SetFontSize(size int) error {
	if size < minFontSize || size > maxFontSize {
		return fmt.Errorf("text size %d is outside %d to %d", size, minFontSize, maxFontSize)
	}
	if err := st.cfg.update(func(c *configData) { c.FontSize = size }); err != nil {
		return err
	}
	LookChanged.Broadcast(st.cfg.look())
	return nil
}

// RevealLibrary shows the library's folder in Finder.
func (st *Settings) RevealLibrary() {
	mygo.Shell.ShowItemInFolder(filepath.Join(st.s.Dir(), "tori.db"))
}

// ChooseLibrary asks for a folder and moves the library there; a folder
// that already holds a library is opened instead, which suits a folder that
// syncs between computers. It returns the settings as they are afterwards,
// unchanged when the user cancels.
func (st *Settings) ChooseLibrary(ctx context.Context) (SettingsInfo, error) {
	win := mygo.CallerWindow(ctx)
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:            win,
		Title:             "Choose a Folder for Your Library",
		Message:           "Tori moves your posts and attachments into this folder. Choose a folder that already has a Tori library to open it instead.",
		ButtonLabel:       "Choose",
		Directory:         true,
		CreateDirectories: true,
		DefaultPath:       filepath.Dir(st.s.Dir()),
	})
	if err != nil || len(paths) == 0 {
		info, _ := st.Get()
		return info, err
	}
	picked := paths[0]
	// A folder that holds things of its own gets a Tori folder in it.
	if !isLibrary(picked) && !isEmptyDir(picked) {
		picked = filepath.Join(picked, "Tori")
	}
	return st.useLibrary(win, picked)
}

// UseDefaultLibrary moves the library back into the app's own data folder.
func (st *Settings) UseDefaultLibrary(ctx context.Context) (SettingsInfo, error) {
	return st.useLibrary(mygo.CallerWindow(ctx), st.appDir)
}

func (st *Settings) useLibrary(win *mygo.Window, dir string) (SettingsInfo, error) {
	current := st.s.Dir()
	dir = filepath.Clean(dir)
	if dir == filepath.Clean(current) {
		return st.Get()
	}
	if within(dir, current) {
		return SettingsInfo{}, errors.New("the library can't move into its own folder")
	}
	move := !isLibrary(dir)
	if move {
		if fi, err := os.Stat(dir); err == nil && fi.IsDir() && !isEmptyDir(dir) && dir != filepath.Clean(st.appDir) {
			return SettingsInfo{}, fmt.Errorf("%s already has files in it; choose an empty folder or one that holds a Tori library", tilde(dir))
		}
		info, err := st.Get()
		if err != nil {
			return info, err
		}
		res, err := mygo.Dialog.Message(mygo.MessageOptions{
			Parent:  win,
			Type:    mygo.MessageQuestion,
			Message: "Move your library to “" + filepath.Base(dir) + "”?",
			Detail: fmt.Sprintf("%s, %s and their tags move to %s. Tori keeps working from there.",
				plural(info.Posts, "post"), plural(info.Attachments, "attachment"), tilde(dir)),
			Buttons: []string{"Move", "Cancel"},
		})
		if err != nil || res.Button != 0 {
			return info, err
		}
	} else {
		res, err := mygo.Dialog.Message(mygo.MessageOptions{
			Parent:  win,
			Type:    mygo.MessageQuestion,
			Message: "Open the library in “" + filepath.Base(dir) + "”?",
			Detail:  "This folder already has a Tori library. Tori switches to it; your current library stays where it is, in " + tilde(current) + ".",
			Buttons: []string{"Open Library", "Cancel"},
		})
		if err != nil || res.Button != 0 {
			info, _ := st.Get()
			return info, err
		}
	}
	if err := st.s.relocate(dir, move); err != nil {
		return SettingsInfo{}, err
	}
	Changed.Broadcast(Change{What: "library"})
	restartLibraryWatch(st.s)
	saved := dir
	if dir == filepath.Clean(st.appDir) {
		saved = ""
	}
	if err := st.cfg.update(func(c *configData) { c.Library = saved }); err != nil {
		return SettingsInfo{}, fmt.Errorf("the library is now in %s, but saving that setting failed: %w", tilde(dir), err)
	}
	return st.Get()
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

// tilde shortens a path in the home folder to ~/….
func tilde(path string) string {
	home, err := os.UserHomeDir()
	if err != nil || !within(path, home) {
		return path
	}
	rel, _ := filepath.Rel(home, path)
	if rel == "." {
		return "~"
	}
	return "~" + string(filepath.Separator) + rel
}

// ---- The window ----

var (
	settingsWindow *mygo.Window
	// revealSettings shows settingsWindow, once: when the page first tells
	// its height, or after a moment if it doesn't.
	revealSettings func()
	revealMu       sync.Mutex
)

const settingsWidth = 560

// FitWindow makes the calling window, the Settings window, as tall as its
// page, which tells its height as its content changes.
// (WindowOptions.FitContent would do this, but didn't resize the window in
// mygo v1.0.0-beta.8.)
func (st *Settings) FitWindow(ctx context.Context, height int) {
	if w := mygo.CallerWindow(ctx); w != nil && height > 0 {
		w.SetContentSize(settingsWidth, min(height, 1200))
		revealMu.Lock()
		reveal := revealSettings
		revealMu.Unlock()
		if reveal != nil {
			reveal()
		}
	}
}

// openSettings shows the Settings window, opening it the first time.
// Main thread, as menu clicks are.
func openSettings() {
	if w := settingsWindow; w != nil && !w.IsDestroyed() {
		w.Show()
		w.Focus()
		return
	}
	w := mygo.NewWindow(mygo.WindowOptions{
		Title:  "Settings",
		Width:  settingsWidth,
		Height: 700, // until the page tells its height (FitWindow)
		// Shown once it has the page's height, so it doesn't open tall and
		// then shrink.
		Hidden:            true,
		DisableResize:     true,
		DisableMinimize:   true,
		DisableMaximize:   true,
		DisableFullScreen: true,
		// The page draws the title and the pane tabs as one toolbar, under
		// the traffic lights, as macOS's own Settings windows look.
		TitleBarStyle:        mygo.TitleBarHidden,
		TitleBarHeight:       36,
		TrafficLightPosition: &mygo.Point{X: 12, Y: 10},
		BackgroundColor:      "light-dark(#ffffff, #1e1e20)", // the page's --set-bg
		StateKey:             "settings",
		URL:                  "/#settings",
	})
	settingsWindow = w
	var once sync.Once
	reveal := func() {
		once.Do(func() {
			w.Show()
			w.Focus()
		})
	}
	revealMu.Lock()
	revealSettings = reveal
	revealMu.Unlock()
	// Should the page never tell its height, show the window anyway.
	time.AfterFunc(time.Second, func() {
		if !w.IsDestroyed() {
			reveal()
		}
	})
}
