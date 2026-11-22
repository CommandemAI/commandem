// Package acpmodelcache keeps the model list an ACP agent reported, so a model
// picker refresh does not start the agent and open a new (empty) session each
// time. Reading the list needs session/new, and some agents (Copilot) keep
// every session they were asked to open.
//
// One file per key under <support>/acp_model_cache/. The key is the agent, the
// account and the agent CLI's version, so an upgrade or another account never
// reads a stale entry. An entry holds only model ids, display labels and the
// current model id: no conversation, no credentials.
//
// State-file rules (CLAUDE.md): schema 1 and additive; written with
// store.WriteAtomic (0600 file, 0700 dir); a file that does not parse is
// quarantined to <name>.corrupt and read as a miss; a file stamped with a newer
// schema is read as a miss and never rewritten.
package acpmodelcache

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// Schema is the entry schema this build writes and understands.
const Schema = 1

// DefaultTTL is how long a fetched list is trusted.
const DefaultTTL = 12 * time.Hour

// Key identifies one cached list. Version must be a known CLI version: an
// empty Version is never cached.
type Key struct {
	Agent   string
	Account string
	Version string
}

// Entry is the on-disk record.
type Entry struct {
	Schema      int               `json:"schema"`
	Agent       string            `json:"agent"`
	Account     string            `json:"account"`
	Version     string            `json:"version"`
	FetchedAt   string            `json:"fetched_at"` // RFC 3339 UTC, when the agent was asked
	Status      string            `json:"status"`     // available | empty
	Models      []string          `json:"models"`
	ModelLabels map[string]string `json:"model_labels,omitempty"`
	Current     string            `json:"current_model,omitempty"`
}

// Cache is a directory of entries. The zero value is unusable; use Default.
type Cache struct {
	Dir string
	TTL time.Duration
	Now func() time.Time
}

// Default is the cache under the support directory.
func Default() Cache {
	return Cache{Dir: filepath.Join(support.Dir(), "acp_model_cache"), TTL: DefaultTTL, Now: time.Now}
}

func (c Cache) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c Cache) ttl() time.Duration {
	if c.TTL > 0 {
		return c.TTL
	}
	return DefaultTTL
}

// Path is the file for a key. The name is a hash of the key, so no agent,
// account or version text can reach the file system.
func (c Cache) Path(k Key) string {
	sum := sha256.Sum256([]byte(k.Agent + "\x00" + k.Account + "\x00" + k.Version))
	return filepath.Join(c.Dir, hex.EncodeToString(sum[:16])+".json")
}

// Read returns a fresh entry for k. Every other case is a miss: no file, an
// unknown version, an expired or future-dated entry, a newer schema, a key
// mismatch. A file that does not parse is quarantined first.
func (c Cache) Read(k Key) (Entry, bool) {
	if k.Version == "" {
		return Entry{}, false
	}
	path := c.Path(k)
	raw, err := os.ReadFile(path)
	if err != nil {
		return Entry{}, false
	}
	var e Entry
	if json.Unmarshal(raw, &e) != nil || e.Schema < 1 {
		_, _ = store.QuarantineCorrupt(path)
		return Entry{}, false
	}
	if e.Schema > Schema {
		return Entry{}, false
	}
	if e.Status != "available" && e.Status != "empty" {
		_, _ = store.QuarantineCorrupt(path)
		return Entry{}, false
	}
	if e.Agent != k.Agent || e.Account != k.Account || e.Version != k.Version {
		return Entry{}, false
	}
	at, err := time.Parse(time.RFC3339, e.FetchedAt)
	if err != nil {
		_, _ = store.QuarantineCorrupt(path)
		return Entry{}, false
	}
	age := c.now().Sub(at)
	if age < 0 || age >= c.ttl() {
		return Entry{}, false
	}
	return e, true
}

// ErrNewerSchema is returned by Write when the existing file belongs to a
// newer build. The file is left untouched.
var ErrNewerSchema = errors.New("acp model cache: existing entry has a newer schema")

// Write stores e for k and stamps the schema, key and time, returning the
// stamp (RFC 3339 UTC). An unknown version is refused, and so is a file stamped
// with a newer schema.
func (c Cache) Write(k Key, e Entry) (string, error) {
	if k.Version == "" {
		return "", errors.New("acp model cache: unknown CLI version, not cached")
	}
	path := c.Path(k)
	if raw, err := os.ReadFile(path); err == nil {
		var old struct {
			Schema int `json:"schema"`
		}
		if json.Unmarshal(raw, &old) == nil && old.Schema > Schema {
			return "", ErrNewerSchema
		}
	}
	e.Schema, e.Agent, e.Account, e.Version = Schema, k.Agent, k.Account, k.Version
	e.FetchedAt = c.now().UTC().Format(time.RFC3339)
	if e.Models == nil {
		e.Models = []string{}
	}
	b, err := json.MarshalIndent(e, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(c.Dir, 0o700); err != nil {
		return "", err
	}
	if err := store.WriteAtomic(path, append(b, '\n'), 0o600); err != nil {
		return "", err
	}
	return e.FetchedAt, nil
}
