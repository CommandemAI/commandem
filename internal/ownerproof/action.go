package ownerproof

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// Action types an owner proof can cover.
const (
	ActionOwnerAccepted            = "owner.accepted"
	ActionCheckAccepted            = "check.accepted"
	ActionOwnerSeen                = "owner.seen"
	ActionOwnerDismissed           = "owner.dismissed"
	ActionOwnerAcceptanceWithdrawn = "owner.acceptance_withdrawn"
	ActionCrewSessionGranted       = "crew.session_granted"
	ActionOwnerDeviceEnrolled      = "owner.device_enrolled"
)

// MaxTitle bounds the display title (part of the hash so a prompt cannot lie).
const MaxTitle = 200

// ErrBadAction names an action that cannot be canonicalised.
var ErrBadAction = errors.New("ownerproof: invalid action")

// Action is the one act a token authorises. The verifying side builds it from
// its own parsed arguments and the payload it is about to write.
type Action struct {
	Type    string
	Project string
	Mission string
	Run     string
	// Check is "<gate id>@<revision>".
	Check  string
	Commit string
	// Runs is a batch mark; Canonical sorts it.
	Runs []string
	// PayloadSHA256 is the sha256 of the event payload bytes the CLI will write.
	PayloadSHA256 string
	// Title is display only, bounded, and part of the hash.
	Title string
}

var knownActions = map[string]bool{
	ActionOwnerAccepted: true, ActionCheckAccepted: true, ActionOwnerSeen: true, ActionOwnerDismissed: true,
	ActionOwnerAcceptanceWithdrawn: true, ActionCrewSessionGranted: true, ActionOwnerDeviceEnrolled: true,
}

// Validate refuses an action that has no type, an unknown type, invalid UTF-8,
// a control character, or a title over MaxTitle.
func (a Action) Validate() error {
	if !knownActions[a.Type] {
		return fmt.Errorf("%w: unknown type %q", ErrBadAction, a.Type)
	}
	fields := append([]string{a.Project, a.Mission, a.Run, a.Check, a.Commit, a.PayloadSHA256, a.Title}, a.Runs...)
	for _, f := range fields {
		if !utf8.ValidString(f) {
			return fmt.Errorf("%w: not valid UTF-8", ErrBadAction)
		}
		for _, r := range f {
			if r < 0x20 || r == 0x7f {
				return fmt.Errorf("%w: control character", ErrBadAction)
			}
		}
	}
	if utf8.RuneCountInString(a.Title) > MaxTitle {
		return fmt.Errorf("%w: title over %d characters", ErrBadAction, MaxTitle)
	}
	return nil
}

func jstr(s string) []byte {
	b, _ := json.Marshal(norm.NFC.String(s))
	return b
}

// Canonical is the fixed-key-order, no-whitespace, UTF-8 NFC encoding that the
// hash covers. Golden-tested: a change here invalidates every recorded proof.
func (a Action) Canonical() []byte {
	runs := append([]string(nil), a.Runs...)
	sort.Strings(runs)
	var b strings.Builder
	first := true
	w := func(key string, val []byte) {
		if !first {
			b.WriteByte(',')
		}
		first = false
		b.Write(jstr(key))
		b.WriteByte(':')
		b.Write(val)
	}
	b.WriteByte('{')
	w("type", jstr(a.Type))
	w("project", jstr(a.Project))
	w("mission", jstr(a.Mission))
	w("run", jstr(a.Run))
	w("check", jstr(a.Check))
	w("commit", jstr(a.Commit))
	var rs strings.Builder
	rs.WriteByte('[')
	for i, r := range runs {
		if i > 0 {
			rs.WriteByte(',')
		}
		rs.Write(jstr(r))
	}
	rs.WriteByte(']')
	w("runs", []byte(rs.String()))
	w("payload_sha256", jstr(a.PayloadSHA256))
	w("title", jstr(a.Title))
	b.WriteByte('}')
	return []byte(b.String())
}

// Hash is sha256 hex of "commandem-owner-action-v1\n" + Canonical().
func (a Action) Hash() string {
	h := sha256.New()
	h.Write([]byte("commandem-owner-action-v1\n"))
	h.Write(a.Canonical())
	return hex.EncodeToString(h.Sum(nil))
}
