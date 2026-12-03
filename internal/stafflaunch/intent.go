package stafflaunch

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/squadron"
	"github.com/CommandemAI/commandem/internal/support"
)

const SchemaVersion = 1
const maxIntentBytes = 8 * 1024

// MaxLifetime is the longest the app may accept a staff launch intent.
const MaxLifetime = 5 * time.Minute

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

type Store struct {
	root string
	dir  string
}

func New(root string) Store {
	return Store{root: root, dir: filepath.Join(root, "orchestration", "staff", "launch-intents")}
}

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
	dir, err := openIntentDirectory(s.root, true)
	if err != nil {
		return Intent{}, err
	}
	defer dir.close()
	data, err := json.MarshalIndent(intent, "", "  ")
	if err != nil || len(data) >= maxIntentBytes {
		return Intent{}, errors.New("could not encode a bounded staff launch intent")
	}
	if err := dir.create(intent.ID+".json", append(data, '\n')); err != nil {
		return Intent{}, err
	}
	return intent, nil
}

// Read returns a snapshot for a separate live-ledger check without consuming it.
func (s Store) Read(id string, now time.Time) (Intent, error) {
	if _, err := s.path(id); err != nil {
		return Intent{}, err
	}
	dir, err := openIntentDirectory(s.root, false)
	if err != nil {
		return Intent{}, err
	}
	defer dir.close()
	f, err := dir.open(id + ".json")
	if err != nil {
		return Intent{}, err
	}
	defer f.Close()
	return readIntent(f, id, now)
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
	if err := support.GuardTestWrite(path); err != nil {
		return err
	}
	dir, err := openIntentDirectory(s.root, false)
	if err != nil {
		return err
	}
	defer dir.close()
	name := expected.ID + ".json"
	f, err := dir.open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := lockIntentFile(f); err != nil {
		return err
	}
	got, err := readIntent(f, expected.ID, now)
	if err != nil {
		return err
	}
	expected.CreatedAt, expected.ExpiresAt = expected.CreatedAt.UTC(), expected.ExpiresAt.UTC()
	if got != expected {
		return errors.New("staff launch intent changed before consumption")
	}
	return dir.remove(name, f)
}

func readIntent(f io.Reader, id string, now time.Time) (Intent, error) {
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
	if !filepath.IsAbs(s.root) || !intentID.MatchString(id) {
		return "", errors.New("invalid staff launch intent location or ID")
	}
	return filepath.Join(s.dir, id+".json"), nil
}

func (i Intent) validate(now time.Time) error {
	if !i.Role.Valid() {
		return errors.New("invalid staff launch seat")
	}
	if i.SchemaVersion != SchemaVersion || !intentID.MatchString(i.ID) || !squadron.IsID(i.BoardID) ||
		!validProject(i.Project) || !keyInProject(i.ExpectedLaneKey, i.Project) ||
		(i.ExpectedPriorLaneKey != "" && !keyInProject(i.ExpectedPriorLaneKey, i.Project)) ||
		i.ExpectedLaneKey == i.ExpectedPriorLaneKey || !validRawKey(i.AuthorizingLaneKey) ||
		now.IsZero() || i.CreatedAt.IsZero() || i.CreatedAt.After(now) || !i.ExpiresAt.After(i.CreatedAt) ||
		i.ExpiresAt.Sub(i.CreatedAt) > MaxLifetime {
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
