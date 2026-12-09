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

	if _, _, _, ok := parseHLC(starterHLC); !ok {
		t.Fatalf("starterHLC %q failed parseHLC", starterHLC)
	}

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
	if !(starterHLC < h1 && h1 < h2 && h2 < h3) {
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

func TestFractionalPosKeyBetween(t *testing.T) {
	checkValid := func(k string) {
		t.Helper()
		if !validPosKey(k) {
			t.Fatalf("invalid generated key %q", k)
		}
	}

	// 200 sequential appends.
	cur := ""
	for i := 0; i < 200; i++ {
		next, err := posKeyBetween(cur, "")
		if err != nil {
			t.Fatalf("append %d: %v", i, err)
		}
		checkValid(next)
		if cur != "" && !(cur < next) {
			t.Fatalf("append %d out of order: %q >= %q", i, cur, next)
		}
		cur = next
	}

	// 200 sequential prepends.
	cur = "a"
	for i := 0; i < 200; i++ {
		prev, err := posKeyBetween("", cur)
		if err != nil {
			t.Fatalf("prepend %d: %v", i, err)
		}
		checkValid(prev)
		if !(prev < cur) {
			t.Fatalf("prepend %d out of order: %q >= %q", i, prev, cur)
		}
		cur = prev
	}

	// 200 repeated bisections between neighbors, alternating left and right sides.
	lo, hi := "a", "b"
	for i := 0; i < 200; i++ {
		mid, err := posKeyBetween(lo, hi)
		if err != nil {
			t.Fatalf("bisect %d between %q and %q: %v", i, lo, hi, err)
		}
		checkValid(mid)
		if !(lo < mid && mid < hi) {
			t.Fatalf("bisect %d invariant failed: %q < %q < %q", i, lo, mid, hi)
		}
		if i%2 == 0 {
			lo = mid
		} else {
			hi = mid
		}
	}

	// Batch generation produces strictly increasing balanced keys.
	batch, err := posKeysBetween("a", "b", 15)
	if err != nil {
		t.Fatal(err)
	}
	if len(batch) != 15 {
		t.Fatalf("batch len = %d, want 15", len(batch))
	}
	prev := "a"
	for i, k := range batch {
		checkValid(k)
		if !(prev < k && k < "b") {
			t.Fatalf("batch[%d] = %q out of bounds (%q..\"b\")", i, k, prev)
		}
		prev = k
	}
}

func TestComputeTagReorder(t *testing.T) {
	base := []tagPos{
		{id: "A", pos: "a"},
		{id: "B", pos: "b"},
		{id: "C", pos: "c"},
		{id: "D", pos: "d"},
	}

	// No-op returns empty updates.
	noop, err := computeTagReorder(base, []string{"A", "B", "C", "D"})
	if err != nil || len(noop) != 0 {
		t.Fatalf("noop = %v, %v", noop, err)
	}

	// Single-item move updates exactly 1 tag.
	one, err := computeTagReorder(base, []string{"A", "D", "B", "C"})
	if err != nil {
		t.Fatal(err)
	}
	if len(one) != 1 || one["D"] == "" {
		t.Fatalf("single move updated %v, want only D", one)
	}
	if !("a" < one["D"] && one["D"] < "b") {
		t.Fatalf("moved D pos = %q, want between a and b", one["D"])
	}

	// Full reversal yields strictly increasing order.
	revDesired := []string{"D", "C", "B", "A"}
	rev, err := computeTagReorder(base, revDesired)
	if err != nil {
		t.Fatal(err)
	}
	merged := map[string]string{"A": "a", "B": "b", "C": "c", "D": "d"}
	for id, p := range rev {
		merged[id] = p
	}
	for i := 1; i < len(revDesired); i++ {
		if !(merged[revDesired[i-1]] < merged[revDesired[i]]) {
			t.Fatalf("reversed order failed at %d: %v", i, merged)
		}
	}

	// Duplicate positions are healed into strictly increasing positions with a single update.
	dups := []tagPos{
		{id: "A", pos: "a"},
		{id: "B", pos: "a"},
		{id: "C", pos: "b"},
	}
	healed, err := computeTagReorder(dups, []string{"A", "B", "C"})
	if err != nil {
		t.Fatal(err)
	}
	if len(healed) != 1 {
		t.Fatalf("healed len = %d (%v), want 1", len(healed), healed)
	}
	healedPos := map[string]string{"A": "a", "B": "a", "C": "b"}
	for id, p := range healed {
		if !validPosKey(p) {
			t.Fatalf("healed pos %q for %s is invalid", p, id)
		}
		healedPos[id] = p
	}
	if !(healedPos["A"] < healedPos["B"] && healedPos["B"] < healedPos["C"]) {
		t.Fatalf("healed positions not strictly increasing: %v", healedPos)
	}
}
