package main

import (
	"context"
	"log"
	"sync"
	"time"

	"github.com/egoist/mygo"
)

var libWatch struct {
	mu      sync.Mutex
	enabled bool
	cancel  context.CancelFunc
}

// startLibraryWatch enables watching the open library for external changes
// (for example, writes made via the tori CLI) and notifies open GUI windows.
func startLibraryWatch(s *Store) {
	libWatch.mu.Lock()
	libWatch.enabled = true
	libWatch.mu.Unlock()
	restartLibraryWatch(s)
}

// restartLibraryWatch switches the active file watch to s.Dir() when GUI
// watching is enabled.
func restartLibraryWatch(s *Store) {
	libWatch.mu.Lock()
	if !libWatch.enabled {
		libWatch.mu.Unlock()
		return
	}
	if libWatch.cancel != nil {
		libWatch.cancel()
		libWatch.cancel = nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	libWatch.cancel = cancel
	libWatch.mu.Unlock()

	dir := s.Dir()
	if dir == "" {
		return
	}
	go watchLibrary(ctx, s, dir)
}

func watchLibrary(ctx context.Context, s *Store, dir string) {
	last, _ := s.dataVersion()
	w, err := mygo.WatchFiles(ctx, dir, mygo.FileWatchOptions{
		Debounce: 150 * time.Millisecond,
		Ignore: func(path string, isDir bool) bool {
			if path == "." {
				return false
			}
			if isDir {
				return true
			}
			return path != "tori.db" && path != "tori.db-wal"
		},
	})
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("watch %s: %v", dir, err)
		}
		return
	}
	defer w.Close()

	for {
		if _, err := w.Next(ctx); err != nil {
			return
		}
		if s.Dir() != dir {
			return
		}
		v, err := s.dataVersion()
		if err == nil && v != last {
			last = v
			Changed.Broadcast(Change{What: "posts"})
		}
	}
}
