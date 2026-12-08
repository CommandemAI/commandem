// Package announce is the cross-process store for OPERATOR NOTES staged by
// `commandem announce` and DELIVERED by the menubar app into live chat
// sessions.
//
// The direction is the mirror image of internal/approvals: there the
// app-spawned chat proxy WRITES an entry and any process READS/answers it;
// here the CLI WRITES a record and the APP reads and delivers it. The two
// processes are separate (the CLI can't reach into the app's live claude
// stdin), and only the app knows which sessions are live (ChatRegistry is
// in-memory, app-side), so the CLI STAGES the note and the app resolves
// live-vs-non-live at drain time. That is the whole IPC:
//
//   - CLI: `commandem announce <targets> "<msg>"` resolves the target set
//     (the same selector exec/orchestrate --all use) and writes one Record
//     per targeted project here. It executes nothing and spends nothing.
//   - APP: a background watcher (AnnounceWatch) polls this directory. Per
//     record, if that project's chat is LIVE it delivers the note as the
//     next turn via the existing write-through ("[operator] ..."); if not
//     live it tees the note into pendingDraft when Draft is set, else skips
//     it. It writes a content-free outcome receipt, then removes the record.
//     A valid receipt suppresses replay if a staging file survives cleanup.
//
// Like internal/approvals it is a DIRECTORY of one-file-per-record
// (announce/<id>.json), not a single shared file: the CLI creates each and
// the app removes it after delivery, so there is exactly one writer per file
// and no lock is needed. A corrupt file is QUARANTINED on read (renamed
// aside via store.QuarantineCorrupt) rather than silently dropped or allowed
// to poison the listing.
package announce

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/readyreport"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// Roles are the closed set of sender role ids a note may carry. Keep in sync
// with the app's OperatorNoteRoles table (the same ids MascotFace.personaImage
// is keyed by).
var Roles = []string{"orchestrator", "developer", "debugger", "reviewer", "planner", "tester", "researcher"}

// CommandCompact asks a live chat to compact its conversation.
const CommandCompact = "compact"

// CommandReload restarts a live chat's process and resumes its session, so it
// re-reads settings and policy.
const CommandReload = "reload"

// CommandSwitchAccount moves one live chat lane to another account: the app
// restarts its proxy on that account and resumes the session. Staged only by
// `commandem chat switch-account` (it needs an account), so it is not in
// Commands, which `announce --command` accepts.
const CommandSwitchAccount = "switch-account"

// Commands is the allowlist of Record.Command values. Anything else is refused.
var Commands = []string{CommandCompact, CommandReload}

// ValidCommand reports whether c is one of Commands.
func ValidCommand(c string) bool {
	for _, v := range Commands {
		if v == c {
			return true
		}
	}
	return false
}

// ValidRole reports whether id is one of Roles.
func ValidRole(id string) bool {
	for _, r := range Roles {
		if r == id {
			return true
		}
	}
	return false
}

// Kind is a declared category for a staged note. The zero value keeps the
// legacy immediate path for untagged notes.
type Kind string

const (
	KindStatus   Kind = "status"
	KindReady    Kind = "ready"
	KindFailure  Kind = "failure"
	KindDecision Kind = "decision"
	KindQuestion Kind = "question"
	// KindBounce is a coordinator sending a READY branch back. It carries
	// the branch and a reason class (see cmd/commandem/announce_bounce.go).
	KindBounce Kind = "bounce"
)

// ValidKind reports whether a kind may be supplied explicitly.
func ValidKind(kind Kind) bool {
	switch kind {
	case KindStatus, KindReady, KindFailure, KindDecision, KindQuestion, KindBounce:
		return true
	default:
		return false
	}
}

// ResolveKind identifies a well-formed READY using the same parser as the
// reviewer. In particular, a READY cannot carry the batchable status kind.
func ResolveKind(kind Kind, message string) Kind {
	if strings.HasPrefix(strings.TrimSpace(message), "{") {
		if _, err := readyreport.Parse([]byte(message)); err == nil {
			return KindReady
		}
	}
	return kind
}

