package main

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"strings"
	"testing"
)

func TestProfileAndAgentAvatars(t *testing.T) {
	a, _ := openAgents(t, "")
	st := &Settings{cfg: a.cfg}
	if got := st.Profile(); got != (Profile{}) {
		t.Fatalf("unexpected profile in old settings: %+v", got)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 128, 128))); err != nil {
		t.Fatal(err)
	}
	avatar := "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
	want := Profile{Username: "小林", Avatar: avatar}
	saved, err := st.SetProfile(Profile{Username: "  小林  ", Avatar: avatar})
	if err != nil || saved != want {
		t.Fatalf("save profile: %+v, %v", saved, err)
	}
	if _, err := a.Save("pi", AgentConfig{Name: "pi", Avatar: avatar}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Save("", AgentConfig{Name: "editor", Avatar: avatar}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SetProfile(Profile{Username: strings.Repeat("a", 41)}); err == nil {
		t.Fatal("accepted an overlong name")
	}
	for _, bad := range []string{"https://example.org/photo.jpg", "data:image/png;base64,YWJj", avatar[:len(avatar)-8]} {
		if _, err := st.SetProfile(Profile{Avatar: bad}); err == nil {
			t.Fatal("accepted an invalid profile avatar")
		}
		if _, err := a.Save("pi", AgentConfig{Name: "pi", Avatar: bad}); err == nil {
			t.Fatal("accepted an invalid agent avatar")
		}
	}
	cfg := loadConfig(st.cfg.path)
	if cfg.get().Profile != want {
		t.Fatal("profile did not survive a reload")
	}
	list := (&Agents{cfg: cfg}).List()
	if len(list) != 2 || list[0].Avatar != avatar || list[1].Avatar != avatar {
		t.Fatal("agent avatars did not survive a reload")
	}
	if _, err := st.SetProfile(Profile{Username: want.Username}); err != nil {
		t.Fatal(err)
	}
	if cleared := loadConfig(st.cfg.path).get(); cleared.Profile.Avatar != "" || cleared.Agents[0].Avatar != avatar {
		t.Fatal("removing the profile avatar should leave agent avatars alone")
	}
}
