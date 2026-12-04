package morningbrief

import (
	"encoding/json"
	"os"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// The dismissal is one tiny file holding the day it was last dismissed. It is
// written once per explicit dismiss (never per keystroke or per render), with
// store.WriteAtomic.
const dismissSchema = 1

type dismissFile struct {
	SchemaVersion int    `json:"schema_version"`
	Day           string `json:"day"`
}

func dismissPath() string { return support.Path("morning_brief_dismissed.json") }

// IsDismissed reports whether the brief for day was dismissed. A missing,
// corrupt or newer-schema file reads as not dismissed.
func IsDismissed(day string) bool {
	b, err := os.ReadFile(dismissPath())
	if err != nil {
		return false
	}
	var f dismissFile
	if json.Unmarshal(b, &f) != nil || f.SchemaVersion > dismissSchema {
		return false
	}
	return f.Day == day
}

// Dismiss records that the brief for day was dismissed.
func Dismiss(day string) error {
	b, err := json.Marshal(dismissFile{SchemaVersion: dismissSchema, Day: day})
	if err != nil {
		return err
	}
	return store.WriteAtomic(dismissPath(), append(b, '\n'), 0o600)
}
