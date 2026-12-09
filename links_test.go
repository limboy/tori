package main

import "testing"

func TestPostLinkID(t *testing.T) {
	for raw, want := range map[string]int64{
		"tori://post/42":         42,
		"tori://post/42/":        42,
		"TORI://post/7":          7,
		"tori://post/0":          0,
		"tori://post/-3":         0,
		"tori://post/abc":        0,
		"tori://localhost/a.png": 0,
		"https://post/42":        0,
		"tori://post":            0,
	} {
		got, ok := postLinkID(raw)
		if got != want || ok != (want > 0) {
			t.Errorf("postLinkID(%q) = %d, %v; want %d", raw, got, ok, want)
		}
	}
}
