package admiral

import (
	"strings"
	"time"
	"unicode"

	"github.com/CommandemAI/commandem/internal/memory"
)

// RelatedNote is one past note shown beside a wake as context. It is read
// from memory by a fixed lookup and never feeds a rule or a policy.
type RelatedNote struct {
	ID        string    `json:"id"`
	Project   string    `json:"project,omitempty"`
	Kind      string    `json:"kind,omitempty"`
	Text      string    `json:"text"`
	CreatedAt time.Time `json:"created_at"`
}

const (
	relatedNoteLimit = 2
	relatedNoteRunes = 240
)

// triggerWords names each trigger in the words a past note would use.
var triggerWords = map[string]string{
	"T1": "queue paused failures", "T2": "task failed", "T3": "stale holder claim",
	"T5": "blocked waiting owner", "T6": "account limit", "T7": "coordinator silent",
	"T10": "machine load heavy",
	"T14": "landings stalled ready heads", "T15": "idle lane ready work",
	"T16": "account usage pace limit", "T17": "support directory disk growth",
	"T18": "metrics source unavailable", "T19": "squadron report receipt lead",
}

// RelatedNotes returns up to limit past notes that name the escalation's
// trigger or its squadron, found by term overlap in memory. It uses no model
// and no network, and its result is context for the reader only.
func RelatedNotes(e Escalation, limit int) []RelatedNote {
	query := strings.TrimSpace(triggerWords[e.Trigger] + " " + e.Trigger + " " + e.Subject)
	if query == "" || limit <= 0 {
		return nil
	}
	hits, err := memory.SearchLocal(query, "", 20)
	if err != nil {
		return nil
	}
	trig := strings.ToLower(e.Trigger)
	subject := strings.ToLower(strings.TrimSpace(e.Subject))
	var out []RelatedNote
	for _, h := range hits {
		if h.Score <= 0 {
			continue
		}
		text := strings.ToLower(h.Text)
		// A note counts only when it names the trigger (as a word) or the squadron.
		if !hasWord(text, trig) && (subject == "" || !strings.Contains(text, subject)) {
			continue
		}
		t := []rune(h.Text)
		if len(t) > relatedNoteRunes {
			t = append(t[:relatedNoteRunes-1], '…')
		}
		out = append(out, RelatedNote{ID: h.ID, Project: h.Project, Kind: h.Kind, Text: string(t), CreatedAt: h.CreatedAt})
		if len(out) == limit {
			break
		}
	}
	return out
}

func hasWord(text, word string) bool {
	if word == "" {
		return false
	}
	for _, f := range strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if f == word {
			return true
		}
	}
	return false
}
