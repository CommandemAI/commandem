package teamkeys

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
)

// Keyring entry kinds. Milestone 1 writes "wk" only. "aud" is reserved for
// audience keys (brief 4.9); any kind this code does not know is kept byte
// for byte when the file is rewritten.
const (
	KindWorkspace = "wk"
	KindAudience  = "aud"
)

type keyringEntry struct {
	raw   json.RawMessage // exact bytes as read; nil for an entry added here
	kind  string
	epoch uint64
	key   SecretKey
}

// Keyring is a device's workspace keys by epoch, plus any entries of kinds
// it does not understand, which it carries unchanged.
type Keyring struct {
	Workspace string
	entries   []keyringEntry
}

// Format keeps keys out of every fmt verb.
func (k Keyring) Format(f fmt.State, _ rune) {
	fmt.Fprintf(f, "teamkeys.Keyring{workspace: %s, entries: %d, keys: %s}", k.Workspace, len(k.entries), redacted)
}

// NewKeyring returns an empty keyring for workspace.
func NewKeyring(workspace string) *Keyring { return &Keyring{Workspace: workspace} }

type wkEntry struct {
	Kind  string `json:"kind"`
	Epoch uint64 `json:"epoch"`
	Key   []byte `json:"key"`
}

type keyringFile struct {
	SchemaVersion int               `json:"schema_version"`
	Workspace     string            `json:"workspace"`
	Entries       []json.RawMessage `json:"entries"`
}

func (f *keyringFile) schema() int { return f.SchemaVersion }

// ParseKeyring reads a keyring file. ErrNewerSchema means the caller must
// leave the file alone; ErrMalformed means quarantine it and ask for a
// re-wrap.
func ParseKeyring(raw []byte) (*Keyring, error) {
	var f keyringFile
	if err := decodeBody(raw, &f); err != nil {
		return nil, err
	}
	k := &Keyring{Workspace: f.Workspace}
	for _, e := range f.Entries {
		var head struct {
			Kind string `json:"kind"`
		}
		if err := json.Unmarshal(e, &head); err != nil || head.Kind == "" {
			return nil, fmt.Errorf("%w: keyring entry without a kind", ErrMalformed)
		}
		entry := keyringEntry{raw: append(json.RawMessage(nil), e...), kind: head.Kind}
		if head.Kind == KindWorkspace {
			var w wkEntry
			if err := json.Unmarshal(e, &w); err != nil {
				return nil, fmt.Errorf("%w: workspace key entry", ErrMalformed)
			}
			key, err := SecretKeyFromBytes(w.Key)
			if err != nil {
				return nil, err
			}
			if old, ok := k.Get(w.Epoch); ok && !old.Equal(key) {
				return nil, fmt.Errorf("%w: two keys for one epoch", ErrMalformed)
			}
			entry.epoch, entry.key = w.Epoch, key
		}
		k.entries = append(k.entries, entry)
	}
	return k, nil
}

// Marshal returns the keyring file bytes. Entries read from a file are
// written back with their original bytes; new entries are appended. The
// encoding is written by hand because encoding/json would reformat the
// preserved entries.
func (k *Keyring) Marshal() ([]byte, error) {
	ws, err := json.Marshal(k.Workspace)
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	b.WriteString(`{"schema_version":`)
	b.WriteString(strconv.Itoa(SchemaVersion))
	b.WriteString(`,"workspace":`)
	b.Write(ws)
	b.WriteString(`,"entries":[`)
	for i, e := range k.entries {
		if i > 0 {
			b.WriteByte(',')
		}
		raw := e.raw
		if raw == nil {
			raw, err = json.Marshal(wkEntry{Kind: KindWorkspace, Epoch: e.epoch, Key: e.key.Bytes()})
			if err != nil {
				return nil, err
			}
		}
		b.Write(raw)
	}
	b.WriteString("]}\n")
	return b.Bytes(), nil
}

// Add stores the workspace key of epoch. Adding the same key again is a
// no-op; a different key for a held epoch is refused.
func (k *Keyring) Add(epoch uint64, key SecretKey) error {
	if old, ok := k.Get(epoch); ok {
		if old.Equal(key) {
			return nil
		}
		return fmt.Errorf("%w: a different key is already held for epoch %d", ErrMalformed, epoch)
	}
	k.entries = append(k.entries, keyringEntry{kind: KindWorkspace, epoch: epoch, key: key})
	return nil
}

// ReplaceUnpublished swaps the key held for epoch for a fresh one, or adds
// it. The caller may use it only for an epoch it has not confirmed as
// published (a rotation that failed part way): a key that may already sit in
// a packet on a server must never be reused, so the retry draws a new one.
func (k *Keyring) ReplaceUnpublished(epoch uint64, key SecretKey) {
	for i := range k.entries {
		if k.entries[i].kind == KindWorkspace && k.entries[i].epoch == epoch {
			k.entries[i] = keyringEntry{kind: KindWorkspace, epoch: epoch, key: key}
			return
		}
	}
	k.entries = append(k.entries, keyringEntry{kind: KindWorkspace, epoch: epoch, key: key})
}

// Get returns the workspace key held for epoch.
func (k *Keyring) Get(epoch uint64) (SecretKey, bool) {
	for _, e := range k.entries {
		if e.kind == KindWorkspace && e.epoch == epoch {
			return e.key, true
		}
	}
	return SecretKey{}, false
}

// Epochs lists the epochs held, ascending.
func (k *Keyring) Epochs() []uint64 {
	var out []uint64
	for _, e := range k.entries {
		if e.kind == KindWorkspace {
			out = append(out, e.epoch)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// Resolve returns the workspace key of epoch. If it is not held, it walks
// back links down from the lowest held epoch above it, using verified key
// packets by epoch. Back links only point down, so a keyring can never
// reach an epoch above the newest key it holds. Resolve does not modify
// the keyring.
func (k *Keyring) Resolve(epoch uint64, packets map[uint64]*KeyPacket) (SecretKey, error) {
	if key, ok := k.Get(epoch); ok {
		return key, nil
	}
	start, found := uint64(0), false
	for _, e := range k.Epochs() {
		if e > epoch {
			start, found = e, true
			break
		}
	}
	if !found {
		return SecretKey{}, ErrNoBackLink
	}
	key, _ := k.Get(start)
	for cur := start; cur > epoch; cur-- {
		p := packets[cur]
		if p == nil || p.Workspace != k.Workspace || p.Epoch != cur {
			return SecretKey{}, ErrNoBackLink
		}
		prev, err := OpenBackLink(p, key)
		if err != nil {
			return SecretKey{}, err
		}
		key = prev
	}
	return key, nil
}
