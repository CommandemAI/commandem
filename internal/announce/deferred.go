package announce

// Deferred notes are the "start when the allowance frees up" extension of
// the named mailbox (Mission m-62902978): `announce --to @name --when
// <agent>-available` queues a note that is NEVER delivered until an
// observed usage check (gate.go's EvaluateGate, fed by the real readers
// `commandem usage` already trusts) says the target agent's own
// subscription allowance has freed back up -- never only the provider's
// reported reset time, because an early/promotional reset can land before
// it.
//
// A deferred note lives in its OWN directory (announce_deferred/), entirely
// separate from the live named mailbox (announce_named/) the app's
// NamedAnnounceWatch drains: it carries no risk of an app watcher ever
// seeing it, confirming the "NOT in the live named mailbox" requirement by
// construction, the same way StageNamed itself is invisible to the legacy
// provider-broadcast stage. `ReleaseDeferred` is the only path a deferred
// note ever takes into the live mailbox, and it does so by calling the SAME
// StageNamed the plain `--to @name` (no --when) path uses -- so a released
// note is byte-structurally indistinguishable from one staged directly,
// and the app's existing drain needs no change at all.
import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/support"
)

const (
	// DeferredSchemaVersion is additive-only, mirroring every other store
	// in this package.
	DeferredSchemaVersion = 1
	// DeferredTTL is deliberately longer than NamedTTL (7 days): a deferred
	// note is explicitly waiting on a weekly (or longer) allowance window,
	// so it needs more runway than an ordinary "the tab might come online"
	// hold.
	DeferredTTL             = 14 * 24 * time.Hour
	MaxDeferredMessageBytes = MaxNamedMessageBytes
	MaxDeferredRecordBytes  = 16 * 1024
	MaxDeferredStored       = 256
	MaxDeferredRecords      = 512
)

// DeferredOutcome is the closed lifecycle of one deferred note: held
// (pending) until the gate passes, then exactly one terminal state.
type DeferredOutcome string

const (
	DeferredPending  DeferredOutcome = "pending"
	DeferredReleased DeferredOutcome = "released"
	DeferredExpired  DeferredOutcome = "expired"
)

func (o DeferredOutcome) valid() bool {
	switch o {
	case DeferredPending, DeferredReleased, DeferredExpired, DeferredCancelled:
		return true
	default:
		return false
	}
}

// DeferredRecord is one named note held until its target agent's own
// subscription allowance frees back up. It carries the SAME addressing/body
// fields as NamedRecord (so ReleaseDeferred can hand it to StageNamed
// byte-for-byte) plus the gate it is waiting on. A terminal record
// (released/expired) clears its body, mirroring NamedRecord's own
// terminal-state contract -- so `announce --history` never has to retain a
// deferred note's message text past its resolution.
type DeferredRecord struct {
	CancelSource  string             `json:"cancel_source,omitempty"`
	AutoResume    *AutoResumeBinding `json:"auto_resume,omitempty"`
	SchemaVersion int                `json:"schema_version"`
	ID            string             `json:"id"`
	Name          string             `json:"name"`
	Project       string             `json:"project"`
	PreferenceKey string             `json:"preference_key"`
	Message       string             `json:"message,omitempty"`
	Kind          Kind               `json:"kind,omitempty"`
	From          string             `json:"from,omitempty"`
	FromProject   string             `json:"from_project,omitempty"`
	FromName      string             `json:"from_name,omitempty"`
	Role          string             `json:"role,omitempty"`
	FromOwner     bool               `json:"from_owner,omitempty"`
	Options       []string           `json:"options,omitempty"`
	Agent         string             `json:"agent"`
	Account       string             `json:"account,omitempty"`
	Threshold     float64            `json:"threshold"`
	CreatedAt     time.Time          `json:"created_at"`
	ExpiresAt     time.Time          `json:"expires_at"`
	Outcome       DeferredOutcome    `json:"outcome"`
	ResolvedAt    *time.Time         `json:"resolved_at,omitempty"`
	ReleaseReason string             `json:"release_reason,omitempty"`
}

// DeferredDir is the deferred store directory, separate from both the
// legacy announce/ staging dir and the live announce_named/ mailbox.
func DeferredDir() string { return support.Path("announce_deferred") }

