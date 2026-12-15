package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"tori/modules/cloudsync"
)

// cloudProfile is how other devices show the posts this Mac writes: the
// user's name and avatar, and the agents'. It lives in a zone of its own,
// which only this Mac writes. Avatars travel as PNG assets; an avatar field
// is an index into the record's assets, or -1 for none.
type cloudProfile struct {
	Version  int                 `json:"version"`
	Username string              `json:"username,omitempty"`
	Avatar   int                 `json:"avatar"`
	Agents   []cloudProfileAgent `json:"agents,omitempty"`
}

type cloudProfileAgent struct {
	Name   string `json:"name"`
	Avatar int    `json:"avatar"`
}

// profileRecord encodes the profile, the avatar images it refers to and a
// digest of both, so an unchanged profile isn't uploaded again.
func profileRecord(p Profile, agents []AgentConfig) (payload []byte, images [][]byte, digest string) {
	add := func(avatar string) int {
		encoded, ok := strings.CutPrefix(avatar, "data:image/png;base64,")
		if !ok {
			return -1
		}
		data, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil || len(data) == 0 {
			return -1
		}
		images = append(images, data)
		return len(images) - 1
	}
	out := cloudProfile{Version: 1, Username: p.Username, Avatar: add(p.Avatar)}
	for _, a := range agents {
		out.Agents = append(out.Agents, cloudProfileAgent{Name: a.Name, Avatar: add(a.Avatar)})
	}
	payload, _ = json.Marshal(out)
	h := sha256.New()
	h.Write(payload)
	for _, image := range images {
		h.Write(image)
	}
	return payload, images, hex.EncodeToString(h.Sum(nil))
}

// pushProfile uploads the profile when it changed since the last upload
// from this library.
func (r *cloudRun) pushProfile(ctx context.Context) error {
	payload, images, digest := profileRecord(r.profile, r.agents)
	var last string
	if err := r.transaction(ctx, func(tx *sql.Tx) error { return readCloudMeta(tx, "profile", &last) }); err != nil {
		return err
	}
	if last == digest {
		return nil
	}
	dir, err := os.MkdirTemp("", "tori-profile-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	assets := make([]string, len(images))
	for i, image := range images {
		assets[i] = filepath.Join(dir, fmt.Sprintf("avatar-%d.png", i))
		if err := os.WriteFile(assets[i], image, 0o600); err != nil {
			return err
		}
	}
	if err := r.client.SaveProfile(ctx, r.account, cloudsync.Record{Payload: payload, Assets: assets}); err != nil {
		return err
	}
	return r.transaction(ctx, func(tx *sql.Tx) error { return writeCloudMeta(tx, "profile", digest) })
}
