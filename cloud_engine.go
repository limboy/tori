package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"log"
	"os"

	"tori/modules/cloudsync"
)

// A run is pinned to one open database. Never keep the store locked while
// waiting for the network, and never apply a response to a replacement library.
type cloudRun struct {
	s       *Store
	db      *sql.DB
	client  cloudsync.Cloud
	account string
	changed bool
	// What other devices show for this Mac's posts, as it was when the run
	// started.
	profile Profile
	agents  []AgentConfig
}

func (r *cloudRun) transaction(ctx context.Context, fn func(*sql.Tx) error) error {
	defer r.s.read()()
	if r.s.db != r.db {
		return errors.New("library changed during sync")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *cloudRun) sync(ctx context.Context, enable func() error) error {
	account, err := r.client.Account(ctx)
	if err != nil {
		return err
	}
	if account == "" {
		return errors.New("sign in to iCloud to sync")
	}
	r.account = account
	var token []byte
	err = r.transaction(ctx, func(tx *sql.Tx) error {
		var previous string
		if err := readCloudMeta(tx, "account", &previous); err != nil {
			return err
		}
		if previous == "" {
			if enable == nil {
				return errors.New("enable sync again to link this library")
			}
			if err := writeCloudMeta(tx, "account", account); err != nil {
				return err
			}
			// Older libraries can contain rows from before sync tracking.
			if _, err := tx.Exec("UPDATE posts SET sync_state=1"); err != nil {
				return err
			}
		} else if previous != account {
			return errors.New("this library is linked to a different iCloud account or container. Switch back to resume sync")
		}
		return readCloudMeta(tx, "token", &token)
	})
	if err != nil {
		return err
	}
	if enable != nil {
		if err := enable(); err != nil {
			return err
		}
	}
	for {
		next, more, err := r.pull(ctx, token)
		if err != nil {
			return err
		}
		if !more {
			break
		}
		token = next
	}
	// Walk the dirty index once. New edits behind the cursor wait until the
	// next pass, so continuous typing cannot keep a run alive forever.
	after := ""
	for {
		id, err := r.push(ctx, after)
		if err != nil {
			return err
		}
		if id == "" {
			break
		}
		after = id
	}
	// The profile only decorates posts: a failure waits for the next run
	// without holding up the posts.
	if err := r.pushProfile(ctx); err != nil && ctx.Err() == nil {
		log.Printf("cloud profile: %v", err)
	}
	return nil
}

func (r *cloudRun) pull(ctx context.Context, token []byte) ([]byte, bool, error) {
	dir, err := os.MkdirTemp("", "tori-fetch-*")
	if err != nil {
		return nil, false, err
	}
	defer os.RemoveAll(dir)
	page, err := r.client.Fetch(ctx, r.account, token, dir)
	if err != nil {
		return nil, false, err
	}
	if page.Expired && len(token) > 0 {
		return nil, true, nil
	}
	if len(page.Token) == 0 {
		return nil, false, errors.New("missing CloudKit change token")
	}
	for _, record := range page.Records {
		p, err := decodeCloudPost(record)
		if err != nil {
			return nil, false, err
		}
		if err = r.apply(ctx, p, record.System); err != nil {
			return nil, false, err
		}
	}
	if !page.More && bytes.Equal(token, page.Token) {
		return page.Token, false, nil
	}
	// A crash before this point replays the page. Each applied record's
	// server revision was committed in the same transaction as its contents.
	err = r.transaction(ctx, func(tx *sql.Tx) error { return writeCloudMeta(tx, "token", page.Token) })
	return page.Token, page.More, err
}

func (r *cloudRun) apply(ctx context.Context, remote cloudPost, system []byte) error {
	var created, obsolete []string
	// The lock covers file cleanup too, in case the library moves.
	s := r.s
	defer s.read()()
	if s.db != r.db {
		return errors.New("library changed during sync")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	defer func() { s.removeFiles(created) }()
	var base cloudBase
	if err = readCloudMeta(tx, remote.ID, &base); err != nil {
		return err
	}
	if base.HLC == remote.HLC {
		return nil
	}
	local, err := readCloudPost(tx, remote.ID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if _, err = observeHLC(tx, s.deviceID, remote.HLC, nowMs()); err != nil {
		return err
	}
	incoming := remote.base(system)
	if err = writeCloudMeta(tx, remote.ID, incoming); err != nil {
		return err
	}
	if local.HLC == remote.HLC {
		if err = markUploaded(tx, local); err != nil {
			return err
		}
		return tx.Commit()
	}

	// Purges are terminal. Otherwise merge favorite, pinned and trash
	// separately from content, using the last acknowledged snapshot as the
	// common base.
	keepLocal := local.Purged != nil
	if local.dirty && local.Purged == nil {
		content := local.base(nil).Content
		if content != base.Content && content != incoming.Content {
			if incoming.Content == base.Content && remote.Purged == nil {
				keepLocal = true
			} else if err = s.copyConflict(tx, local, &created); err != nil {
				return err
			}
		}
		if remote.Purged == nil {
			if local.Favorite != base.Favorite {
				remote.Favorite = local.Favorite
			}
			if local.Pinned != base.Pinned {
				remote.Pinned = local.Pinned
			}
			if (local.Deleted != nil) != base.Trashed {
				remote.Deleted = local.Deleted
			}
		}
	}
	if keepLocal || remote.Favorite != incoming.Favorite || remote.Pinned != incoming.Pinned || (remote.Deleted != nil) != incoming.Trashed {
		remote.HLC, err = nextHLC(tx, s.deviceID, nowMs())
		if err != nil {
			return err
		}
		remote.dirty = true
	}
	if keepLocal {
		if local.Purged != nil {
			remote.Favorite = false
			remote.Pinned = false
			remote.Deleted = local.Deleted
		}
		_, err = tx.Exec("UPDATE posts SET hlc=?,favorite=?,pinned=?,deleted_at=?,sync_state=1 WHERE id=?", remote.HLC, remote.Favorite, remote.Pinned, remote.Deleted, local.ID)
	} else {
		for _, a := range local.Files {
			if a.path != "" {
				obsolete = append(obsolete, a.path)
			}
		}
		// An edit can detach an attachment while a concurrent version
		// still references it. Retire only previously published orphans.
		for _, a := range remote.Files {
			var file string
			err = tx.QueryRow(`DELETE FROM attachments WHERE id=? AND post_id IS NULL AND hlc!='' RETURNING file`, a.ID).Scan(&file)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			if file != "" {
				obsolete = append(obsolete, file)
			}
		}
		err = s.putCloudPost(tx, remote, &created)
	}
	if err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	created = nil
	s.removeFiles(obsolete)
	r.changed = true
	return nil
}

func markUploaded(tx *sql.Tx, p cloudPost) error {
	result, err := tx.Exec("UPDATE posts SET sync_state=0 WHERE id=? AND hlc=?", p.ID, p.HLC)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n != 0 {
		_, err = tx.Exec("UPDATE attachments SET sync_state=0,blob_state='' WHERE post_id=?", p.ID)
	}
	return err
}

func (r *cloudRun) push(ctx context.Context, after string) (string, error) {
	var p cloudPost
	var base cloudBase
	err := r.transaction(ctx, func(tx *sql.Tx) error {
		var id string
		err := tx.QueryRow("SELECT id FROM posts WHERE sync_state!=0 AND id>? ORDER BY id LIMIT 1", after).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		p, err = readCloudPost(tx, id)
		if err != nil {
			return err
		}
		if p.HLC == "" {
			p.HLC, err = nextHLC(tx, r.s.deviceID, nowMs())
			if err != nil {
				return err
			}
			if _, err = tx.Exec("UPDATE posts SET hlc=? WHERE id=?", p.HLC, id); err != nil {
				return err
			}
		}
		return readCloudMeta(tx, id, &base)
	})
	if err != nil || p.ID == "" {
		return "", err
	}
	dir, err := os.MkdirTemp("", "tori-save-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	unlock := r.s.read()
	if r.db != r.s.db {
		unlock()
		return "", errors.New("library changed during sync")
	}
	record, err := p.record(r.s.files, dir, base)
	unlock()
	if err != nil {
		return "", err
	}
	if err = ctx.Err(); err != nil {
		return "", err
	}
	system, err := r.client.Save(ctx, r.account, record)
	if err != nil {
		return "", err
	}
	if len(system) == 0 {
		return "", errors.New("missing CloudKit save metadata")
	}
	err = r.transaction(ctx, func(tx *sql.Tx) error {
		if err := writeCloudMeta(tx, p.ID, p.base(system)); err != nil {
			return err
		}
		return markUploaded(tx, p)
	})
	return p.ID, err
}
