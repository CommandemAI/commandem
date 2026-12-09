package laneid

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/support"
)

// Identity is who is calling, as far as the environment and the chat ledger
// can say. Every consumer (workbench take and claim, squadron lease and join,
// write windows) resolves the caller through Caller so they cannot disagree.
type Identity struct {
	// SessionID is the agent engine's session id; it changes on resume.
	SessionID string
	// LaneKey is the chat tab's preference key. It outlives the session and
	// the address, so a tab that resumes or restarts is still the same lane.
	// An address is never a lane key: closed tabs get their numbers reused.
	LaneKey string
	// Address is the live ledger address, set only while its process matches.
	Address string
	// Project is the channel's project as recorded by the authenticated ledger.
	Project       string
	Agent         string
	Account       string
	MemberID      string
	ParentSession string
	// PID and PIDStart name the owning agent process when ancestry found one.
	PID      int
	PIDStart string
	// Source names what established SessionID or LaneKey: "env", "address",
	// "preference_key", "ancestry", or "" when nothing resolved.
	Source string
}

// Resolved reports whether the caller can be told apart from any other lane.
func (i Identity) Resolved() bool { return i.SessionID != "" || i.LaneKey != "" }

// Deps are the outside facts Caller reads. A nil field means "unknown".
type Deps struct {
	Getenv         func(string) string
	Lanes          []chatlanes.Entry
	ProcessMatches func(pid int, birth string) bool
	// Ancestry returns the long-lived agent process that is running the
	// caller, with its start time; known is false when none was found.
	Ancestry func() (pid int, birth string, known bool)
}

// Defaults supply the process checks the real Caller uses. The command
// package sets them (laneid cannot import the packages that implement them).
var Defaults struct {
	ProcessMatches func(pid int, birth string) bool
	Ancestry       func() (pid int, birth string, known bool)
}

// Caller resolves the identity of this process from the real environment and
// the chat ledger.
func Caller() Identity { return CallerWithAncestry(Defaults.Ancestry) }

// CallerWithAncestry is Caller with the ancestry lookup supplied by a caller
// that already walked the process tree, so it is not walked twice.
func CallerWithAncestry(ancestry func() (int, string, bool)) Identity {
	d := Deps{Getenv: os.Getenv, ProcessMatches: Defaults.ProcessMatches, Ancestry: ancestry}
	if snap, err := chatlanes.Read(support.InspectionPath("chat_processes.json")); err == nil {
		d.Lanes = snap.Lanes
	}
	return CallerFrom(d)
}

// NormalizeKey makes a preference key safe to store on one line: control
// characters (the app joins project and tab with U+0001) become "|", and an
// over-long key becomes its hash. Equal keys always normalize equally.
func NormalizeKey(key string) string {
	key = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			return '|'
		}
		return r
	}, strings.TrimSpace(key))
	if utf8.RuneCountInString(key) > 200 {
		sum := sha256.Sum256([]byte(key))
		return "sha256:" + hex.EncodeToString(sum[:])
	}
	return key
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return strings.TrimSpace(*p)
}

