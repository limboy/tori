package main

import (
	"slices"
	"testing"
)

func TestSearchTerms(t *testing.T) {
	for _, c := range []struct {
		in   string
		want []string
	}{
		{"", nil},
		{"  ", nil},
		{"fence", []string{"fence"}},
		{"  fence   strawberry ", []string{"fence", "strawberry"}},
		{"草莓\u3000围栏", []string{"草莓", "围栏"}},
		{`"strawberry bed" fence`, []string{"strawberry bed", "fence"}},
		{"“strawberry bed”", []string{"strawberry bed"}},
		// Still typing the closing quote.
		{`fence "strawberry b`, []string{"fence", "strawberry b"}},
		{`"`, []string{`"`}},
	} {
		if got := searchTerms(c.in); !slices.Equal(got, c.want) {
			t.Errorf("searchTerms(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestSearchFindsEveryWordInAnyOrder(t *testing.T) {
	posts, _, files := openTestWithTags(t)
	att, err := files.Add("fence-plan.pdf", "application/pdf", []byte("x"))
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range []NewPost{
		{Body: "The silkies found the strawberry bed. Fence goes up this weekend."},
		{Body: "Strawberry jam"},
		{Title: "Strawberry notes", Body: "Nothing about it here"},
		{Body: "The strawberry plan", Attachments: []string{att.ID}},
	} {
		if _, err := posts.Create(in); err != nil {
			t.Fatal(err)
		}
	}
	for search, want := range map[string]int{
		"strawberry":        4,
		"fence strawberry":  2, // one in its text, one by its file's name
		"notes nothing":     1, // a word in the title, another in the text
		`"strawberry bed"`:  1,
		`"bed strawberry"`:  0,
		"strawberry potato": 0,
		"100% strawberry":   0,
	} {
		page, err := posts.List(Query{View: "all", Search: search})
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Posts) != want {
			t.Errorf("searching %q found %d posts, want %d", search, len(page.Posts), want)
		}
	}
}
