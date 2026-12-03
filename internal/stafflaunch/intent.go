package stafflaunch

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/squadron"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

const SchemaVersion = 1
const maxIntentBytes = 8 * 1024

var (
	intentID       = regexp.MustCompile(`^[0-9a-f]{32}$`)
	ErrUnavailable = errors.New("staff launch intent unavailable or already consumed")
	ErrExpired     = errors.New("staff launch intent expired")
	ErrBusy        = errors.New("staff launch intent is being consumed")
)

type Spec struct {
	BoardID              string             `json:"board_id"`
	Role                 squadron.StaffSeat `json:"role"`
	Project              string             `json:"project"`
	ExpectedPriorLaneKey string             `json:"expected_prior_lane_key"`
	ExpectedLaneKey      string             `json:"expected_lane_key"`
	AuthorizingLaneKey   string             `json:"authorizing_lane_key"`
}

type Intent struct {
	SchemaVersion int    `json:"schema_version"`
	ID            string `json:"intent_id"`
	Spec
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

type Store struct{ dir string }

func New(dir string) Store { return Store{dir: dir} }

// Create writes an owner-authorized spec. The caller supplies authority and
// expiry; the store supplies only an unpredictable, unique identifier.
func (s Store) Create(spec Spec, now, expiresAt time.Time) (Intent, error) {
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return Intent{}, err
	}
	intent := Intent{SchemaVersion: SchemaVersion, ID: hex.EncodeToString(nonce[:]), Spec: spec, CreatedAt: now.UTC(), ExpiresAt: expiresAt.UTC()}
	if intent.ExpectedLaneKey == "" {
		intent.ExpectedLaneKey = intent.Project + "\x01staff-" + string(intent.Role) + "-" + intent.ID
	}
	if err := intent.validate(now); err != nil {
		return Intent{}, err
	}
	path, err := s.path(intent.ID)
	if err != nil {
		return Intent{}, err
	}
	if err := support.GuardTestWrite(path); err != nil {
		return Intent{}, err
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return Intent{}, err
	}
	if err := s.privateDir(); err != nil {
		return Intent{}, err
	}
	data, err := json.MarshalIndent(intent, "", "  ")
	if err != nil || len(data) >= maxIntentBytes {
		return Intent{}, errors.New("could not encode a bounded staff launch intent")
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return Intent{}, err
	}
	_, writeErr := f.Write(append(data, '\n'))
	if err := errors.Join(writeErr, f.Sync(), f.Close()); err != nil {
		_ = os.Remove(path)
		return Intent{}, err
	}
	return intent, nil
}

// Read returns a snapshot for a separate live-ledger check without consuming it.
func (s Store) Read(id string, now time.Time) (Intent, error) {
	path, err := s.path(id)
	if err != nil {
		return Intent{}, err
	}
	if err := s.privateDir(); err != nil {
		return Intent{}, err
	}
	return readIntent(path, id, now)
}

// Consume removes exactly the validated snapshot under the per-intent lock.
// Call only after live-ledger validation. Any failure after successful removal
// burns the intent; restoration or automatic launch retry is unsafe.
func (s Store) Consume(expected Intent, now time.Time) error {
	if err := expected.validate(now); err != nil {
		return err
	}
	path, err := s.path(expected.ID)
	if err != nil {
		return err
	}
	if err := s.privateDir(); err != nil {
		return err
	}
	if err := support.GuardTestWrite(path); err != nil {
		return err
	}
	release, locked, err := store.TryLock(path)
	if err != nil {
		return err
	}
	if !locked {
		return ErrBusy
	}
	defer release()
	got, err := readIntent(path, expected.ID, now)
	if err != nil {
		return err
	}
	expected.CreatedAt, expected.ExpiresAt = expected.CreatedAt.UTC(), expected.ExpiresAt.UTC()
	if got != expected {
		return errors.New("staff launch intent changed before consumption")
	}
	return os.Remove(path)
}

func readIntent(path, id string, now time.Time) (Intent, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return Intent{}, ErrUnavailable
	}
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 {
		return Intent{}, errors.New("staff launch intent must be a private regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return Intent{}, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) || opened.Mode().Perm() != 0o600 {
		return Intent{}, errors.New("staff launch intent changed while opening")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxIntentBytes+1))
	if err != nil {
		return Intent{}, err
	}
	var intent Intent
	if len(data) > maxIntentBytes || json.Unmarshal(data, &intent) != nil || intent.ID != id {
		return Intent{}, errors.New("invalid staff launch intent")
	}
	intent.CreatedAt, intent.ExpiresAt = intent.CreatedAt.UTC(), intent.ExpiresAt.UTC()
	if err := intent.validate(now); err != nil {
		return Intent{}, err
	}
	return intent, nil
}

func (s Store) path(id string) (string, error) {
	if !filepath.IsAbs(s.dir) || !intentID.MatchString(id) {
		return "", errors.New("invalid staff launch intent location or ID")
	}
	return filepath.Join(s.dir, id+".json"), nil
}

func (s Store) privateDir() error {
	info, err := os.Lstat(s.dir)
	if errors.Is(err, os.ErrNotExist) {
		return ErrUnavailable
	}
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
		return errors.New("staff launch intent directory must be private")
	}
	return nil
}

func (i Intent) validate(now time.Time) error {
	if !i.Role.Valid() {
		return errors.New("invalid staff launch seat")
	}
	if i.SchemaVersion != SchemaVersion || !intentID.MatchString(i.ID) || !squadron.IsID(i.BoardID) ||
		!validProject(i.Project) || !keyInProject(i.ExpectedLaneKey, i.Project) ||
		(i.ExpectedPriorLaneKey != "" && !keyInProject(i.ExpectedPriorLaneKey, i.Project)) ||
		i.ExpectedLaneKey == i.ExpectedPriorLaneKey || !validRawKey(i.AuthorizingLaneKey) ||
		now.IsZero() || i.CreatedAt.IsZero() || i.CreatedAt.After(now) || !i.ExpiresAt.After(i.CreatedAt) {
		return errors.New("invalid staff launch intent")
	}
	if !now.Before(i.ExpiresAt) {
		return ErrExpired
	}
	return nil
}

func validProject(project string) bool {
	return project != "" && project == strings.TrimSpace(project) && utf8.ValidString(project) &&
		!strings.ContainsFunc(project, unicode.IsControl)
}

func keyInProject(key, project string) bool {
	return validRawKey(key) && (key == project || strings.HasPrefix(key, project+"\x01"))
}

func validRawKey(key string) bool {
	return key != "" && key == strings.TrimSpace(key) && utf8.ValidString(key) &&
		!strings.ContainsFunc(key, func(r rune) bool { return (unicode.IsControl(r) && r != '\x01') || r == '\u2028' || r == '\u2029' })
}
