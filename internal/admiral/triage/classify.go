package triage

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/announce"
)

type Delivery string

const (
	Immediate Delivery = "immediate"
	Batch     Delivery = "batch"
)

// Classify batches only an explicit status for the Admiral from a known
// sender. The caller establishes identity from the lane ledger.
func Classify(record announce.Record, senderKnown, targetIsAdmiral bool) Delivery {
	if !senderKnown || strings.TrimSpace(record.From) == "" || !targetIsAdmiral ||
		record.Kind != announce.KindStatus || !utf8.ValidString(record.Message) {
		return Immediate
	}
	words := strings.FieldsFunc(strings.ToLower(record.Message), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r)
	})
	if len(words) == 0 {
		return Immediate
	}
	message := " " + strings.Join(words, " ") + " "
	for _, phrase := range []string{
		"failure", "failed", "failing", "main red", "main is red",
		"land refused", "landing refused", "push refused", "refused a land",
		"security", "vulnerability", "vulnerabilities", "vulnerable", "credential leak", "secret leak",
		"credentials exposed", "token exposed", "exploit", "exploited",
		"owner step", "owner decision", "owner approval", "owner action", "needs you",
	} {
		if strings.Contains(message, " "+phrase+" ") {
			return Immediate
		}
	}
	return Batch
}
