package verifier

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"runtime"
	"strings"

	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/secrets"
)

const (
	recordSchema = 1
	ruleVersion  = 1
	// maxJournalPayload is the journal's per-entry ceiling (48 KiB).
	maxJournalPayload = 48 << 10
)

// Version is stamped into every record. Callers may set it to the binary
// version; the default says plainly that it was not.
var Version = "dev"

func newRecordID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		// Never fail an attempt over an id; the id is not a secret.
		return "cr-0000000000000000"
	}
	return "cr-" + hex.EncodeToString(b)
}

func environment() EnvInfo {
	return EnvInfo{OS: runtime.GOOS, Arch: runtime.GOARCH, Go: runtime.Version(),
		Isolation: "none", Runner: "commandem_clean_checkout"}
}

// checkLabel is a bounded, redacted description of the check.
func checkLabel(c Check) string {
	switch {
	case c.Contract != nil:
		return boundLabel(c.Contract.Title)
	case c.Command != "":
		return boundLabel(c.Command)
	}
	return ""
}

func boundLabel(s string) string {
	s = secrets.Apply(strings.Join(strings.Fields(s), " "))
	if len(s) > 120 {
		s = strings.ToValidUTF8(s[:120], "") + "..."
	}
	return s
}

func checkKind(c Check) string {
	if c.Contract != nil {
		return "contract"
	}
	return "command"
}

func (r Record) hasArm(label string) bool {
	for _, a := range r.Arms {
		if a.Label == label {
			return true
		}
	}
	return false
}

// JournalPayload is the record without arm excerpts and without per-check
// detail text (both can carry command output), for the append-only journal.
// It refuses a record over 48 KiB rather than truncating it silently.
func (r Record) JournalPayload() ([]byte, error) {
	c := r
	c.Arms = make([]ArmRecord, len(r.Arms))
	for i, a := range r.Arms {
		a.Excerpt = ""
		a.Gate = nil
		if a.Claims != nil {
			claims := make([]gatecontract.ClaimResult, len(a.Claims))
			for j, cl := range a.Claims {
				cl.Detail = ""
				checks := make([]gatecontract.CheckResult, len(cl.Checks))
				for k, ck := range cl.Checks {
					ck.Detail = ""
					checks[k] = ck
				}
				cl.Checks = checks
				claims[j] = cl
			}
			a.Claims = claims
		}
		c.Arms[i] = a
	}
	b, err := json.Marshal(c)
	if err != nil {
		return nil, fmt.Errorf("marshal verification record: %w", err)
	}
	if len(b) > maxJournalPayload {
		return nil, fmt.Errorf("verification record is %d bytes, over the %d byte journal limit", len(b), maxJournalPayload)
	}
	return b, nil
}
