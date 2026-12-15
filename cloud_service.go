package main

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"time"

	"tori/modules/cloudsync"
)

type CloudStatus struct {
	Available bool   `json:"available"`
	Enabled   bool   `json:"enabled"`
	Running   bool   `json:"running"`
	LastSync  int64  `json:"lastSync"`
	Error     string `json:"error"`
}

// CloudSync owns the single sync worker. CLI processes only write SQLite.
type CloudSync struct {
	s       *Store
	cfg     *config
	mu      sync.Mutex
	client  cloudsync.Cloud
	ctx     context.Context
	cancel  context.CancelFunc
	active  context.CancelFunc
	db      *sql.DB
	last    int64
	failure string
	soon    *time.Timer
	// again asks for one more run after the current one, for a change made
	// while it was running.
	again bool
}

func (c *CloudSync) start() {
	c.ctx, c.cancel = context.WithCancel(context.Background())
	c.client, _ = cloudsync.NewCloud()
	if c.client == nil {
		return
	}
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			c.Now()
			select {
			case <-c.ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

func (c *CloudSync) stop() {
	if c.cancel != nil {
		c.cancel()
	}
}

func (c *CloudSync) Status() CloudStatus {
	c.mu.Lock()
	defer c.mu.Unlock()
	defer c.s.read()()
	status := CloudStatus{
		Available: c.client != nil,
		Enabled:   c.s.deviceID != "" && c.cfg.get().CloudLibrary == c.s.deviceID,
		Running:   c.active != nil,
	}
	if c.db == c.s.db {
		status.LastSync = c.last
		status.Error = c.failure
	}
	return status
}

func (c *CloudSync) SetEnabled(enabled bool) error {
	if enabled {
		return c.begin(true)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.cfg.update(func(d *configData) { d.CloudLibrary = "" }); err != nil {
		return err
	}
	if c.active != nil {
		c.active()
	}
	c.failure = ""
	c.last = 0
	return nil
}

func (c *CloudSync) Now() error { return c.begin(false) }

// Soon syncs a moment after a change made on this Mac, so other devices get
// it without waiting for the minute timer; a burst of changes goes up as one.
func (c *CloudSync) Soon() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.client == nil || c.ctx == nil || c.ctx.Err() != nil {
		return
	}
	if c.soon != nil {
		c.soon.Stop()
	}
	c.soon = time.AfterFunc(2*time.Second, func() { c.Now() })
}

func (c *CloudSync) begin(enable bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	defer c.s.read()()
	id := c.s.deviceID
	if c.active != nil {
		c.again = true
		return nil
	}
	if id == "" || (!enable && c.cfg.get().CloudLibrary != id) {
		return nil
	}
	if c.client == nil {
		return errors.New("this build does not have CloudKit access")
	}
	ctx, cancel := context.WithCancel(c.ctx)
	c.active = cancel
	if c.db != c.s.db {
		c.last = 0
	}
	c.db = c.s.db
	cfg := c.cfg.get()
	r := &cloudRun{s: c.s, db: c.db, client: c.client, profile: cfg.Profile, agents: cfg.Agents}
	c.failure = ""
	var persist func() error
	if enable {
		persist = func() error {
			c.mu.Lock()
			defer c.mu.Unlock()
			defer c.s.read()()
			if err := ctx.Err(); err != nil {
				return err
			}
			if c.s.db != r.db {
				return errors.New("library changed")
			}
			return c.cfg.update(func(d *configData) { d.CloudLibrary = id })
		}
	}
	go func() {
		defer cancel()
		err := r.sync(ctx, persist)
		c.mu.Lock()
		c.active = nil
		if ctx.Err() == nil {
			if err != nil {
				c.failure = err.Error()
			} else {
				c.last = nowMs()
			}
		}
		again := c.again
		c.again = false
		c.mu.Unlock()
		if r.changed {
			Changed.Broadcast(Change{What: "posts"})
		}
		if again {
			c.Now()
		}
	}()
	return nil
}