// CallerFrom resolves the caller from explicit inputs. Order: the
// COMMANDEM_SESSION_ID then CLAUDE_CODE_SESSION_ID variables; the live ledger
// row at COMMANDEM_CHAT_ADDRESS; the ledger row of COMMANDEM_CHAT_PREFERENCE_KEY;
// the ledger row whose process is this caller's ancestor. A found row also
// fills the lane key, address, agent and account.
func CallerFrom(d Deps) Identity {
	env := func(k string) string {
		if d.Getenv == nil {
			return ""
		}
		return strings.TrimSpace(d.Getenv(k))
	}
	id := Identity{
		MemberID:      env("COMMANDEM_SQUADRON_MEMBER"),
		ParentSession: env("COMMANDEM_SQUADRON_PARENT_SESSION"),
		LaneKey:       NormalizeKey(env("COMMANDEM_CHAT_PREFERENCE_KEY")),
		Agent:         env("COMMANDEM_CHAT_AGENT"),
	}
	for _, k := range []string{"COMMANDEM_SESSION_ID", "CLAUDE_CODE_SESSION_ID"} {
		if v := env(k); v != "" {
			id.SessionID, id.Source = v, "env"
			break
		}
	}
	live := func(e chatlanes.Entry) bool { return MatchesProcess(e, d.ProcessMatches) }
	unique := func(match func(chatlanes.Entry) bool) (chatlanes.Entry, bool) {
		var found chatlanes.Entry
		n := 0
		for _, e := range d.Lanes {
			if match(e) {
				found = e
				n++
			}
		}
		return found, n == 1
	}

	var row chatlanes.Entry
	var how string
	if addr := env("COMMANDEM_CHAT_ADDRESS"); addr != "" {
		// A reused address must not inherit: the row's process must match.
		if e, ok := unique(func(e chatlanes.Entry) bool { return str(e.Address) == addr && live(e) }); ok {
			row, how = e, "address"
		}
	}
	if how == "" && id.LaneKey != "" {
		key := id.LaneKey
		if e, ok := unique(func(e chatlanes.Entry) bool { return NormalizeKey(str(e.PreferenceKey)) == key && live(e) }); ok {
			row, how = e, "preference_key"
		} else if e, ok := unique(func(e chatlanes.Entry) bool { return NormalizeKey(str(e.PreferenceKey)) == key }); ok {
			// The tab is known but not running; its session is not the caller's.
			row, how = e, "preference_key_stale"
		}
	}
	if how == "" && id.SessionID != "" {
		// An exact live row for the session still supplies lane and account.
		if e, ok := Resolve(id.SessionID, d.Lanes, d.ProcessMatches); ok {
			row, how = e, "session"
		}
	}
	if how == "" && d.Ancestry != nil {
		if pid, birth, known := d.Ancestry(); known && pid > 0 && birth != "" {
			id.PID, id.PIDStart = pid, birth
			if e, ok := unique(func(e chatlanes.Entry) bool {
				return MatchesProcess(e, func(p int, b string) bool { return p == pid && b == birth })
			}); ok {
				row, how = e, "ancestry"
			}
		}
	}
	if how == "" {
		return id
	}
	if how != "preference_key_stale" {
		id.Address = str(row.Address)
		if id.SessionID == "" {
			if s := str(row.SessionID); s != "" {
				id.SessionID, id.Source = s, how
			}
		}
	}
	if id.LaneKey == "" {
		if k := NormalizeKey(str(row.PreferenceKey)); k != "" {
			id.LaneKey = k
			if id.Source == "" {
				id.Source = how
			}
		}
	}
	if a := str(row.Agent); a != "" {
		id.Agent = a
	}
	id.Account = str(row.Account)
	if id.Source == "" && id.LaneKey != "" {
		id.Source = "env"
	}
	return id
}

// Holder is the recorded owner of something a caller may try to use.
type Holder struct {
	SessionID     string
	LaneKey       string
	ParentSession string
	MemberID      string
}

// SameHolder reports whether the caller is the holder: the same tab (equal
// lane keys), the same session, or a sub-agent of the holder's session. A
// holder bound to a squadron member is only matched by that member.
func SameHolder(h Holder, c Identity) bool {
	if h.MemberID != "" && c.MemberID != h.MemberID {
		return false
	}
	switch {
	case h.LaneKey != "" && h.LaneKey == c.LaneKey:
		return true
	case h.SessionID != "" && h.SessionID == c.SessionID:
		return true
	case h.SessionID != "" && h.SessionID == c.ParentSession:
		return true
	case h.ParentSession != "" && (h.ParentSession == c.SessionID ||
		(h.MemberID != "" && h.ParentSession == c.ParentSession)):
		return true
	}
	return false
}

// CanonicalKey is the unique-lane form of a preference key: a pane key gains
// "tab:0" so the primary tab reads like every other tab. See
// announce.CanonicalLaneKey.
func CanonicalKey(key string) string { return announce.CanonicalLaneKey(key) }

// SameKey reports whether two preference keys name the same tab.
func SameKey(a, b string) bool { return announce.SameLaneKey(a, b) }
