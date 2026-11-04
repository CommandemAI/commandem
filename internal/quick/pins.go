package quick

import (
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

type pinFile struct {
	SchemaVersion int              `json:"schema_version"`
	Projects      map[string][]Pin `json:"projects"`
}

// ErrNewerSchema is returned when a write would rewrite a file stamped by a
// newer binary.
var ErrNewerSchema = errors.New("quick: state file is from a newer commandem; refusing to rewrite")

func readPinFile(path string) (pinFile, error) {
	pf := pinFile{SchemaVersion: PinsSchemaVersion, Projects: map[string][]Pin{}}
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return pf, nil
		}
		return pf, err
	}
	var got pinFile
	if err := json.Unmarshal(b, &got); err != nil {
		_, _ = store.QuarantineCorrupt(path)
		return pf, nil
	}
	if got.Projects == nil {
		got.Projects = map[string][]Pin{}
	}
	return got, nil
}

// ListPins returns a project's pins in pinning order (oldest first).
func ListPins(path, project string) ([]Pin, error) {
	pf, err := readPinFile(path)
	if err != nil {
		return nil, err
	}
	pins := append([]Pin(nil), pf.Projects[project]...)
	sort.SliceStable(pins, func(i, j int) bool { return pins[i].PinnedAt.Before(pins[j].PinnedAt) })
	return pins, nil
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

	pf, err := readPinFile(path)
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

// AddPin pins an item (idempotent by id).
func AddPin(path, project string, p Pin) error {
	if p.ID == "" {
		return fmt.Errorf("quick: pin needs an id")
	}
	return mutatePins(path, func(pf *pinFile) bool {
		for _, e := range pf.Projects[project] {
			if e.ID == p.ID {
				return false
			}
		}
		if p.PinnedAt.IsZero() {
			p.PinnedAt = time.Now().UTC()
		}
		pf.Projects[project] = append(pf.Projects[project], p)
		return true
	})
}

// RemovePin removes a pin; reports whether one was removed.
func RemovePin(path, project, id string) (bool, error) {
	removed := false
	err := mutatePins(path, func(pf *pinFile) bool {
		cur := pf.Projects[project]
		out := cur[:0:0]
		for _, e := range cur {
			if e.ID == id {
				removed = true
				continue
			}
			out = append(out, e)
		}
		if !removed {
			return false
		}
		if len(out) == 0 {
			delete(pf.Projects, project)
		} else {
			pf.Projects[project] = out
		}
		return true
	})
	return removed, err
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
	Items []PinnedItem `json:"items"`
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
