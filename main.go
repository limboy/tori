// Tori is a personal microblog that lives on your machine: write a post,
// tag it, and find it again by its tags. The library is local. Asking an
// agent shares conversation context with its configured model provider.
package main

import (
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
)

func main() {
	if os.Getenv("MYGO_GENERATE") == "" && shouldRunCLI(os.Args, runtime.GOOS) {
		os.Exit(runCLI(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
	}

	app := mygo.App
	// Release builds check GitHub for a newer version in the background and
	// show its release notes in an update window; development builds don't.
	mygo.Use(updater.Plugin)
	// The name decides the data folder: ~/Library/Application Support/Tori.
	// Development builds (`mygo dev`, anything not made by `mygo build`) are
	// "Tori Dev", with a folder of their own, so trying things out never
	// touches the real library.
	name := "Tori"
	if mygo.IsDev() {
		name = "Tori Dev"
	}
	app.SetName(name)

	appDir, err := app.Path(mygo.PathUserData)
	if err != nil {
		log.Fatal(err)
	}
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		log.Fatal(err)
	}
	// settings.json stays in the data folder, wherever the library goes.
	cfg := loadConfig(filepath.Join(appDir, "settings.json"))
	mygo.Theme.SetSource(mygo.ThemeSource(cfg.get().Appearance))

	// The services are bound now and the database opened once the app is
	// ready: `mygo generate` runs main up to App.Run and must not touch it.
	store := &Store{}
	mygo.Bind(&Posts{store})
	mygo.Bind(&Tags{store})
	mygo.Bind(&Files{store})
	mygo.Bind(&Settings{s: store, cfg: cfg, appDir: appDir})
	mygo.Bind(&Links{})
	cloud := &CloudSync{s: store, cfg: cfg}
	onLocalChange = cloud.Soon
	mygo.Bind(cloud)
	// Posts that mention an agent, @name, have pi reply as it.
	mygo.Bind(NewAgents(store, cfg))

	// Post links, tori://post/<id>, open the post's thread; registered
	// before Run to get the link Tori was started with.
	app.OnOpenURL(openPostLink)

	// Attachments are served from the tori scheme, tori://localhost/<file>,
	// out of the library's attachments folder, which Settings can move.
	mygo.Protocol.Handle("tori", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		unlock := store.read()
		files := store.files
		unlock()
		mygo.FileServer(os.DirFS(files)).ServeHTTP(w, r)
	}))

	app.WhenReady(func() {
		opened, err := openLibrary(appDir, cfg)
		if err != nil {
			log.Fatal(err)
		}
		store.adopt(opened)
		if err := store.Cleanup(); err != nil {
			log.Printf("cleanup: %v", err)
		}
		startLibraryWatch(store)
		cloud.start()

		settings := &mygo.MenuItem{Label: "Settings…", Accelerator: "CmdOrCtrl+,", Click: func(*mygo.MenuItem, *mygo.Window) { openSettings() }}
		installCLI := &mygo.MenuItem{Label: "Install Command Line Tool…", Click: func(_ *mygo.MenuItem, w *mygo.Window) { go installCLIDialog(w) }}
		appMenu := &mygo.MenuItem{Role: mygo.RoleAppMenu, Submenu: []*mygo.MenuItem{
			{Role: mygo.RoleAbout},
			updater.MenuItem(),
			mygo.Separator(),
			settings,
			installCLI,
			mygo.Separator(),
			{Role: mygo.RoleServices},
			mygo.Separator(),
			{Role: mygo.RoleHide},
			{Role: mygo.RoleHideOthers},
			{Role: mygo.RoleUnhide},
			mygo.Separator(),
			{Role: mygo.RoleQuit},
		}}
		command := func(name string) func(*mygo.MenuItem, *mygo.Window) {
			return func(*mygo.MenuItem, *mygo.Window) { sendCommand(name) }
		}
		file := []*mygo.MenuItem{
			{Label: "New Post", Accelerator: "CmdOrCtrl+N", Click: command("new-post")},
			{Label: "New Article", Accelerator: "CmdOrCtrl+Alt+N", Click: command("new-article")},
			{Label: "New Window", Accelerator: "CmdOrCtrl+Shift+N", Click: func(*mygo.MenuItem, *mygo.Window) { openWindow("") }},
			{Label: "Export…", Accelerator: "CmdOrCtrl+E", Click: func(_ *mygo.MenuItem, w *mygo.Window) { go store.export(w) }},
			mygo.Separator(),
			{Role: mygo.RoleClose},
		}
		items := []*mygo.MenuItem{appMenu}
		if runtime.GOOS != "darwin" {
			// No app menu elsewhere: Settings goes in File.
			items = nil
			file = append([]*mygo.MenuItem{settings, installCLI, updater.MenuItem(), mygo.Separator()}, file...)
		}
		app.SetMenu(mygo.NewMenu(append(items,
			&mygo.MenuItem{Label: "File", Submenu: file},
			&mygo.MenuItem{Role: mygo.RoleEditMenu},
			&mygo.MenuItem{Role: mygo.RoleViewMenu},
			&mygo.MenuItem{Role: mygo.RoleWindowMenu},
			&mygo.MenuItem{Role: mygo.RoleHelp, Label: "Help", Submenu: []*mygo.MenuItem{
				{Label: "Keyboard Shortcuts", Accelerator: "CmdOrCtrl+/", Click: command("shortcuts")},
			}},
		)))
		mainsReady()
	})
	app.OnQuit(cloud.stop)
	app.OnWindowAllClosed(func() {})
	app.OnActivate(func(hasVisibleWindows bool) {
		if !hasVisibleWindows {
			openWindow("")
		}
	})
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}

