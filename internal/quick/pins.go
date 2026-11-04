package quick

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/CommandemAI/commandem/internal/filelock"
	"github.com/CommandemAI/commandem/internal/store"
)

// PinsSchemaVersion is the quick_pins.json schema this binary writes. A file
// stamped newer is still READ but never rewritten (state-file ceiling rule).
const PinsSchemaVersion = 1

// Pin is one pinned item. Frequent pins carry their own text so they resolve
// without any transcript scan; saved/script pins are re-resolved live.
type Pin struct {
	ID       string    `json:"id"`
	Section  string    `json:"section"` // frequent | saved | scripts
	Title    string    `json:"title"`
	Text     string    `json:"text,omitempty"`
	PinnedAt time.Time `json:"pinned_at"`
}

type pinProject struct {
	// WorkdirHash ties the pins to the folder they were made in, so a reused
	// project name never inherits another folder's rows.
	WorkdirHash string `json:"workdir_hash"`
	Pins        []Pin  `json:"pins"`
}

type pinFile struct {
	SchemaVersion int                   `json:"schema_version"`
	Projects      map[string]pinProject `json:"projects"`
}

// ErrNewerSchema is returned when a write would rewrite a file stamped by a
// newer binary.
var ErrNewerSchema = errors.New("quick: state file is from a newer commandem; refusing to rewrite")

// WorkdirHash is a short stable identity for a project folder.
func WorkdirHash(dir string) string {
	if r, err := filepath.EvalSymlinks(dir); err == nil {
		dir = r
	}
	if a, err := filepath.Abs(dir); err == nil {
		dir = a
	}
	sum := sha256.Sum256([]byte(filepath.Clean(dir)))
	return hex.EncodeToString(sum[:])[:12]
}

// PinList is what ListPins found. Recovered means the file was corrupt and
// was quarantined (pins were reset, not silently dropped: callers must say
// so). Rejected means the stored pins belong to a different folder that used
// the same project name and were ignored.
type PinList struct {
	Pins      []Pin
	Recovered bool
	Rejected  bool
}

func readPinFile(path string) (pf pinFile, recovered bool, err error) {
	pf = pinFile{SchemaVersion: PinsSchemaVersion, Projects: map[string]pinProject{}}
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return pf, false, nil
		}
		return pf, false, err
	}
	var got pinFile
	if err := json.Unmarshal(b, &got); err != nil {
		_, _ = store.QuarantineCorrupt(path)
		return pf, true, nil
	}
	if got.Projects == nil {
		got.Projects = map[string]pinProject{}
	}
	return got, false, nil
}

// ListPins returns a project's pins in pinning order (oldest first).
func ListPins(path, project, workdirHash string) (PinList, error) {
	pf, recovered, err := readPinFile(path)
	if err != nil {
		return PinList{}, err
	}
	out := PinList{Recovered: recovered}
	pp, ok := pf.Projects[project]
	if !ok {
		return out, nil
	}
	if pp.WorkdirHash != workdirHash {
		out.Rejected = true
		return out, nil
	}
	out.Pins = append([]Pin(nil), pp.Pins...)
	sort.SliceStable(out.Pins, func(i, j int) bool { return out.Pins[i].PinnedAt.Before(out.Pins[j].PinnedAt) })
	return out, nil
}

func mutatePins(path string, fn func(pf *pinFile) bool) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	lk, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer lk.Close()
	if err := filelock.Lock(lk); err != nil {
		return err
	}
	defer filelock.Unlock(lk)

	pf, _, err := readPinFile(path)
	if err != nil {
		return err
	}
	if pf.SchemaVersion > PinsSchemaVersion {
		return ErrNewerSchema
	}
	if !fn(&pf) {
		return nil
	}
	pf.SchemaVersion = PinsSchemaVersion
	b, err := json.MarshalIndent(pf, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteAtomic(path, b, 0o600)
}

// AddPin pins an item (idempotent by id). Pins stored for a different folder
// under the same name are replaced.
func AddPin(path, project, workdirHash string, p Pin) error {
	if p.ID == "" {
		return fmt.Errorf("quick: pin needs an id")
	}
	return mutatePins(path, func(pf *pinFile) bool {
		pp := pf.Projects[project]
		if pp.WorkdirHash != workdirHash {
			pp = pinProject{WorkdirHash: workdirHash}
		}
		for _, e := range pp.Pins {
			if e.ID == p.ID {
				return false
			}
		}
		if p.PinnedAt.IsZero() {
			p.PinnedAt = time.Now().UTC()
		}
		pp.Pins = append(pp.Pins, p)
		pf.Projects[project] = pp
		return true
	})
}

// RemovePin removes a pin; reports whether one was removed.
func RemovePin(path, project, workdirHash, id string) (bool, error) {
	removed := false
	err := mutatePins(path, func(pf *pinFile) bool {
		pp, ok := pf.Projects[project]
		if !ok || pp.WorkdirHash != workdirHash {
			return false
		}
		out := pp.Pins[:0:0]
		for _, e := range pp.Pins {
			if e.ID == id {
				removed = true
				continue
			}
			out = append(out, e)
		}
		if !removed {
			return false
		}
		pp.Pins = out
		if len(out) == 0 {
			delete(pf.Projects, project)
		} else {
			pf.Projects[project] = pp
		}
		return true
	})
	return removed, err
}

