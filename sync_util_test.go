package main

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

func TestULIDMonotonicAndValidPostID(t *testing.T) {
	// Reset global ULID state after test? No need as long as we pick future or test-specific timestamps,
	// or reset inside test since tests run sequentially in this package.
	ulidState.mu.Lock()
	ulidState.initialized = false
	ulidState.lastMs = 0
	ulidState.mu.Unlock()

	const baseMs = int64(1796800000000)
	prev := ""
	for i := 0; i < 1000; i++ {
		ms := baseMs
		if i > 500 && i < 600 {
			// Backwards clock jump must still produce strictly greater IDs.
			ms = baseMs - 5000
		} else if i >= 600 {
			ms = baseMs + int64(i-600)
		}
		id := newIDAt("p", ms)
		if !validPostID(id) {
			t.Fatalf("newIDAt produced invalid post id %q", id)
		}
		if len(id) != 2+26 {
			t.Fatalf("id length = %d, want 28 (%q)", len(id), id)
		}
		for _, ch := range id[2:] {
			if !strings.ContainsRune(ulidAlphabet, ch) {
				t.Fatalf("id %q contains non-Crockford char %q", id, ch)
			}
		}
		if prev != "" && id <= prev {
			t.Fatalf("non-monotonic id at %d: %q <= %q", i, id, prev)
		}
		prev = id
	}

	for _, good := range []string{"p_01", "p_0123456789abcdefghjkmnpqrs", "p_demo-1_aZ"} {
		if !validPostID(good) {
			t.Errorf("validPostID(%q) = false, want true", good)
		}
	}
	for _, bad := range []string{"", "p", "p_", "p_a", "42", "t_1234", "p_abc/def", "p_abc def", "p_" + strings.Repeat("a", 63)} {
		if validPostID(bad) {
			t.Errorf("validPostID(%q) = true, want false", bad)
		}
	}
}

func TestHLCMonotonicityRolloverAndObserve(t *testing.T) {
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "hlc.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE sync_meta (key TEXT PRIMARY KEY, value TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}

	devA := "aaaaaaaaaaaaaaaa"
	devB := "bbbbbbbbbbbbbbbb"

	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()

	h1, err := nextHLC(tx, devA, 1000)
	if err != nil {
		t.Fatal(err)
	}
	h2, err := nextHLC(tx, devA, 1000)
	if err != nil {
		t.Fatal(err)
	}
	h3, err := nextHLC(tx, devA, 900) // backwards clock
	if err != nil {
		t.Fatal(err)
	}
	if !(h1 < h2 && h2 < h3) {
		t.Fatalf("HLC order failed: %q, %q, %q", h1, h2, h3)
	}
	m3, c3, d3, ok := parseHLC(h3)
	if !ok || m3 != 1000 || c3 != 2 || d3 != devA {
		t.Fatalf("parsed h3 = (%d, %d, %q, %v)", m3, c3, d3, ok)
	}

	// Counter rollover at 0xffff increments ms and resets counter to 0.
	if err := writeLastHLC(tx, formatHLC(2000, 0xffff, devA)); err != nil {
		t.Fatal(err)
	}
	roll, err := nextHLC(tx, devA, 1500)
	if err != nil {
		t.Fatal(err)
	}
	mr, cr, _, ok := parseHLC(roll)
	if !ok || mr != 2001 || cr != 0 {
		t.Fatalf("rollover = (%d, %d, %v), want (2001, 0, true)", mr, cr, ok)
	}

	// observeHLC merges remote ahead of local.
	remote := formatHLC(5000, 7, devB)
	obs, err := observeHLC(tx, devA, remote, 3000)
	if err != nil {
		t.Fatal(err)
	}
	if obs <= remote {
		t.Fatalf("observed %q <= remote %q", obs, remote)
	}
	mo, co, do, ok := parseHLC(obs)
	if !ok || mo != 5000 || co != 8 || do != devA {
		t.Fatalf("observed parsed = (%d, %d, %q, %v)", mo, co, do, ok)
	}

	// observeHLC when local == remote takes max counter + 1.
	remoteSame := formatHLC(5000, 20, devB)
	obs2, err := observeHLC(tx, devA, remoteSame, 3000)
	if err != nil {
		t.Fatal(err)
	}
	mo2, co2, _, _ := parseHLC(obs2)
	if mo2 != 5000 || co2 != 21 {
		t.Fatalf("obs2 = (%d, %d), want (5000, 21)", mo2, co2)
	}

	// observeHLC when physical clock is ahead resets counter to 0.
	obs3, err := observeHLC(tx, devA, remoteSame, 9000)
	if err != nil {
		t.Fatal(err)
	}
	mo3, co3, _, _ := parseHLC(obs3)
	if mo3 != 9000 || co3 != 0 {
		t.Fatalf("obs3 = (%d, %d), want (9000, 0)", mo3, co3)
	}
}