// openWindow opens a main window, on the thread of a post when post isn't "".
func openWindow(post string) {
	// On a Mac the sidebar is translucent, as in the system's own apps: the
	// window has their material, which the page (told by its hash, see
	// src/main.tsx) shows there and paints over everywhere else.
	url, material := "/", mygo.VibrancyNone
	if runtime.GOOS == "darwin" {
		url, material = "/#material", mygo.VibrancySidebar
	}
	w := mygo.NewWindow(mygo.WindowOptions{
		Title:          "Tori",
		Width:          1120,
		Height:         760,
		MinWidth:       480,
		MinHeight:      600,
		TitleBarStyle:  mygo.TitleBarHidden,
		TitleBarHeight: 52,
		// macOS: the traffic lights centered in the page's 52-point title
		// bar (16-point buttons, 18 above and below), as a unified toolbar's.
		TrafficLightPosition: &mygo.Point{X: 20, Y: 18},
		BackgroundColor:      "light-dark(#ffffff, #1c1c1e)", // the page's --bg in src/style.css
		Vibrancy:             material,
		StateKey:             "main",
		URL:                  url,
	})
	trackMain(w, post)
}

// openLibrary opens the library where the settings say it is. When that
// folder is gone, as a disconnected drive's, it asks before falling back to
// the default place rather than quietly starting an empty library.
func openLibrary(appDir string, cfg *config) (*Store, error) {
	for {
		dir := cfg.get().Library
		if dir == "" {
			return OpenStore(appDir)
		}
		if isLibrary(dir) {
			return OpenStore(dir)
		}
		res, err := mygo.Dialog.Message(mygo.MessageOptions{
			Type:    mygo.MessageWarning,
			Message: "Tori can't find your library",
			Detail:  "It should be in " + tilde(dir) + ". If it's on a drive that isn't connected, connect it and try again.",
			Buttons: []string{"Try Again", "Use Default Location", "Quit"},
		})
		if err != nil {
			return nil, err
		}
		switch res.Button {
		case 0:
			continue
		case 1:
			if err := cfg.update(func(c *configData) { c.Library = "" }); err != nil {
				return nil, err
			}
		default:
			os.Exit(0)
		}
	}
}
