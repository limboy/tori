package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"log"
	"os"
	"slices"
	"strings"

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
			if _, err := tx.Exec("UPDATE tags SET sync_state=1"); err != nil {
				return err
			}
			if err := writeCloudMeta(tx, "tagsMigrated", true); err != nil {
				return err
			}
		} else if previous != account {
			return errors.New("this library is linked to a different iCloud account or container. Switch back to resume sync")
		} else {
			var migrated bool
			if err := readCloudMeta(tx, "tagsMigrated", &migrated); err != nil {
				return err
			}
			if !migrated {
				if _, err := tx.Exec("UPDATE tags SET sync_state=1"); err != nil {
					return err
				}
				ids, err := queryStrings(tx, `SELECT DISTINCT pt.post_id FROM post_tags pt JOIN posts p ON p.id = pt.post_id
 WHERE pt.deleted_at IS NULL AND p.purged_at IS NULL`)
				if err != nil {
					return err
				}
				now := nowMs()
				for _, id := range ids {
					hlc, err := nextHLC(tx, r.s.deviceID, now)
					if err != nil {
						return err
					}
					if _, err := tx.Exec("UPDATE posts SET hlc=?, sync_state=1 WHERE id=?", hlc, id); err != nil {
						return err
					}
				}
				if err := writeCloudMeta(tx, "tagsMigrated", true); err != nil {
					return err
				}
			}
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
	if err := r.pullTags(ctx); err != nil {
		return err
	}
	afterTag := ""
	for {
		id, err := r.pushTag(ctx, afterTag)
		if err != nil {
			return err
		}
		if id == "" {
			break
		}
		afterTag = id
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

func (r *cloudRun) pullTags(ctx context.Context) error {
	var initialToken []byte
	if err := r.transaction(ctx, func(tx *sql.Tx) error { return readCloudMeta(tx, "tagsToken", &initialToken) }); err != nil {
		return err
	}
	token := initialToken
	restarted := false
	var collected []cloudsync.Record
	indexByName := map[string]int{}
	for {
		page, err := r.client.FetchTags(ctx, r.account, token)
		if err != nil {
			return err
		}
		if page.Expired && len(token) > 0 && !restarted {
			restarted = true
			token = nil
			collected = nil
			clear(indexByName)
			continue
		}
		if len(page.Token) == 0 {
			return errors.New("missing CloudKit change token")
		}
		for _, rec := range page.Records {
			if idx, ok := indexByName[rec.Name]; ok {
				collected[idx] = rec
			} else {
				indexByName[rec.Name] = len(collected)
				collected = append(collected, rec)
			}
		}
		token = page.Token
		if !page.More {
			break
		}
	}
	if len(collected) == 0 && bytes.Equal(initialToken, token) {
		return nil
	}
	return r.applyTags(ctx, collected, token)
}

func tagWins(aID, bID string) bool {
	aStarter := strings.HasPrefix(aID, "t_starter_")
	bStarter := strings.HasPrefix(bID, "t_starter_")
	if aStarter != bStarter {
		return aStarter
	}
	return aID < bID
}

func remapTagPosts(tx *sql.Tx, deviceID, fromID, toID string, now int64, hlc string) error {
	postIDs, err := queryStrings(tx, `SELECT post_id FROM post_tags WHERE tag_id=? AND deleted_at IS NULL`, fromID)
	if err != nil {
		return err
	}
	for _, postID := range postIDs {
		postHLC, err := nextHLC(tx, deviceID, now)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO post_tags(post_id,tag_id,updated_at,hlc,sync_state) VALUES(?,?,?,?,1)
 ON CONFLICT(post_id,tag_id) DO UPDATE SET deleted_at=NULL,updated_at=excluded.updated_at,hlc=excluded.hlc,sync_state=1`,
			postID, toID, now, postHLC); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE post_tags SET deleted_at=?,updated_at=?,hlc=?,sync_state=1 WHERE post_id=? AND tag_id=? AND deleted_at IS NULL`,
			now, now, postHLC, postID, fromID); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE posts SET hlc=?,sync_state=1 WHERE id=?`, postHLC, postID); err != nil {
			return err
		}
	}
	return nil
}

func (r *cloudRun) applyTags(ctx context.Context, records []cloudsync.Record, token []byte) error {
	changed := false
	err := r.transaction(ctx, func(tx *sql.Tx) error {
		var tombstones, alives []cloudTag
		for _, rec := range records {
			remote, err := decodeCloudTag(rec)
			if err != nil {
				return err
			}
			var base cloudTagBase
			if err := readCloudMeta(tx, "tag."+remote.ID, &base); err != nil {
				return err
			}
			if base.HLC == remote.HLC {
				continue
			}
			if _, err := observeHLC(tx, r.s.deviceID, remote.HLC, nowMs()); err != nil {
				return err
			}
			if err := writeCloudMeta(tx, "tag."+remote.ID, cloudTagBase{System: rec.System, HLC: remote.HLC}); err != nil {
				return err
			}
			local, err := readCloudTag(tx, remote.ID)
			hasLocal := err == nil
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			if hasLocal && local.HLC == remote.HLC {
				if _, err := tx.Exec("UPDATE tags SET sync_state=0 WHERE id=? AND hlc=?", local.ID, local.HLC); err != nil {
					return err
				}
				continue
			}
			// Delete is terminal for a tag ID.
			if hasLocal && local.Deleted != nil && remote.Deleted == nil {
				hlc, err := nextHLC(tx, r.s.deviceID, nowMs())
				if err != nil {
					return err
				}
				if _, err := tx.Exec("UPDATE tags SET hlc=?,sync_state=1 WHERE id=?", hlc, local.ID); err != nil {
					return err
				}
				changed = true
				continue
			}
			if remote.Deleted != nil {
				tombstones = append(tombstones, remote)
			} else if hasLocal && local.dirty && local.HLC > remote.HLC {
				hlc, err := nextHLC(tx, r.s.deviceID, nowMs())
				if err != nil {
					return err
				}
				if _, err := tx.Exec("UPDATE tags SET hlc=?,sync_state=1 WHERE id=?", hlc, local.ID); err != nil {
					return err
				}
				changed = true
			} else {
				alives = append(alives, remote)
			}
		}
		for _, t := range tombstones {
			t.dirty = false
			if err := putCloudTag(tx, t); err != nil {
				return err
			}
			changed = true
		}
		// Park changing active names temporarily so rename chains and swaps never hit UNIQUE errors.
		for _, t := range alives {
			var cur string
			err := tx.QueryRow(`SELECT name FROM tags WHERE id=? AND deleted_at IS NULL`, t.ID).Scan(&cur)
			if err == nil && cur != t.Name {
				if _, err := tx.Exec(`UPDATE tags SET name=? WHERE id=?`, "/\x01"+t.ID, t.ID); err != nil {
					return err
				}
			} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		for _, remote := range alives {
			var otherID string
			err := tx.QueryRow(`SELECT id FROM tags WHERE id!=? AND deleted_at IS NULL AND name=? COLLATE NOCASE`, remote.ID, remote.Name).Scan(&otherID)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			if errors.Is(err, sql.ErrNoRows) {
				remote.dirty = false
				if err := putCloudTag(tx, remote); err != nil {
					return err
				}
			} else if tagWins(remote.ID, otherID) {
				now := nowMs()
				hlc, err := nextHLC(tx, r.s.deviceID, now)
				if err != nil {
					return err
				}
				if _, err := tx.Exec(`UPDATE tags SET deleted_at=?,updated_at=?,hlc=?,sync_state=1 WHERE id=?`, now, now, hlc, otherID); err != nil {
					return err
				}
				remote.dirty = false
				if err := putCloudTag(tx, remote); err != nil {
					return err
				}
				if err := remapTagPosts(tx, r.s.deviceID, otherID, remote.ID, now, hlc); err != nil {
					return err
				}
			} else {
				now := nowMs()
				hlc, err := nextHLC(tx, r.s.deviceID, now)
				if err != nil {
					return err
				}
				if err := remapTagPosts(tx, r.s.deviceID, remote.ID, otherID, now, hlc); err != nil {
					return err
				}
				remote.Deleted = &now
				remote.Updated = now
				remote.HLC = hlc
				remote.dirty = true
				if err := putCloudTag(tx, remote); err != nil {
					return err
				}
			}
			changed = true
		}
		return writeCloudMeta(tx, "tagsToken", token)
	})
	if err == nil && changed {
		r.changed = true
	}
	return err
}

func (r *cloudRun) pushTag(ctx context.Context, after string) (string, error) {
	var t cloudTag
	var base cloudTagBase
	err := r.transaction(ctx, func(tx *sql.Tx) error {
		var id string
		err := tx.QueryRow("SELECT id FROM tags WHERE sync_state!=0 AND id>? ORDER BY id LIMIT 1", after).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		t, err = readCloudTag(tx, id)
		if err != nil {
			return err
		}
		if t.HLC == "" {
			t.HLC, err = nextHLC(tx, r.s.deviceID, nowMs())
			if err != nil {
				return err
			}
			if _, err = tx.Exec("UPDATE tags SET hlc=? WHERE id=?", t.HLC, id); err != nil {
				return err
			}
		}
		return readCloudMeta(tx, "tag."+id, &base)
	})
	if err != nil || t.ID == "" {
		return "", err
	}
	record, err := t.record(base)
	if err != nil {
		return "", err
	}
	if err = ctx.Err(); err != nil {
		return "", err
	}
	system, err := r.client.SaveTag(ctx, r.account, record)
	if err != nil {
		return "", err
	}
	if len(system) == 0 {
		return "", errors.New("missing CloudKit save metadata")
	}
	err = r.transaction(ctx, func(tx *sql.Tx) error {
		if err := writeCloudMeta(tx, "tag."+t.ID, cloudTagBase{System: system, HLC: t.HLC}); err != nil {
			return err
		}
		_, err := tx.Exec("UPDATE tags SET sync_state=0 WHERE id=? AND hlc=?", t.ID, t.HLC)
		return err
	})
	return t.ID, err
}

func (r *cloudRun) hasMissingTags(ctx context.Context, posts []cloudPost) (bool, error) {
	missing := false
	err := r.transaction(ctx, func(tx *sql.Tx) error {
		seen := map[string]bool{}
		for _, p := range posts {
			if p.Purged != nil || p.Tags == nil {
				continue
			}
			for _, tid := range *p.Tags {
				if seen[tid] {
					continue
				}
				seen[tid] = true
				var exists int
				err := tx.QueryRow("SELECT 1 FROM tags WHERE id=?", tid).Scan(&exists)
				if errors.Is(err, sql.ErrNoRows) {
					missing = true
					return nil
				}
				if err != nil {
					return err
				}
			}
		}
		return nil
	})
	return missing, err
}

func mergeTags3Way(base, local, incoming []string, baseSynced, localDirty bool) []string {
	if !baseSynced {
		return sortedUniqueStrings(append(slices.Clone(local), incoming...))
	}
	if !localDirty {
		return sortedUniqueStrings(incoming)
	}
	baseSet := make(map[string]bool, len(base))
	for _, id := range base {
		baseSet[id] = true
	}
	localSet := make(map[string]bool, len(local))
	for _, id := range local {
		localSet[id] = true
	}
	out := make(map[string]bool, len(incoming))
	for _, id := range incoming {
		out[id] = true
	}
	for _, id := range local {
		if !baseSet[id] {
			out[id] = true
		}
	}
	for _, id := range base {
		if !localSet[id] {
			delete(out, id)
		}
	}
	res := make([]string, 0, len(out))
	for id := range out {
		res = append(res, id)
	}
	slices.Sort(res)
	return res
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
	decoded := make([]cloudPost, len(page.Records))
	for i, record := range page.Records {
		p, err := decodeCloudPost(record)
		if err != nil {
			return nil, false, err
		}
		decoded[i] = p
	}
	if missing, err := r.hasMissingTags(ctx, decoded); err != nil {
		return nil, false, err
	} else if missing {
		if err := r.pullTags(ctx); err != nil {
			return nil, false, err
		}
	}
	for i, p := range decoded {
		if err = r.apply(ctx, p, page.Records[i].System); err != nil {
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
	if remote.Purged == nil && remote.Tags == nil {
		incoming.TagsSynced = base.TagsSynced
		incoming.Tags = base.Tags
	}
	if err = writeCloudMeta(tx, remote.ID, incoming); err != nil {
		return err
	}
	if local.HLC == remote.HLC {
		if err = markUploaded(tx, local); err != nil {
			return err
		}
		return tx.Commit()
	}

	// Purges are terminal. Otherwise merge favorite, pinned, trash and tags
	// separately from content, using the last acknowledged snapshot as the
	// common base.
	keepLocal := local.Purged != nil
	tagsDiffer := false
	var mergedTags []string
	if remote.Purged == nil && remote.Tags != nil {
		var localTags []string
		if local.Tags != nil {
			localTags = *local.Tags
		}
		mergedTags = mergeTags3Way(base.Tags, localTags, incoming.Tags, base.TagsSynced, local.dirty && local.Purged == nil)
		tagsDiffer = !slices.Equal(mergedTags, incoming.Tags)
	}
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
	if keepLocal || remote.Favorite != incoming.Favorite || remote.Pinned != incoming.Pinned || (remote.Deleted != nil) != incoming.Trashed || tagsDiffer {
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
		if err == nil && local.Purged == nil && remote.Purged == nil && remote.Tags != nil {
			err = setTags(tx, local.ID, mergedTags, nowMs(), remote.HLC)
		}
	} else {
		if remote.Purged == nil && remote.Tags != nil {
			remote.Tags = &mergedTags
		}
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
		if _, err = tx.Exec("UPDATE attachments SET sync_state=0,blob_state='' WHERE post_id=?", p.ID); err != nil {
			return err
		}
		_, err = tx.Exec("UPDATE post_tags SET sync_state=0 WHERE post_id=?", p.ID)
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