// ValidateDeferredRecord mirrors ValidateNamedRecord's shape exactly, for
// the same reasons: a bounded identity/expiry contract, and a terminal
// record that has cleared its body.
func ValidateDeferredRecord(d DeferredRecord) error {
	if !validDeferredSchema(d) || !validBoundedToken(d.ID, maxReceiptIDBytes) || !ValidName(d.Name) ||
		!validPreferenceKey(d.Project, d.PreferenceKey) || d.CreatedAt.IsZero() || !d.ExpiresAt.Equal(d.CreatedAt.Add(DeferredTTL)) {
		return errors.New("announce: invalid deferred note identity or expiry")
	}
	if !ValidGateAgent(d.Agent) {
		return errors.New("announce: invalid deferred gate agent")
	}
	if d.Threshold <= 0 || d.Threshold > 100 {
		return errors.New("announce: invalid deferred gate threshold")
	}
	if d.From != "" && !validReceiptLane(d.From) {
		return errors.New("announce: invalid deferred note sender")
	}
	if d.FromProject != "" && !validProject(d.FromProject) {
		return errors.New("announce: invalid deferred note sender project")
	}
	if d.FromName != "" && !ValidName(d.FromName) {
		return errors.New("announce: invalid deferred note sender name")
	}
	if d.Role != "" && !ValidRole(d.Role) {
		return errors.New("announce: invalid deferred note sender role")
	}
	if d.FromOwner && (d.From != "" || d.Role != "") {
		return errors.New("announce: owner note cannot also name an agent sender or role")
	}
	switch d.Outcome {
	case DeferredPending:
		if strings.TrimSpace(d.Message) == "" || len(d.Message) > MaxDeferredMessageBytes || !utf8.ValidString(d.Message) ||
			d.ResolvedAt != nil || d.ReleaseReason != "" || len(d.Options) > 16 {
			return errors.New("announce: invalid pending deferred note")
		}
		for _, option := range d.Options {
			if strings.TrimSpace(option) == "" || len(option) > 1024 || !utf8.ValidString(option) {
				return errors.New("announce: invalid deferred note reply option")
			}
		}
	case DeferredReleased, DeferredExpired, DeferredCancelled:
		if d.Outcome == DeferredCancelled && d.AutoResume == nil {
			return errors.New("announce: cancelled outcome requires an automatic resume")
		}
		if d.Message != "" || len(d.Options) != 0 || d.ResolvedAt == nil || d.ResolvedAt.IsZero() ||
			d.ResolvedAt.Before(d.CreatedAt) || strings.TrimSpace(d.ReleaseReason) == "" {
			return errors.New("announce: terminal deferred note must clear body and record resolution")
		}
	default:
		return errors.New("announce: invalid deferred note outcome")
	}
	return nil
}

// StageDeferred validates + writes a new pending deferred note. It mirrors
// StageNamed's locking/capacity/dup-id checks exactly, over its OWN
// directory and lock file, so a `--when` note never touches the live named
// mailbox until ReleaseDeferred decides it is ready.
func StageDeferred(name string, r Record, agent, account string, threshold float64, now time.Time) (DeferredRecord, error) {
	trace := newMailboxLockTrace()
	defer trace.flush()
	b, err := LookupName(name)
	if err != nil {
		return DeferredRecord{}, err
	}
	if now.IsZero() {
		return DeferredRecord{}, errors.New("announce: deferred note needs a creation time")
	}
	if (r.Project != "" && r.Project != b.Project) || (r.To != "" && r.To != "@"+name) || r.Draft {
		return DeferredRecord{}, errors.New("announce: deferred destination conflicts with project, recipient, or draft")
	}
	if !ValidGateAgent(agent) {
		return DeferredRecord{}, fmt.Errorf("announce: --when must be one of: %s", strings.Join(gateAvailableChoices(), ", "))
	}
	if threshold <= 0 || threshold > 100 {
		return DeferredRecord{}, errors.New("announce: --threshold must be between 0 and 100")
	}
	now = now.UTC()
	d := DeferredRecord{
		SchemaVersion: DeferredSchemaVersion, ID: r.ID, Name: b.Name, Project: b.Project,
		PreferenceKey: b.PreferenceKey, Message: r.Message, Kind: r.Kind, From: r.From, FromProject: r.FromProject, FromName: r.FromName, Role: r.Role, FromOwner: r.FromOwner,
		Options: r.Options, Agent: agent, Account: strings.TrimSpace(account), Threshold: threshold,
		CreatedAt: now, ExpiresAt: now.Add(DeferredTTL), Outcome: DeferredPending,
	}
	if err := ValidateDeferredRecord(d); err != nil {
		return DeferredRecord{}, err
	}
	data, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return DeferredRecord{}, err
	}
	if len(data) > MaxDeferredRecordBytes {
		return DeferredRecord{}, errors.New("announce: deferred note exceeds record size limit")
	}
	dir := DeferredDir()
	if dir == "" {
		return DeferredRecord{}, errors.New("announce: support directory unavailable")
	}
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return DeferredRecord{}, err
	}
	info, err := os.Lstat(dir)
	if err != nil || !namedDirectorySafe(info) {
		return DeferredRecord{}, errors.New("announce: deferred mailbox is not a private owned directory")
	}
	release, err := namedLockScoped(filepath.Join(dir, ".mailbox.lck"), mailboxLockScope{mailboxLockStoreDeferred, mailboxLockStageDeferred}, trace)
	if err != nil {
		return DeferredRecord{}, err
	}
	defer release()
	records, err := listDeferred(dir)
	if err != nil {
		return DeferredRecord{}, err
	}
	stored := 0
	for _, old := range records {
		if old.ID == d.ID {
			return DeferredRecord{}, errors.New("announce: deferred note id already exists")
		}
		if old.Outcome == DeferredPending && now.Before(old.ExpiresAt) {
			stored++
		}
	}
	if len(records) >= MaxDeferredRecords || stored >= MaxDeferredStored {
		return DeferredRecord{}, errors.New("announce: deferred mailbox capacity reached")
	}
	if err := namedWriteAtomic(filepath.Join(dir, d.ID+".json"), data); err != nil {
		return DeferredRecord{}, err
	}
	return d, nil
}

