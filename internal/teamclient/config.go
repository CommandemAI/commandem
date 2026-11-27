package teamclient

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/teamkeys"
)

// Files kept under the support directory (design 8.3 D2). Keys are 0600.
// No bearer token and no cookie is ever written: every request is signed by
// the device key (C2 contract).
const (
	configFile    = "org.json"
	deviceFile    = "org-device.json"
	publishLog    = "org-publish.log"
	configSchema  = 1
	maxPublishLog = 2000
)

// ErrNewerSchema means a state file is stamped by a newer Commandem. The
// file is left byte-identical and the caller must not write it.
var ErrNewerSchema = errors.New("org state was written by a newer Commandem; update this Commandem before using it (the file was left unchanged)")

// Store is the org state of one support directory.
type Store struct {
	Dir string
	Now func() time.Time
}

// NewStore returns the store rooted at dir.
func NewStore(dir string) *Store { return &Store{Dir: dir, Now: time.Now} }

func (s *Store) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Config is org.json: which servers this Mac enrolled with and which
// organizations it belongs to. It holds no secret.
type Config struct {
	SchemaVersion int                    `json:"schema_version"`
	Servers       map[string]ServerEntry `json:"servers,omitempty"`
	Orgs          map[string]*OrgEntry   `json:"orgs,omitempty"`
}

// ServerEntry is one team server this Mac enrolled its device with.
type ServerEntry struct {
	Email       string `json:"email"`
	EnrolledAt  string `json:"enrolled_at,omitempty"`
	ConfirmedAt string `json:"confirmed_at,omitempty"`
}

// OrgEntry is one organization: a workspace on a server.
type OrgEntry struct {
	Server    string `json:"server"`
	Workspace string `json:"workspace"`
	Role      string `json:"role"` // owner holds the root key; member does not
	// RootPub is the pinned workspace root public key. Every roster, key
	// packet and freeze record is verified against it.
	RootPub     []byte            `json:"root_pub"`
	CreatedAt   string            `json:"created_at,omitempty"`
	MemberSpend bool              `json:"member_spend,omitempty"`
	PulledAt    string            `json:"pulled_at,omitempty"`
	Shares      map[string]*Share `json:"shares,omitempty"`
}

// Share binds one local project (by registered name) to a slot.
type Share struct {
	Slot     string `json:"slot"`
	Level    string `json:"level"`
	Spend    *bool  `json:"spend,omitempty"`
	SharedAt string `json:"shared_at,omitempty"`
}

var labelPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// ValidLabel reports whether label is usable as an organization name here.
func ValidLabel(label string) bool { return labelPattern.MatchString(label) }

func (s *Store) path(name string) string { return filepath.Join(s.Dir, name) }

// LoadConfig reads org.json. A missing file is an empty config. A corrupt
// file is quarantined to org.json.corrupt and read as empty. A file stamped
// with a newer schema returns ErrNewerSchema and is left untouched.
func (s *Store) LoadConfig() (*Config, error) {
	p := s.path(configFile)
	raw, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return &Config{SchemaVersion: configSchema}, nil
	}
	if err != nil {
		return nil, err
	}
	var c Config
	if err := json.Unmarshal(raw, &c); err != nil || c.SchemaVersion < 1 {
		if _, qerr := store.QuarantineCorrupt(p); qerr != nil {
			return nil, fmt.Errorf("org.json is unreadable and could not be set aside: %w", qerr)
		}
		return &Config{SchemaVersion: configSchema}, nil
	}
	if c.SchemaVersion > configSchema {
		return nil, ErrNewerSchema
	}
	return &c, nil
}

// SaveConfig writes org.json atomically at 0600.
func (s *Store) SaveConfig(c *Config) error {
	c.SchemaVersion = configSchema
	raw, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteAtomic(s.path(configFile), append(raw, '\n'), 0o600)
}

// UpdateConfig loads, edits and saves org.json under a lock.
func (s *Store) UpdateConfig(edit func(*Config) error) error {
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return err
	}
	return store.WithLock(s.path(configFile)+".lock", func() error {
		c, err := s.LoadConfig()
		if err != nil {
			return err
		}
		if err := edit(c); err != nil {
			return err
		}
		return s.SaveConfig(c)
	})
}

// Device loads this Mac's device key, or makes one when create is true. A
// corrupt key file is set aside and a new device is made (the caller is told
// through replaced). A key file from a newer Commandem is never rewritten.
func (s *Store) Device(create bool) (dev *teamkeys.DeviceKeys, replaced bool, err error) {
	p := s.path(deviceFile)
	raw, err := os.ReadFile(p)
	switch {
	case err == nil:
		d, perr := teamkeys.ParseDeviceFile(raw)
		if perr == nil {
			return d, false, nil
		}
		if errors.Is(perr, teamkeys.ErrNewerSchema) {
			return nil, false, ErrNewerSchema
		}
		if !create {
			return nil, false, fmt.Errorf("this Mac's org device key is unreadable; run org enroll to make a new one")
		}
		if _, qerr := store.QuarantineCorrupt(p); qerr != nil {
			return nil, false, qerr
		}
		replaced = true
	case errors.Is(err, os.ErrNotExist):
		if !create {
			return nil, false, errNoDevice
		}
	default:
		return nil, false, err
	}
	d, err := teamkeys.GenerateDevice()
	if err != nil {
		return nil, false, err
	}
	out, err := d.MarshalFile()
	if err != nil {
		return nil, false, err
	}
	if err := store.WriteAtomic(p, append(out, '\n'), 0o600); err != nil {
		return nil, false, err
	}
	return d, replaced, nil
}

var errNoDevice = errors.New("this Mac has no org device yet; run `commandem org enroll <server> --email <you>` first")

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
