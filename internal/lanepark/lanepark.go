package lanepark

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// FileName is the support-directory file for lane parks. Schema is the
// highest schema this build writes. A newer schema is refused and left
// byte-identical. Fields are additive.
const (
	FileName = "lane_parks.json"
	Schema   = 1
)

// ErrNewerSchema means a newer Commandem wrote the file.
var ErrNewerSchema = errors.New("lane park store has a newer schema than this build understands")

// ErrCorrupt means the file is not the park store. Read leaves it in place.
// Set and clear quarantine it to lane_parks.json.corrupt and continue from empty.
var ErrCorrupt = errors.New("lane park store is corrupt")

// Park is one lane parked until a time, a condition, or both, with a reason.
// A condition stays in force until clear, because the watch does not judge it.
// A time parks only while now is still before it.
type Park struct {
	Key       string `json:"key"`
	Until     string `json:"until,omitempty"`
	Condition string `json:"condition,omitempty"`
	Reason    string `json:"reason"`
	By        string `json:"by,omitempty"`
	ParkedAt  string `json:"parked_at,omitempty"`
}

type file struct {
	Schema int    `json:"schema"`
	Parks  []Park `json:"parks"`
}

// Path is the park file. It does not create the support directory.
func Path() string { return support.InspectionPath(FileName) }

// Active reports whether the park still holds at now.
func (p Park) Active(now time.Time) bool {
	if strings.TrimSpace(p.Key) == "" {
		return false
	}
	if strings.TrimSpace(p.Condition) != "" {
		return true
	}
	until, ok := untilTime(p.Until)
	return ok && now.Before(until)
}

// Read loads parks. A missing file is empty. A corrupt or newer file returns
// an error and is not rewritten.
func Read(path string) ([]Park, error) {
	if path == "" {
		return nil, nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	f, err := decode(data)
	if err != nil {
		return nil, err
	}
	return f.Parks, nil
}

// Set records a park, replacing one with the same key. It uses store.WriteAtomic
// under the store lock.
func Set(path string, in Park, now time.Time) (Park, error) {
	p, err := normalize(in, now)
	if err != nil {
		return Park{}, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return Park{}, err
	}
	err = store.WithLock(path, func() error {
		f, err := loadForWrite(path)
		if err != nil {
			return err
		}
		replaced := false
		for i := range f.Parks {
			if sameKey(f.Parks[i].Key, p.Key) {
				f.Parks[i] = p
				replaced = true
				break
			}
		}
		if !replaced {
			f.Parks = append(f.Parks, p)
		}
		return write(path, f)
	})
	if err != nil {
		return Park{}, err
	}
	return p, nil
}

// Clear removes a park by key. The bool is false when no park matched, and
// the file is left unchanged in that case.
func Clear(path, key string) (bool, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return false, errors.New("lane key is required")
	}
	if path == "" {
		return false, errors.New("lane park store has no path")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return false, err
	}
	found := false
	err := store.WithLock(path, func() error {
		f, err := loadForWrite(path)
		if err != nil {
			return err
		}
		next := f.Parks[:0]
		for _, p := range f.Parks {
			if sameKey(p.Key, key) {
				found = true
				continue
			}
			next = append(next, p)
		}
		if !found {
			return nil
		}
		f.Parks = next
		return write(path, f)
	})
	if err != nil {
		return false, err
	}
	return found, nil
}

// Match returns the active park whose key is one of ids. Lane names match
// case-insensitively. An expired time-only park does not match.
func Match(parks []Park, now time.Time, ids ...string) (Park, bool) {
	for _, p := range parks {
		if !p.Active(now) {
			continue
		}
		for _, id := range ids {
			if sameKey(p.Key, id) {
				return p, true
			}
		}
	}
	return Park{}, false
}

// Stamp copies an active park onto each idle lane. The trigger reads those
// fields and skips a parked lane. A lane with no park is left unchanged.
func Stamp(lanes []rules.AdmIdleLane, parks []Park, now time.Time) {
	for i := range lanes {
		p, ok := Match(parks, now, lanes[i].Key, lanes[i].Name)
		if !ok {
			continue
		}
		if until, ok := untilTime(p.Until); ok {
			lanes[i].ParkedUntil = until
		}
		lanes[i].ParkCondition = strings.TrimSpace(p.Condition)
		lanes[i].ParkReason = strings.TrimSpace(p.Reason)
	}
}

func normalize(in Park, now time.Time) (Park, error) {
	p := Park{
		Key:       strings.TrimSpace(in.Key),
		Until:     strings.TrimSpace(in.Until),
		Condition: strings.TrimSpace(in.Condition),
		Reason:    strings.TrimSpace(in.Reason),
		By:        strings.TrimSpace(in.By),
	}
	if p.Key == "" {
		return Park{}, errors.New("lane key is required")
	}
	if p.Reason == "" {
		return Park{}, errors.New("a reason is required")
	}
	if p.Until == "" && p.Condition == "" {
		return Park{}, errors.New("park until a time or a condition")
	}
	if p.Until != "" {
		parsed, err := time.Parse(time.RFC3339, p.Until)
		if err != nil {
			return Park{}, errors.New("until must be an RFC3339 time")
		}
		p.Until = parsed.UTC().Format(time.RFC3339)
	}
	if len(p.Key) > 300 || len(p.Reason) > 500 || len(p.Condition) > 500 || len(p.By) > 80 {
		return Park{}, errors.New("park text is too long")
	}
	for _, s := range []string{p.Key, p.Until, p.Condition, p.Reason, p.By} {
		if err := noControl(s); err != nil {
			return Park{}, err
		}
	}
	if now.IsZero() {
		now = time.Now()
	}
	p.ParkedAt = now.UTC().Format(time.RFC3339)
	return p, nil
}

func noControl(s string) error {
	for _, r := range s {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			return errors.New("park text contains a control character")
		}
	}
	return nil
}

func untilTime(raw string) (time.Time, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

func sameKey(a, b string) bool {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	return a != "" && strings.EqualFold(a, b)
}

func decode(data []byte) (file, error) {
	var f file
	if err := json.Unmarshal(data, &f); err != nil {
		return file{}, ErrCorrupt
	}
	if f.Schema > Schema {
		return file{}, ErrNewerSchema
	}
	if f.Parks == nil {
		f.Parks = []Park{}
	}
	return f, nil
}

func loadForWrite(path string) (file, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return file{Schema: Schema, Parks: []Park{}}, nil
	}
	if err != nil {
		return file{}, err
	}
	f, err := decode(data)
	if errors.Is(err, ErrCorrupt) {
		if _, qerr := store.QuarantineCorrupt(path); qerr != nil {
			return file{}, qerr
		}
		return file{Schema: Schema, Parks: []Park{}}, nil
	}
	return f, err
}

func write(path string, f file) error {
	f.Schema = Schema
	if f.Parks == nil {
		f.Parks = []Park{}
	}
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return store.WriteAtomic(path, data, 0o600)
}