// ListDeferred is a bounded, read-only inspection; missing state is an
// empty list.
func ListDeferred() ([]DeferredRecord, error) {
	return listDeferred(support.InspectionPath("announce_deferred"))
}

func listDeferred(dir string) ([]DeferredRecord, error) {
	if dir == "" {
		return nil, errors.New("announce: support directory unavailable")
	}
	before, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return []DeferredRecord{}, nil
	}
	if err != nil || !namedDirectorySafe(before) {
		return nil, errors.New("announce: deferred mailbox is not a directory")
	}
	flags, supported := namedReadFlags()
	if !supported {
		return nil, errors.New("announce: nofollow mailbox reads unsupported on this platform")
	}
	directory, err := os.OpenFile(dir, flags, 0)
	if err != nil {
		return nil, err
	}
	defer directory.Close()
	opened, err := directory.Stat()
	if err != nil || !namedDirectorySafe(opened) || !os.SameFile(before, opened) {
		return nil, errors.New("announce: deferred mailbox changed before inspection")
	}
	entries, err := directory.ReadDir(MaxDeferredRecords + 4)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if len(entries) > MaxDeferredRecords+2 {
		return nil, errors.New("announce: deferred mailbox entry limit exceeded")
	}
	out := make([]DeferredRecord, 0)
	for _, entry := range entries {
		if entry.Name() == ".mailbox.lck" || strings.HasPrefix(entry.Name(), ".announce-") {
			continue
		}
		if filepath.Ext(entry.Name()) != ".json" {
			return nil, errors.New("announce: unexpected deferred mailbox entry")
		}
		data, err := namedReadBounded(filepath.Join(dir, entry.Name()), MaxDeferredRecordBytes)
		if err != nil {
			return nil, err
		}
		var d DeferredRecord
		if json.Unmarshal(data, &d) != nil || ValidateDeferredRecord(d) != nil || entry.Name() != d.ID+".json" {
			return nil, errors.New("announce: invalid deferred mailbox record")
		}
		out = append(out, d)
		if len(out) > MaxDeferredRecords {
			return nil, errors.New("announce: deferred mailbox record limit exceeded")
		}
	}
	after, err := os.Lstat(dir)
	if err != nil || !namedDirectorySafe(after) || !os.SameFile(opened, after) {
		return nil, errors.New("announce: deferred mailbox changed during inspection")
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID < out[j].ID
		}
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out, nil
}

// DeferredStatus is a read-only, CONTENT-FREE projection of one deferred
// note's current gate state -- what `announce --history`/`name ls` and
// `release-deferred`'s own report render. It deliberately carries no
// Message/Options field: history must never leak a held note's body.
type DeferredStatus struct {
	CancelSource string          `json:"cancel_source,omitempty"`
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	Project      string          `json:"project"`
	Agent        string          `json:"agent"`
	Account      string          `json:"account,omitempty"`
	Threshold    float64         `json:"threshold"`
	Outcome      DeferredOutcome `json:"outcome"`
	Ready        bool            `json:"ready"`
	Reason       string          `json:"reason"`
	CreatedAt    time.Time       `json:"created_at"`
	ExpiresAt    time.Time       `json:"expires_at"`
	ResolvedAt   *time.Time      `json:"resolved_at,omitempty"`
}