// PurgeFrequentPins deletes every stored Frequent pin (they hold prompt text)
// for a project, whatever folder they were made in. Returns the count.
func PurgeFrequentPins(path, project string) (int, error) {
	n := 0
	err := mutatePins(path, func(pf *pinFile) bool {
		pp, ok := pf.Projects[project]
		if !ok {
			return false
		}
		keep := pp.Pins[:0:0]
		for _, e := range pp.Pins {
			if e.Section == "frequent" || e.Text != "" {
				n++
				continue
			}
			keep = append(keep, e)
		}
		if n == 0 {
			return false
		}
		pp.Pins = keep
		if len(keep) == 0 {
			delete(pf.Projects, project)
		} else {
			pf.Projects[project] = pp
		}
		return true
	})
	return n, err
}

// RenamePins moves a project's pins to a new name (same folder, so the
// folder hash travels with them). An existing entry under newName is replaced.
func RenamePins(path, oldName, newName string) error {
	return mutatePins(path, func(pf *pinFile) bool {
		pp, ok := pf.Projects[oldName]
		if !ok || oldName == newName {
			return false
		}
		delete(pf.Projects, oldName)
		pf.Projects[newName] = pp
		return true
	})
}

// PurgePins drops all of a project's pins (used by rename/remove).
func PurgePins(path, project string) error {
	return mutatePins(path, func(pf *pinFile) bool {
		if _, ok := pf.Projects[project]; !ok {
			return false
		}
		delete(pf.Projects, project)
		return true
	})
}

// PinnedItem is one row of the additive `pinned` section.
type PinnedItem struct {
	ID         string `json:"id"`
	Section    string `json:"section"`
	Title      string `json:"title"`
	Text       string `json:"text,omitempty"`
	Available  bool   `json:"available"`
	Reason     string `json:"reason,omitempty"`
	PinnedAt   string `json:"pinned_at,omitempty"`
	Kind       string `json:"kind,omitempty"`
	Command    string `json:"command,omitempty"`
	NeedsInput bool   `json:"needs_input,omitempty"`
}

// PinnedSection is the `pinned` section, emitted first.
type PinnedSection struct {
	Section
	// Recovered: the pin file was corrupt, quarantined to
	// quick_pins.json.corrupt, and the pins were reset. Rejected: the stored
	// pins belong to a different folder that used this project name.
	Recovered bool         `json:"recovered,omitempty"`
	Rejected  bool         `json:"rejected,omitempty"`
	Items     []PinnedItem `json:"items"`
}

// ResolvePins turns stored pins into rows. Saved/script pins are checked
// against the live sections; a missing target stays as an unavailable row
// rather than vanishing. Frequent pins are self-contained.
func ResolvePins(pins []Pin, saved SavedSection, scripts ScriptsSection) PinnedSection {
	if len(pins) == 0 {
		return PinnedSection{Section: Empty("nothing pinned yet"), Items: []PinnedItem{}}
	}
	savedBy := map[string]SavedItem{}
	for _, s := range saved.Items {
		savedBy[s.ID] = s
	}
	scriptBy := map[string]ScriptItem{}
	for _, s := range scripts.Items {
		scriptBy[s.ID] = s
	}
	items := make([]PinnedItem, 0, len(pins))
	for _, p := range pins {
		it := PinnedItem{ID: p.ID, Section: p.Section, Title: p.Title, Text: p.Text, Available: true}
		if !p.PinnedAt.IsZero() {
			it.PinnedAt = p.PinnedAt.UTC().Format(time.RFC3339)
		}
		switch p.Section {
		case "saved":
			if s, ok := savedBy[p.ID]; ok {
				it.NeedsInput = s.NeedsInput
			} else {
				it.Available, it.Reason = false, "saved template no longer exists"
			}
		case "scripts":
			if s, ok := scriptBy[p.ID]; ok {
				it.Kind, it.Command = string(s.Kind), s.Command
			} else {
				it.Available, it.Reason = false, "script is no longer declared"
			}
		}
		items = append(items, it)
	}
	return PinnedSection{Section: OK(), Items: items}
}

// MarkPinned flags every item whose id is pinned.
func MarkPinned(ids map[string]bool, f *FrequentSection, s *SavedSection, c *ScriptsSection) {
	for i := range f.Items {
		f.Items[i].Pinned = ids[f.Items[i].ID]
	}
	for i := range s.Items {
		s.Items[i].Pinned = ids[s.Items[i].ID]
	}
	for i := range c.Items {
		c.Items[i].Pinned = ids[c.Items[i].ID]
	}
}

// SourceMS is per-section wall time for one call (additive diagnostics).
type SourceMS struct {
	Pinned    int64 `json:"pinned"`
	Frequent  int64 `json:"frequent"`
	Saved     int64 `json:"saved"`
	Scripts   int64 `json:"scripts"`
	Context   int64 `json:"context"`
	CacheRead int64 `json:"cache_read"`
	Total     int64 `json:"total"`
}
