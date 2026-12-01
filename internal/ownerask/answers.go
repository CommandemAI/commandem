package ownerask

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// AnswersSchema is the sidecar schema version. A writer refuses to rewrite a
// file stamped newer than this.
const AnswersSchema = 1

// AnswerRuleTaskStrict is the first answer rule under which a task step needs
// an option or a done phrase.
const AnswerRuleTaskStrict = 2

// AnswerRuleDecisionStrict is the rule under which a decision with options also
// needs a matching reply. It is the current rule: every entry is stamped with it.
const AnswerRuleDecisionStrict = 3

// AnswerEntry is one step's detection state. Additive: new keys may be added,
// none renamed.
type AnswerEntry struct {
	Answered   bool   `json:"answered,omitempty"`
	AnsweredAt string `json:"answered_at,omitempty"`
	Excerpt    string `json:"answer_excerpt,omitempty"`
	Anchor     string `json:"anchor,omitempty"`
	// CheckedSize is the transcript size at the last unanswered check; it lets
	// the next read skip an unchanged file with one stat.
	CheckedSize int64 `json:"checked_size,omitempty"`
	// Note is the reason the chat could not be read (anchor outside the read
	// window, session gone, ...) so the card can say why it will not close.
	Note string `json:"note,omitempty"`
	// Rule is the answer rule an Answered entry was recorded under; absent
	// (0) is the original rule, under which any reply answered a task step.
	Rule int `json:"rule,omitempty"`
	// Revoked says an earlier answer was withdrawn and why; RevokedAt is when.
	// Additive; the entry is then unanswered again.
	Revoked   string `json:"revoked,omitempty"`
	RevokedAt string `json:"revoked_at,omitempty"`
	// Relay is the answer's way back to the lane that raised the step, set when
	// the Admiral asked the step (additive).
	Relay *RelayEntry `json:"relay,omitempty"`
	// Source says where a recorded answer came from when it was not detected
	// in a chat ("cli", "web", ...), and OptionIndex is the 1-based option the
	// owner picked there (additive; see RecordAnswer).
	Source      string `json:"source,omitempty"`
	OptionIndex int    `json:"option_index,omitempty"`
}

// AnswersFile is <support>/owner_step_answers.json, keyed by owner step id
// (project:mission:task).
type AnswersFile struct {
	SchemaVersion int                    `json:"schema_version"`
	Answers       map[string]AnswerEntry `json:"answers"`
}

// AnswersPath is the sidecar location.
func AnswersPath() string { return filepath.Join(support.Dir(), "owner_step_answers.json") }

// ReadAnswers loads the sidecar. A corrupt file is quarantined to
// <name>.corrupt and read as empty; a missing one is empty. The returned
// schema lets a writer refuse a file from a newer binary.
func ReadAnswers() AnswersFile {
	f := AnswersFile{SchemaVersion: AnswersSchema, Answers: map[string]AnswerEntry{}}
	p := AnswersPath()
	b, err := os.ReadFile(p)
	if err != nil {
		return f
	}
	var in AnswersFile
	if json.Unmarshal(b, &in) != nil {
		_, _ = store.QuarantineCorrupt(p)
		return f
	}
	if in.Answers == nil {
		in.Answers = map[string]AnswerEntry{}
	}
	return in
}

// MutateAnswers read-modify-writes the sidecar under its lock. It refuses to
// rewrite a file stamped with a newer schema. fn returns false for no change.
func MutateAnswers(fn func(*AnswersFile) bool) error {
	p := AnswersPath()
	if support.Dir() == "" {
		return errors.New("ownerask: no support directory")
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	return store.WithLock(p, func() error {
		f := ReadAnswers()
		if f.SchemaVersion > AnswersSchema {
			return fmt.Errorf("owner_step_answers.json written by a newer commandem (v%d > v%d); refusing to rewrite", f.SchemaVersion, AnswersSchema)
		}
		if !fn(&f) {
			return nil
		}
		f.SchemaVersion = AnswersSchema
		b, err := json.MarshalIndent(f, "", "  ")
		if err != nil {
			return err
		}
		return store.WriteAtomic(p, b, 0o600)
	})
}
