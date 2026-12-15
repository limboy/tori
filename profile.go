package main

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image/png"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo"
)

// Profile is local to the app. Changing it updates existing posts too.
type Profile struct {
	Username string `json:"username"`
	Avatar   string `json:"avatar,omitempty"`
}

var ProfileChanged = mygo.NewEvent[Profile]("tori:profile")

// Settings keeps a small square thumbnail, never a path or remote URL.
func checkAvatar(avatar string) error {
	if avatar == "" {
		return nil
	}
	encoded, ok := strings.CutPrefix(avatar, "data:image/png;base64,")
	invalid := errors.New("choose a valid avatar image")
	if !ok || len(encoded) > 128*1024 {
		return invalid
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return invalid
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width != cfg.Height || cfg.Width > 128 {
		return invalid
	}
	if _, err := png.Decode(bytes.NewReader(data)); err != nil {
		return invalid
	}
	return nil
}

func (st *Settings) Profile() Profile {
	return st.cfg.get().Profile
}

func (st *Settings) SetProfile(p Profile) (Profile, error) {
	p.Username = strings.Join(strings.Fields(p.Username), " ")
	if utf8.RuneCountInString(p.Username) > 40 {
		return Profile{}, errors.New("usernames are 40 characters at most")
	}
	if err := checkAvatar(p.Avatar); err != nil {
		return Profile{}, err
	}
	if err := st.cfg.update(func(c *configData) { c.Profile = p }); err != nil {
		return Profile{}, err
	}
	ProfileChanged.Broadcast(p)
	onLocalChange()
	return p, nil
}
