package main

import "testing"

func TestPostLinkID(t *testing.T) {
	for raw, want := range map[string]string{
		"tori://post/p_01jabcdef1234567890ghjkmn":  "p_01jabcdef1234567890ghjkmn",
		"tori://post/p_01jabcdef1234567890ghjkmn/": "p_01jabcdef1234567890ghjkmn",
		"TORI://post/p_ab":                         "p_ab",
		"tori://post/p_a-b_1":                      "p_a-b_1",
		"tori://post/42":                           "",
		"tori://post/0":                            "",
		"tori://post/-3":                           "",
		"tori://post/abc":                          "",
		"tori://post/p_":                           "",
		"tori://post/p_a/b":                        "",
		"tori://localhost/a.png":                   "",
		"https://post/p_01jabcdef1234567890ghjkmn": "",
		"tori://post":                              "",
	} {
		got, ok := postLinkID(raw)
		if got != want || ok != (want != "") {
			t.Errorf("postLinkID(%q) = %q, %v; want %q", raw, got, ok, want)
		}
	}
}