// DeferredStatuses evaluates every deferred record's CURRENT gate state via
// reader. It is READ-ONLY: it never mutates a record, never releases
// anything, and never calls reader for an already-terminal record (whose
// reason is already settled) -- a view must never spend or risk a usage
// probe just to be looked at. A pending record past its own ExpiresAt is
// shown expired immediately (the same "offline expired note is shown
// expired immediately" contract NamedReceipts already uses for the live
// mailbox); its body is cleared on disk only when ReleaseDeferred next runs.
func DeferredStatuses(ctx context.Context, reader GateReader, now time.Time) ([]DeferredStatus, error) {
	records, err := ListDeferred()
	if err != nil {
		return nil, err
	}
	now = now.UTC()
	out := make([]DeferredStatus, 0, len(records))
	for _, d := range records {
		s := DeferredStatus{
			ID: d.ID, Name: d.Name, Project: d.Project, Agent: d.Agent, Account: d.Account,
			Threshold: d.Threshold, Outcome: d.Outcome, CreatedAt: d.CreatedAt, ExpiresAt: d.ExpiresAt, ResolvedAt: d.ResolvedAt, CancelSource: d.CancelSource,
		}
		switch d.Outcome {
		case DeferredPending:
			if !now.Before(d.ExpiresAt) {
				s.Outcome, s.Reason = DeferredExpired, "deferred delivery window expired"
				break
			}
			if d.AutoResume != nil {
				s.Reason = "automatic resume waits for its bound tab and post-reset usage"
				break
			}
			if reader == nil {
				s.Reason = fmt.Sprintf("%s usage unknown (no reader configured)", d.Agent)
				break
			}
			obs, readErr := reader(ctx, d.Agent, d.Account)
			s.Ready, s.Reason = EvaluateGate(obs, readErr, d.Threshold, now, GateMaxSignalAge)
		default:
			s.Reason = d.ReleaseReason
		}
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}

// DeferredReleaseResult is one deferred note's outcome from one
// ReleaseDeferred pass. Outcome is empty when the note is still held.
type DeferredReleaseResult struct {
	ID      string          `json:"id"`
	Name    string          `json:"name"`
	Project string          `json:"project"`
	Outcome DeferredOutcome `json:"outcome,omitempty"`
	Reason  string          `json:"reason"`
}

// DeferredReleaseReport summarizes one ReleaseDeferred pass.
type DeferredReleaseReport struct {
	SchemaVersion int                     `json:"schema_version"`
	Checked       int                     `json:"checked"`
	Released      int                     `json:"released"`
	Expired       int                     `json:"expired"`
	StillPending  int                     `json:"still_pending"`
	Failed        int                     `json:"failed"`
	Results       []DeferredReleaseResult `json:"results"`
}

// ReleaseDeferred evaluates every PENDING deferred note with reader and
// moves each ready one into the live named mailbox via StageNamed -- a
// plain NamedRecord, indistinguishable from one created directly by
// `announce --to @name` without --when. A note past its hold window is
// marked expired instead, without ever having been delivered.
//
// The whole pass holds the deferred store's own lock (the same namedLock
// helper + bounded retry StageDeferred/StageNamed already use, scoped to
// announce_deferred/'s own .mailbox.lck), so two `release-deferred`
// invocations can never race each other. That serialization is also what
// makes the idempotency claim provable: re-running after a crash between
// the named-mailbox insert succeeding and this record's own terminal write
// finding the SAME id already present in ListNamed() and finishing the
// terminal write without inserting a second time -- never a duplicate, and
// never erroring on its own prior success.
func ReleaseDeferred(ctx context.Context, reader GateReader, now time.Time) (DeferredReleaseReport, error) {
	return releaseDeferredWithTrace(ctx, reader, now, newMailboxLockTrace())
}

func releaseDeferredWithTrace(ctx context.Context, reader GateReader, now time.Time, trace *mailboxLockTrace) (DeferredReleaseReport, error) {
	defer trace.flush()
	report := DeferredReleaseReport{SchemaVersion: DeferredSchemaVersion}
	dir := DeferredDir()
	if dir == "" {
		return report, errors.New("announce: support directory unavailable")
	}
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return report, err
	}
	release, err := namedLockScoped(filepath.Join(dir, ".mailbox.lck"), mailboxLockScope{mailboxLockStoreDeferred, mailboxLockReleaseDeferred}, trace)
	if err != nil {
		return report, err
	}
	defer release()
	records, err := listDeferred(dir)
	if err != nil {
		return report, err
	}
	existingNamed, err := ListNamed()
	if err != nil {
		return report, err
	}
	existingIDs := make(map[string]bool, len(existingNamed))
	for _, n := range existingNamed {
		existingIDs[n.ID] = true
	}
	now = now.UTC()
	for _, d := range records {
		// Nonexpired automatic resumes require their exact native admission gate.
		// Expired ones may use this ordinary body-clearing expiry path, without
		// ever reaching a usage reader or the manual release branch.
		if d.Outcome != DeferredPending || (d.AutoResume != nil && now.Before(d.ExpiresAt)) {
			continue
		}
		report.Checked++
		if !now.Before(d.ExpiresAt) {
			if err := finalizeDeferred(dir, d, DeferredExpired, "deferred delivery window expired", now); err != nil {
				report.Failed++
				report.Results = append(report.Results, DeferredReleaseResult{ID: d.ID, Name: d.Name, Project: d.Project, Reason: fmt.Sprintf("could not finalize expiry: %v", err)})
				continue
			}
			report.Expired++
			report.Results = append(report.Results, DeferredReleaseResult{ID: d.ID, Name: d.Name, Project: d.Project, Outcome: DeferredExpired, Reason: "deferred delivery window expired"})
			continue
		}
		var obs GateObservation
		var readErr error
		if reader != nil {
			obs, readErr = reader(ctx, d.Agent, d.Account)
		} else {
			readErr = errors.New("no reader configured")
		}
		ready, reason := EvaluateGate(obs, readErr, d.Threshold, now, GateMaxSignalAge)
		if !ready {
			report.StillPending++
			report.Results = append(report.Results, DeferredReleaseResult{ID: d.ID, Name: d.Name, Project: d.Project, Reason: reason})
			continue
		}
		if !existingIDs[d.ID] {
			rec := Record{ID: d.ID, Project: d.Project, Message: d.Message, Kind: d.Kind, From: d.From, FromProject: d.FromProject, FromName: d.FromName, Role: d.Role, FromOwner: d.FromOwner, Options: d.Options}
			if _, err := stageNamedWithTrace(d.Name, rec, now, trace); err != nil {
				report.Failed++
				report.Results = append(report.Results, DeferredReleaseResult{ID: d.ID, Name: d.Name, Project: d.Project, Reason: fmt.Sprintf("release failed: %v", err)})
				continue
			}
			existingIDs[d.ID] = true
		}
		if err := finalizeDeferred(dir, d, DeferredReleased, reason, now); err != nil {
			report.Failed++
			report.Results = append(report.Results, DeferredReleaseResult{ID: d.ID, Name: d.Name, Project: d.Project, Reason: fmt.Sprintf("released into the named mailbox but could not finalize: %v", err)})
			continue
		}
		report.Released++
		report.Results = append(report.Results, DeferredReleaseResult{ID: d.ID, Name: d.Name, Project: d.Project, Outcome: DeferredReleased, Reason: reason})
	}
	return report, nil
}

// finalizeDeferred transitions one pending deferred record to a terminal
// outcome IN PLACE (same file, same id), clearing its body like
// NamedRecord's own terminal states.
func finalizeDeferred(dir string, d DeferredRecord, outcome DeferredOutcome, reason string, resolvedAt time.Time) error {
	resolved := resolvedAt.UTC()
	updated := d
	updated.Outcome, updated.Message, updated.Options = outcome, "", nil
	updated.ResolvedAt, updated.ReleaseReason = &resolved, reason
	if err := ValidateDeferredRecord(updated); err != nil {
		return err
	}
	data, err := json.MarshalIndent(updated, "", "  ")
	if err != nil {
		return err
	}
	if len(data) > MaxDeferredRecordBytes {
		return errors.New("announce: deferred note exceeds record size limit")
	}
	return namedWriteAtomic(filepath.Join(dir, d.ID+".json"), data)
}

func gateAvailableChoices() []string {
	choices := make([]string, len(GateAgents))
	for i, a := range GateAgents {
		choices[i] = a + "-available"
	}
	return choices
}