// Record is one staged operator note for one project.
type Record struct {
	ID string `json:"id"`
	// Project is the registered project name whose chat should receive the
	// note. Liveness is resolved by the APP at delivery time.
	Project string `json:"project"`
	// Message is the RAW operator note, without the "[operator]" marker: the
	// marker is applied by the delivering app so live-send and pendingDraft
	// are marked identically and the CLI stays a dumb stager.
	Message string `json:"message"`
	Kind    Kind   `json:"kind,omitempty"`
	// Draft tees the note into the project's pendingDraft when the project
	// has no live session (picked up next time its chat opens), instead of
	// dropping it. False = skip a non-live project.
	Draft     bool      `json:"draft,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	// AuthorPID is informational (which process staged it); not load-bearing.
	AuthorPID int `json:"author_pid,omitempty"`
	// To restricts delivery to the project's lanes running THIS agent
	// (claude, codex, ...), or one exact provider@UUID app lane.
	// Empty = every live lane of the project.
	To string `json:"to,omitempty"`
	// From names the sending agent. Its own lanes on the project are never
	// delivered to (an agent asking another agent must not receive its own
	// note), and the delivered note tells the recipient how to reply to it.
	From string `json:"from,omitempty"`
	// FromProject returns replies to the sender when targeting another project.
	FromProject string `json:"from_project,omitempty"`
	// FromName is the sender tab's permanent @name (without the @), stamped
	// by the CLI at stage time when the sender's tab has a binding. Additive
	// and display-only: delivery still keys on From, never on the name.
	FromName string `json:"from_name,omitempty"`
	// Role is the sender tab's declared role id (one of Roles), additive and
	// display-only like FromName: it rides the delivered header as
	// "[operator from @name as developer]" and never affects routing.
	Role string `json:"role,omitempty"`
	// FromOwner marks a note the HUMAN OWNER sent (additive, display-only,
	// omitted when false). It is set only by a sender the CLI could confirm
	// as a person at a terminal (or an explicit --as-owner from the app) and
	// is never combined with an agent sender (From) or a Role: a marker beside
	// an agent identity is refused at stage time. Delivered as the header
	// "[operator from the owner]". Absent = the old output, byte for byte.
	FromOwner bool `json:"from_owner,omitempty"`
	// Command, when set, makes this a provider command for one exact live lane
	// instead of a note: the app sends it bare (CommandCompact becomes a plain
	// "/compact", never the operator-note header). Additive; omitted when empty.
	// Only the values in Commands are valid.
	Command string `json:"command,omitempty"`
	// Reason and Force ride a reload command (additive, omitted when empty or
	// false): why the owner or an authorized lane reloaded the chat, and whether
	// a running turn may be interrupted.
	Reason string `json:"reason,omitempty"`
	Force  bool   `json:"force,omitempty"`
	// Account rides a switch-account command: the account the lane moves to
	// (additive, omitted when empty).
	Account string `json:"account,omitempty"`
	// Options are suggested replies, shown on the note so the recipient can
	// answer with one of them.
	Options []string `json:"options,omitempty"`
	// IdempotencyKey, when set, is forwarded by StageNamed (named-mailbox
	// path only; Mission m-9ed06925) so a caller that retries the SAME
	// logical send after an ambiguous or busy-lock failure cannot create a
	// second note for it. Empty means "no idempotency check", the
	// unchanged legacy behavior.
	IdempotencyKey string `json:"idempotency_key,omitempty"`
}

// Dir is the store directory: ~/Library/Application Support/commandem/announce/.
func Dir() string { return support.Path("announce") }

func recordPath(id string) string {
	d := Dir()
	if d == "" {
		return ""
	}
	return filepath.Join(d, sanitize(id)+".json")
}

// Write stages one record. AuthorPID/CreatedAt default to the caller/now when
// unset. The file is owner-only (0600), consistent with the rest of the
// support-dir state.
func Write(r Record) error {
	p := recordPath(r.ID)
	if p == "" {
		return errors.New("announce: could not resolve support dir")
	}
	if strings.TrimSpace(r.Project) == "" {
		return errors.New("announce: record needs a project")
	}
	if r.AuthorPID == 0 {
		r.AuthorPID = os.Getpid()
	}
	if r.CreatedAt.IsZero() {
		r.CreatedAt = time.Now().UTC()
	}
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteAtomic(p, data, 0o600)
}

// Remove archives (reason "routed") and then unlinks a record by id. Missing
// is not an error. If the archive append fails the record stays staged and the
// named failure is written to stderr; use RemoveArchived to receive the error.
func Remove(id string) {
	if err := RemoveArchived(id, ArchiveRouted); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
	}
}

// List returns every staged record, OLDEST first (delivery order). A file
// that fails to decode is quarantined aside (store.QuarantineCorrupt) and
// skipped, never returned as empty-then-overwritten and never left to
// re-poison the next listing.
func List() ([]Record, error) {
	d := Dir()
	if d == "" {
		return nil, errors.New("announce: could not resolve support dir")
	}
	des, err := os.ReadDir(d)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var out []Record
	for _, de := range des {
		if de.IsDir() || filepath.Ext(de.Name()) != ".json" {
			continue
		}
		p := filepath.Join(d, de.Name())
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var r Record
		if json.Unmarshal(b, &r) != nil || r.ID == "" {
			// Corrupt/incomplete: quarantine so it can't block delivery of the
			// rest AND is recoverable, rather than a silent drop.
			_, _ = store.QuarantineCorrupt(p)
			continue
		}
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}

// sanitize maps an id to a filename-safe slug (defensive; ids are alnum +
// dash in practice).
func sanitize(id string) string {
	var b strings.Builder
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	s := b.String()
	if s == "" {
		return "x"
	}
	return s
}
