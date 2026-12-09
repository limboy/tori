// Tori is a personal microblog that lives on your machine: write a post,
// tag it, and find it again by its tags. Posts, tags and attachments are
// kept in a SQLite database in the app's data folder; nothing is sent
// anywhere.
package main

import (
	"log"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
)

func main() {
	app := mygo.App
	// The name decides the data folder: ~/Library/Application Support/Tori.
	app.SetName("Tori")

	dir, err := app.Path(mygo.PathUserData)
	if err != nil {
		log.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "attachments"), 0o755); err != nil {
		log.Fatal(err)
	}

	// The services are bound now and the database opened once the app is
	// ready: `mygo generate` runs main up to App.Run and must not touch it.
	store := &Store{}
	mygo.Bind(&Posts{store})
	mygo.Bind(&Tags{store})
	mygo.Bind(&Files{store})

	// Attachments are served from the tori scheme: tori://localhost/<file>.
	mygo.Protocol.Handle("tori", mygo.FileServer(os.DirFS(filepath.Join(dir, "attachments"))))

	app.WhenReady(func() {
		opened, err := OpenStore(dir)
		if err != nil {
			log.Fatal(err)
		}
		*store = *opened
		if err := store.Cleanup(); err != nil {
			log.Printf("cleanup: %v", err)
		}

		app.SetMenu(mygo.NewMenu([]*mygo.MenuItem{
			{Role: mygo.RoleAppMenu},
			{Label: "File", Submenu: []*mygo.MenuItem{
				{Label: "New Window", Accelerator: "CmdOrCtrl+Shift+N", Click: func(*mygo.MenuItem, *mygo.Window) { openWindow() }},
				{Label: "Export…", Accelerator: "CmdOrCtrl+E", Click: func(_ *mygo.MenuItem, w *mygo.Window) { go store.export(w) }},
				mygo.Separator(),
				{Role: mygo.RoleClose},
			}},
			{Role: mygo.RoleEditMenu},
			{Role: mygo.RoleViewMenu},
			{Role: mygo.RoleWindowMenu},
		}))
		openWindow()
	})
	app.OnWindowAllClosed(func() {})
	app.OnActivate(func(hasVisibleWindows bool) {
		if !hasVisibleWindows {
			openWindow()
		}
	})
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}

func openWindow() {
	mygo.NewWindow(mygo.WindowOptions{
		Title:           "Tori",
		Width:           1120,
		Height:          760,
		MinWidth:        420,
		MinHeight:       480,
		TitleBarStyle:   mygo.TitleBarHidden,
		TitleBarHeight:  52,
		BackgroundColor: "light-dark(#ffffff, #1c1c1e)", // the page's --bg in src/style.css
		StateKey:        "main",
		URL:             "/",
	})
}
