package main

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
)

const (
	// deletedRef marks a reply_to target whose post was purged for good.
	deletedRef = "deleted"

	ulidAlphabet = "0123456789abcdefghjkmnpqrstvwxyz"
)

var ulidEncodeTable [256]int

func init() {
	for i := range ulidEncodeTable {
		ulidEncodeTable[i] = -1
	}
	for i := 0; i < len(ulidAlphabet); i++ {
		ulidEncodeTable[ulidAlphabet[i]] = i
	}
}

var ulidState struct {
	mu          sync.Mutex
	initialized bool
	lastMs      int64
	lastRand    [10]byte
}

// newID generates a globally unique, lexicographically sortable ID with prefix.
func newID(prefix string) string {
	return newIDAt(prefix, nowMs())
}

// newIDAt generates a monotonic ULID-based ID for the given millisecond timestamp.
func newIDAt(prefix string, ms int64) string {
	if ms < 0 {
		ms = 0
	}
	ulidState.mu.Lock()
	var r [10]byte
	if !ulidState.initialized || ms > ulidState.lastMs {
		if _, err := rand.Read(r[:]); err != nil {
			panic(err)
		}
		ulidState.lastMs = ms
		ulidState.lastRand = r
		ulidState.initialized = true
	} else {
		ms = ulidState.lastMs
		r = ulidState.lastRand
		overflow := true
		for i := len(r) - 1; i >= 0; i-- {
			r[i]++
			if r[i] != 0 {
				overflow = false
				break
			}
		}
		if overflow {
			ms++
			ulidState.lastMs = ms
		}
		ulidState.lastRand = r
	}
	ulidState.mu.Unlock()

	return prefix + "_" + encodeULID(uint64(ms), r)
}

func encodeULID(ms uint64, r [10]byte) string {
	var buf [26]byte
	t := ms & ((1 << 48) - 1)
	buf[0] = ulidAlphabet[(t>>45)&0x1f]
	buf[1] = ulidAlphabet[(t>>40)&0x1f]
	buf[2] = ulidAlphabet[(t>>35)&0x1f]
	buf[3] = ulidAlphabet[(t>>30)&0x1f]
	buf[4] = ulidAlphabet[(t>>25)&0x1f]
	buf[5] = ulidAlphabet[(t>>20)&0x1f]
	buf[6] = ulidAlphabet[(t>>15)&0x1f]
	buf[7] = ulidAlphabet[(t>>10)&0x1f]
	buf[8] = ulidAlphabet[(t>>5)&0x1f]
	buf[9] = ulidAlphabet[t&0x1f]

	encode40(buf[10:18], r[0:5])
	encode40(buf[18:26], r[5:10])
	return string(buf[:])
}

func encode40(dst []byte, src []byte) {
	dst[0] = ulidAlphabet[(src[0]&0xf8)>>3]
	dst[1] = ulidAlphabet[((src[0]&0x07)<<2)|((src[1]&0xc0)>>6)]
	dst[2] = ulidAlphabet[(src[1]&0x3e)>>1]
	dst[3] = ulidAlphabet[((src[1]&0x01)<<4)|((src[2]&0xf0)>>4)]
	dst[4] = ulidAlphabet[((src[2]&0x0f)<<1)|((src[3]&0x80)>>7)]
	dst[5] = ulidAlphabet[(src[3]&0x7c)>>2]
	dst[6] = ulidAlphabet[((src[3]&0x03)<<3)|((src[4]&0xe0)>>5)]
	dst[7] = ulidAlphabet[src[4]&0x1f]
}

// validPostID reports whether s is a well-formed post ID ("p_<chars>").
func validPostID(s string) bool {
	if !strings.HasPrefix(s, "p_") || len(s) < 4 || len(s) > 64 {
		return false
	}
	for i := 2; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

func newDeviceID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func formatHLC(ms int64, counter uint16, deviceID string) string {
	return fmt.Sprintf("%015d-%04x-%s", ms, counter, deviceID)
}

func parseHLC(s string) (ms int64, counter uint16, deviceID string, ok bool) {
	a, rest, found := strings.Cut(s, "-")
	if !found || len(a) != 15 {
		return 0, 0, "", false
	}
	b, dev, found := strings.Cut(rest, "-")
	if !found || len(b) != 4 || dev == "" {
		return 0, 0, "", false
	}
	m, err := strconv.ParseInt(a, 10, 64)
	if err != nil || m < 0 {
		return 0, 0, "", false
	}
	c, err := strconv.ParseUint(b, 16, 16)
	if err != nil {
		return 0, 0, "", false
	}
	return m, uint16(c), dev, true
}

func readLastHLC(tx *sql.Tx) (ms int64, counter uint16, hasPrev bool, err error) {
	var raw string
	err = tx.QueryRow(`SELECT value FROM sync_meta WHERE key = 'last_hlc'`).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, 0, false, nil
	}
	if err != nil {
		return 0, 0, false, err
	}
	m, c, _, ok := parseHLC(raw)
	if !ok {
		return 0, 0, false, nil
	}
	return m, c, true, nil
}

func writeLastHLC(tx *sql.Tx, hlc string) error {
	_, err := tx.Exec(`INSERT OR REPLACE INTO sync_meta (key, value) VALUES ('last_hlc', ?)`, hlc)
	return err
}

// nextHLC advances the local Hybrid Logical Clock inside tx and persists it to sync_meta.
func nextHLC(tx *sql.Tx, deviceID string, now int64) (string, error) {
	if deviceID == "" {
		return "", errors.New("missing device_id")
	}
	if now < 0 {
		now = 0
	}
	lastMs, lastCounter, hasPrev, err := readLastHLC(tx)
	if err != nil {
		return "", err
	}
	ms := now
	var counter uint16
	if hasPrev && now <= lastMs {
		ms = lastMs
		if lastCounter == 0xffff {
			ms++
			counter = 0
		} else {
			counter = lastCounter + 1
		}
	}
	hlc := formatHLC(ms, counter, deviceID)
	if err := writeLastHLC(tx, hlc); err != nil {
		return "", err
	}
	return hlc, nil
}

// observeHLC advances the local HLC on receiving a remote HLC and persists it to sync_meta.
func observeHLC(tx *sql.Tx, deviceID string, remote string, now int64) (string, error) {
	if deviceID == "" {
		return "", errors.New("missing device_id")
	}
	remMs, remCounter, _, ok := parseHLC(remote)
	if !ok {
		return "", fmt.Errorf("invalid remote HLC %q", remote)
	}
	if now < 0 {
		now = 0
	}
	lastMs, lastCounter, hasPrev, err := readLastHLC(tx)
	if err != nil {
		return "", err
	}
	if !hasPrev {
		lastMs = 0
		lastCounter = 0
	}

	ms := max(now, remMs)
	if hasPrev {
		ms = max(ms, lastMs)
	}

	var counter uint16
	switch {
	case hasPrev && ms == lastMs && ms == remMs:
		c := max(lastCounter, remCounter)
		if c == 0xffff {
			ms++
			counter = 0
		} else {
			counter = c + 1
		}
	case hasPrev && ms == lastMs:
		if lastCounter == 0xffff {
			ms++
			counter = 0
		} else {
			counter = lastCounter + 1
		}
	case ms == remMs:
		if remCounter == 0xffff {
			ms++
			counter = 0
		} else {
			counter = remCounter + 1
		}
	default:
		counter = 0
	}

	hlc := formatHLC(ms, counter, deviceID)
	if err := writeLastHLC(tx, hlc); err != nil {
		return "", err
	}
	return hlc, nil
}
