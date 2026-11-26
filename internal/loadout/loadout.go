// Package loadout is the Go-side reader of the Loadouts the desktop app saves.
//
// Loadouts are authored in the app (WorkMode) and live in app preferences. Go
// never reads the app's preference store. Instead the app writes this file
// atomically on every Loadout save: <support>/loadouts.json, mode 0600,
// stamped with schema_version. This package reads it, resolves a Loadout by id
// or name, and maps it onto the fields an unattended worker honors.
//
// Deterministic only: no model output feeds a Loadout resolution, and a
// Loadout never lifts the tool floor (see Mode).
package loadout

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/CommandemAI/commandem/internal/asknote"
	"github.com/CommandemAI/commandem/internal/support"
)

// CurrentSchemaVersion is the newest file schema this binary understands.
const CurrentSchemaVersion = 1

// FileName is the exported file inside the support directory.
const FileName = "loadouts.json"

// Loadout is the non-secret execution setup an unattended worker can honor.
type Loadout struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	BuiltIn        bool     `json:"built_in,omitempty"`
	Agent          string   `json:"agent"`
	Model          string   `json:"model,omitempty"`
	Effort         string   `json:"effort,omitempty"`
	Account        string   `json:"account,omitempty"`
	PermissionMode string   `json:"permission_mode,omitempty"`
	PrivacyMode    string   `json:"privacy_mode,omitempty"`
	Integrations   []string `json:"integrations,omitempty"`
	// Ask is the owner-authored "how to ask this agent" note (guidance only).
	Ask *asknote.AskNote `json:"ask,omitempty"`
	// AskInvalid is why a saved note was dropped on load; never serialized.
	AskInvalid string `json:"-"`
}

// File is the on-disk document. New fields are additive.
type File struct {
	SchemaVersion int       `json:"schema_version"`
	Loadouts      []Loadout `json:"loadouts"`
}

// ErrNewerSchema marks a file written by a newer app than this binary knows.
var ErrNewerSchema = errors.New("loadouts file has a newer schema than this binary understands")

// Path is the exported file location.
func Path() string { return support.Path(FileName) }

// MaxFileBytes caps the exported file; a larger one is refused unread.
const MaxFileBytes = 1 << 20

// Load reads the exported file. It never writes: a missing file reads as
// empty; a corrupt, oversized, non-regular or symlinked file is an error
// ("unreadable") so a read-only preview cannot quarantine the app's file; a
// newer schema is an error. The app owns the file and re-exports it.
func Load() (File, error) { return LoadFrom(Path()) }

// LoadFrom is Load for an explicit path.
func LoadFrom(path string) (File, error) {
	fi, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return File{SchemaVersion: CurrentSchemaVersion}, nil
	}
	if err != nil {
		return File{}, fmt.Errorf("read loadouts: %w", err)
	}
	if !fi.Mode().IsRegular() {
		return File{}, fmt.Errorf("loadouts file is unreadable: not a regular file (symlinks are refused)")
	}
	if fi.Size() > MaxFileBytes {
		return File{}, fmt.Errorf("loadouts file is unreadable: larger than %d bytes", MaxFileBytes)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return File{}, fmt.Errorf("read loadouts: %w", err)
	}
	var f File
	if err := json.Unmarshal(raw, &f); err != nil {
		return File{}, fmt.Errorf("loadouts file is unreadable (corrupt JSON, left untouched; open the app to re-export): %w", err)
	}
	if f.SchemaVersion > CurrentSchemaVersion {
		return File{}, fmt.Errorf("%w (file %d, known %d)", ErrNewerSchema, f.SchemaVersion, CurrentSchemaVersion)
	}
	f.checkNotes()
	return f, nil
}

