package share

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/CommandemAI/commandem/internal/loadout"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// InboxFileName is where `share import --apply` leaves Loadouts for the app.
// Go never writes app preferences, so the app reads this file, shows how many
// are waiting, adds them on the owner's confirmation and then re-exports
// loadouts.json as it always does.
const InboxFileName = "loadouts_inbox.json"

// InboxSchemaVersion is the newest inbox schema this binary writes.
const InboxSchemaVersion = 1

// InboxEntry is one waiting Loadout. Replace asks the app to overwrite the
// Loadout of the same name instead of adding a second one.
type InboxEntry struct {
	loadout.Loadout
	SourceSHA256 string `json:"source_sha256,omitempty"`
	Replace      bool   `json:"replace,omitempty"`
}

// Inbox is the on-disk document; new fields are additive.
type Inbox struct {
	SchemaVersion int          `json:"schema_version"`
	Loadouts      []InboxEntry `json:"loadouts"`
}

// InboxPath is the inbox location.
func InboxPath() string { return support.Path(InboxFileName) }

// ReadInbox reads the inbox. A missing file is empty; a corrupt or newer file
// is an error and is left untouched.
func ReadInbox(path string) (Inbox, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Inbox{SchemaVersion: InboxSchemaVersion}, nil
	}
	if err != nil {
		return Inbox{}, fmt.Errorf("read Loadout inbox: %w", err)
	}
	var in Inbox
	if err := json.Unmarshal(raw, &in); err != nil {
		return Inbox{}, fmt.Errorf("Loadout inbox is unreadable (left untouched): %w", err)
	}
	if in.SchemaVersion > InboxSchemaVersion {
		return Inbox{}, fmt.Errorf("Loadout inbox has schema %d, newer than this binary knows (%d); left untouched", in.SchemaVersion, InboxSchemaVersion)
	}
	return in, nil
}

// Waiting reports whether a Loadout of this name already waits in the inbox.
func (in Inbox) Waiting(name string) bool {
	for _, e := range in.Loadouts {
		if strings.EqualFold(e.Name, name) {
			return true
		}
	}
	return false
}

// Add puts a Loadout in the inbox; a waiting one of the same name is replaced.
func (in *Inbox) Add(e InboxEntry) {
	in.SchemaVersion = InboxSchemaVersion
	for i := range in.Loadouts {
		if strings.EqualFold(in.Loadouts[i].Name, e.Name) {
			in.Loadouts[i] = e
			return
		}
	}
	in.Loadouts = append(in.Loadouts, e)
}

// WriteInbox saves the inbox atomically, mode 0600.
func WriteInbox(path string, in Inbox) error {
	in.SchemaVersion = InboxSchemaVersion
	b, err := json.MarshalIndent(in, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteAtomic(path, append(b, '\n'), 0o600)
}
