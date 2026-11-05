package agents

import (
	"strings"

	"github.com/CommandemAI/commandem/internal/secrets"
)

// ReceiptTitleMax bounds a stored receipt title, in runes.
const ReceiptTitleMax = 120

// ReceiptMissionTitle resolves a receipt's MissionRef to the Mission's title.
// It is set by the command layer (which can read the roadmap); nil, or an
// empty answer, means the Mission title is not known and the goal's first line
// is used instead. Nothing here calls a model.
var ReceiptMissionTitle func(missionRef string) string

// DeriveReceiptTitle is the short human title for a new receipt: the bound
// Mission's title when it resolves, else the first non-empty line of the
// goal. It is redacted and length-bounded, never inferred or summarised, and
// is empty when neither source has text (an empty title is omitted from the
// wire, and a reader must not invent one).
func DeriveReceiptTitle(r Receipt) string {
	if r.MissionRef != "" && ReceiptMissionTitle != nil {
		if t := clipTitle(ReceiptMissionTitle(r.MissionRef)); t != "" {
			return t
		}
	}
	for _, line := range strings.Split(r.Task, "\n") {
		if t := clipTitle(line); t != "" {
			return t
		}
	}
	return ""
}

func clipTitle(s string) string {
	s, _ = secrets.Redact(s)
	s = strings.Join(strings.Fields(s), " ")
	rs := []rune(s)
	if len(rs) > ReceiptTitleMax {
		return string(rs[:ReceiptTitleMax-1]) + "…"
	}
	return s
}
