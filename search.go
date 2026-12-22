package main

import (
	"strings"
	"unicode"
)

// searchTerms splits what the user searched for into the words a post must
// all hold, in any order. "Words in quotes", straight or curly, stay
// together. src/search.ts and the iPhone app split a search the same way.
func searchTerms(search string) []string {
	var terms []string
	var word strings.Builder
	quoted := false
	end := func() {
		if t := strings.TrimSpace(word.String()); t != "" {
			terms = append(terms, t)
		}
		word.Reset()
	}
	for _, r := range search {
		switch {
		case r == '"' || r == '“' || r == '”':
			end()
			quoted = !quoted
		case !quoted && unicode.IsSpace(r):
			end()
		default:
			word.WriteRune(r)
		}
	}
	end()
	if len(terms) == 0 {
		// Only quote marks: look for them as they are.
		if s := strings.TrimSpace(search); s != "" {
			return []string{s}
		}
	}
	return terms
}

// searchWhere is the conditions, on posts as p, that a search asks for: each
// of its words in the post's text, its title or the name of a file on it.
func searchWhere(search string) (where []string, args []any) {
	escape := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	for _, term := range searchTerms(search) {
		like := "%" + escape.Replace(term) + "%"
		where = append(where, `(p.body LIKE ? ESCAPE '\' OR p.title LIKE ? ESCAPE '\' OR EXISTS (SELECT 1 FROM attachments a WHERE a.post_id = p.id AND a.deleted_at IS NULL AND a.name LIKE ? ESCAPE '\'))`)
		args = append(args, like, like, like)
	}
	return where, args
}