// Resolve finds a Loadout by exact id, then by case-insensitive exact name.
// An unknown or ambiguous reference is an error naming the cause.
func (f File) Resolve(ref string) (Loadout, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return Loadout{}, errors.New("empty Loadout reference")
	}
	var byID []Loadout
	for _, l := range f.Loadouts {
		if l.ID == ref {
			byID = append(byID, l)
		}
	}
	if len(byID) > 1 {
		return Loadout{}, fmt.Errorf("Loadout id %q is duplicated (%d entries); fix it in the app", ref, len(byID))
	}
	if len(byID) == 1 {
		return byID[0], nil
	}
	var hits []Loadout
	for _, l := range f.Loadouts {
		if strings.EqualFold(l.Name, ref) {
			hits = append(hits, l)
		}
	}
	switch len(hits) {
	case 1:
		return hits[0], nil
	case 0:
		return Loadout{}, fmt.Errorf("unknown Loadout %q (%d known; the app exports them to %s)", ref, len(f.Loadouts), FileName)
	}
	return Loadout{}, fmt.Errorf("Loadout name %q is ambiguous (%d matches); use its id", ref, len(hits))
}

// inherit reports whether an app value means "use the runtime default".
func inherit(v string) string {
	v = strings.TrimSpace(v)
	if v == "" || strings.EqualFold(v, "default") {
		return ""
	}
	return v
}

// Settings are the route fields a Loadout supplies to a worker. Empty means
// the Loadout leaves the field to the runtime default.
type Settings struct {
	Agent, Model, Effort, Account string
}

// Settings maps the Loadout onto route fields.
func (l Loadout) Settings() Settings {
	return Settings{Agent: inherit(l.Agent), Model: inherit(l.Model), Effort: inherit(l.Effort), Account: inherit(l.Account)}
}

// Mode is how an unattended worker honors the Loadout's permission mode.
type Mode struct {
	// Declared is the Loadout's mode as saved.
	Declared string
	// ReadOnly is true when the mode is plan or default: the worker gets an
	// inspection-only instruction and a post-run repository check. This does
	// not restrict tools and never substitutes for a required verifier.
	ReadOnly bool
	// Note is the disclosure line shown at preview and spawn.
	Note string
}

// ResolveMode maps a permission mode for UNATTENDED execution. No mode lifts
// the tool floor: bypass and acceptEdits run exactly as a worker with no
// Loadout does (bypassPermissions under the floor); plan and default are
// honored as read-only; anything else is refused so it cannot be guessed.
func ResolveMode(declared string) (Mode, error) {
	d := strings.TrimSpace(declared)
	switch d {
	case "", "bypassPermissions", "acceptEdits":
		m := Mode{Declared: d}
		if d == "" {
			m.Declared = "bypassPermissions"
		}
		m.Note = "mode " + m.Declared + ": standard unattended run; the tool floor stays and the Loadout lifts nothing"
		return m, nil
	case "plan", "default":
		return Mode{Declared: d, ReadOnly: true, Note: "mode " + d + ": NOT engine-enforced read-only. The worker has the standard unattended access (the Claude tool floor, or the engine's own mode), is told not to edit, and the run fails if the repository changed. A non-Claude worker still needs a verify command"}, nil
	}
	return Mode{}, fmt.Errorf("Loadout permission mode %q is not supported for unattended workers", d)
}

// CheckPrivacy refuses any non-standard privacy mode: fleet workers do not
// implement incognito or strict retention, and silently ignoring it would
// loosen the owner's choice.
func (l Loadout) CheckPrivacy() error {
	p := strings.TrimSpace(l.PrivacyMode)
	if p == "" || p == "standard" {
		return nil
	}
	return fmt.Errorf("Loadout %q uses privacy mode %q, which unattended workers do not support; refusing rather than ignoring it", l.Name, p)
}

// checkNotes validates every ask note with the shared asknote caps. A note
// that fails is dropped (the Loadout still resolves and runs) and the reason
// is kept in AskInvalid, so one bad note never blocks dispatch.
func (f *File) checkNotes() {
	for i := range f.Loadouts {
		l := &f.Loadouts[i]
		if l.Ask == nil {
			continue
		}
		if err := l.Ask.Validate(); err != nil {
			l.AskInvalid = err.Error()
			l.Ask = nil
		}
	}
}
