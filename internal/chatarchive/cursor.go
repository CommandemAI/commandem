package chatarchive

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"strings"
	"time"
)

type witness struct {
	Kind   string `json:"kind"`
	Start  int64  `json:"start"`
	End    int64  `json:"end"`
	Digest string `json:"digest"`
}
type cursorState struct {
	Version     int          `json:"version"`
	Purpose     string       `json:"purpose"`
	Codec       string       `json:"codec"`
	Issued      int64        `json:"issued"`
	Expires     int64        `json:"expires"`
	Scope       string       `json:"scope"`
	Identity    fileIdentity `json:"identity"`
	InitialSize int64        `json:"initial_size"`
	Ceiling     int64        `json:"ceiling"`
	Next        int64        `json:"next"`
	LastSize    int64        `json:"last_size"`
	LastMtime   int64        `json:"last_mtime"`
	TailPending bool         `json:"tail_pending"`
	Witnesses   []witness    `json:"witnesses"`
}

func derived(key [32]byte, purpose string) []byte {
	mac := hmac.New(sha256.New, key[:])
	mac.Write([]byte("commandem.chat-archive." + purpose + ".v1"))
	return mac.Sum(nil)
}
func opaqueID(key [32]byte, purpose string, values ...any) string {
	mac := hmac.New(sha256.New, derived(key, purpose))
	raw, _ := json.Marshal(values)
	mac.Write(raw)
	return hex.EncodeToString(mac.Sum(nil))
}
func scopeDigest(key [32]byte, scope Scope) string { return opaqueID(key, "scope", scope) }
func newAEAD(key [32]byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(derived(key, "cursor"))
	if err != nil {
		return nil, fail("key_unavailable")
	}
	return cipher.NewGCM(block)
}
func (r *Reader) encodeCursor(key [32]byte, state cursorState) (string, error) {
	raw, err := json.Marshal(state)
	if err != nil {
		return "", fail("invalid_cursor")
	}
	aead, err := newAEAD(key)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err = io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fail("key_unavailable")
	}
	sealed := aead.Seal(nonce, nonce, raw, []byte(cursorPurpose))
	token := "ca1." + base64.RawURLEncoding.EncodeToString(sealed)
	if len(token) > r.limits.cursor {
		return "", fail("cursor_budget")
	}
	return token, nil
}
func (r *Reader) decodeCursor(key [32]byte, token, scope string) (cursorState, error) {
	var state cursorState
	if len(token) > r.limits.cursor || !strings.HasPrefix(token, "ca1.") {
		return state, fail("invalid_cursor")
	}
	sealed, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(token, "ca1."))
	if err != nil {
		return state, fail("invalid_cursor")
	}
	aead, err := newAEAD(key)
	if err != nil {
		return state, err
	}
	if len(sealed) < aead.NonceSize()+aead.Overhead() {
		return state, fail("invalid_cursor")
	}
	raw, err := aead.Open(nil, sealed[:aead.NonceSize()], sealed[aead.NonceSize():], []byte(cursorPurpose))
	if err != nil {
		return state, fail("invalid_cursor")
	}
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&state) != nil {
		return state, fail("invalid_cursor")
	}
	var trailing any
	if decoder.Decode(&trailing) != io.EOF {
		return state, fail("invalid_cursor")
	}
	now := r.now().Unix()
	if state.Version != 1 || state.Purpose != cursorPurpose || state.Codec != Codec || !hmac.Equal([]byte(state.Scope), []byte(scope)) {
		return state, fail("invalid_cursor")
	}
	if state.Issued > now+60 || state.Expires <= state.Issued || state.Expires-state.Issued > int64((24*time.Hour)/time.Second) {
		return state, fail("invalid_cursor")
	}
	if now >= state.Expires {
		return state, fail("expired_cursor")
	}
	if state.InitialSize < 0 || state.Ceiling < 0 || state.Ceiling > state.InitialSize || state.Next <= 0 || state.Next > state.Ceiling || state.LastSize < state.InitialSize {
		return state, fail("invalid_cursor")
	}
	if len(state.Witnesses) < 1 || len(state.Witnesses) > 4 {
		return state, fail("invalid_cursor")
	}
	kinds := map[string]bool{}
	for _, w := range state.Witnesses {
		if (w.Kind != "header" && w.Kind != "ceiling" && w.Kind != "tail" && w.Kind != "anchor") || kinds[w.Kind] || w.Start < 0 || w.End <= w.Start || w.End > state.InitialSize || w.End-w.Start > r.limits.record || len(w.Digest) != 64 {
			return state, fail("invalid_cursor")
		}
		if _, err := hex.DecodeString(w.Digest); err != nil {
			return state, fail("invalid_cursor")
		}
		kinds[w.Kind] = true
	}
	if state.TailPending != kinds["tail"] {
		return state, fail("invalid_cursor")
	}
	return state, nil
}
func witnessCost(witnesses []witness) int64 {
	var total int64
	seen := map[[2]int64]bool{}
	for _, w := range witnesses {
		span := [2]int64{w.Start, w.End}
		if !seen[span] {
			total += w.End - w.Start
			seen[span] = true
		}
	}
	return total
}
func dedupeWitnesses(witnesses []witness) []witness {
	// Keep semantic roles in the token; verification below deduplicates physical
	// spans. Header and ceiling may intentionally name the same single record.
	return witnesses
}
func withoutAnchor(witnesses []witness) []witness {
	var result []witness
	for _, w := range witnesses {
		if w.Kind != "anchor" {
			result = append(result, w)
		}
	}
	return result
}
func verifyWitnesses(b *readBudget, witnesses []witness) error {
	seen := map[[2]int64]string{}
	for _, w := range witnesses {
		span := [2]int64{w.Start, w.End}
		if digest, ok := seen[span]; ok {
			if digest != w.Digest {
				return fail("stale_source")
			}
			continue
		}
		if w.Start < 0 || w.End <= w.Start || w.End-w.Start > b.limits.record {
			return fail("invalid_cursor")
		}
		raw := make([]byte, w.End-w.Start)
		if err := b.readAt(raw, w.Start); err != nil {
			return err
		}
		if !hmac.Equal([]byte(hashBytes(raw)), []byte(w.Digest)) {
			return fail("stale_source")
		}
		seen[span] = w.Digest
	}
	return nil
}
func (s cursorState) validateSource(source *sourceFile) error {
	if source.identity != s.Identity {
		return fail("stale_source")
	}
	info, err := source.file.Stat()
	if err != nil {
		return fail("source_unavailable")
	}
	if info.Size() < s.InitialSize || info.Size() < s.LastSize {
		return fail("stale_source")
	}
	if info.Size() == s.LastSize && info.ModTime().UnixNano() != s.LastMtime {
		return fail("stale_source")
	}
	return source.recheck()
}
func (r *Reader) initialState(source *sourceFile, b *readBudget, scope string) (cursorState, error) {
	info := source.initial
	issued := r.now().Unix()
	state := cursorState{Version: 1, Purpose: cursorPurpose, Codec: Codec, Issued: issued, Expires: issued + 86400,
		Scope: scope, Identity: source.identity, InitialSize: info.Size(), LastSize: info.Size(), LastMtime: info.ModTime().UnixNano()}
	ceiling, tail, err := initialTail(b, info.Size())
	if err != nil {
		return state, err
	}
	state.Ceiling = ceiling
	state.Next = ceiling
	if tail != nil {
		state.TailPending = true
		state.Witnesses = append(state.Witnesses, *tail)
	}
	if ceiling > 0 {
		header, err := initialHeader(b, ceiling)
		if err != nil {
			return state, err
		}
		if header != nil {
			state.Witnesses = append(state.Witnesses, *header)
		}
		raw, start, err := previousRecord(b, ceiling, make([]byte, r.limits.record))
		if err != nil {
			return state, err
		}
		state.Witnesses = append(state.Witnesses, witness{Kind: "ceiling", Start: start, End: ceiling, Digest: hashBytes(raw)})
	}
	return state, state.validateSource(source)
}
