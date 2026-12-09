package announce

// Auto resumes use schema 2 intentionally: an older named watcher must reject
// the record instead of dispatching it without the bound-session usage gate.
// Manual deferred/named records and the name registry retain schema 1.
import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/continuation"
)

const AutoResumeSchemaVersion = 2
const DeferredCancelled DeferredOutcome = "cancelled"
const OutcomeCancelled Outcome = "cancelled"
const ReasonAutoResumeCancelled ReceiptReason = "auto_resume_cancelled"

var errAutoResumeNotFound = errors.New("announce: automatic resume not found")

var autoAccountPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,47}$`)

// AutoResumeBinding is content-free evidence captured from one rejected turn.
// OwnerAddress is the exact in-memory chat address, not a provider session ID.
// Callers must establish that the rejection was observed in this live tab.
type AutoResumeBinding struct {
	Episode      string    `json:"episode"`
	OwnerAddress string    `json:"owner_address"`
	SessionID    string    `json:"session_id"`
	Agent        string    `json:"agent"`
	Account      string    `json:"account"`
	RejectedAt   time.Time `json:"rejected_at"`
	ResetAt      time.Time `json:"reset_at"`
}

type AutoResumeSpec struct {
	Project       string            `json:"project"`
	PreferenceKey string            `json:"preference_key"`
	Binding       AutoResumeBinding `json:"binding"`
}

type AutoResumeCheck struct {
	Outcome string `json:"outcome,omitempty"`
	ID      string `json:"id"`
	Ready   bool   `json:"ready"`
	Reason  string `json:"reason"`
	// ObservedAt is when the usage reading behind the verdict was taken, so a
	// log line can say how fresh the evidence was. Additive; omitted when no
	// reading was consulted.
	ObservedAt time.Time `json:"observed_at,omitempty"`
}

// autoResumeBackgroundAgentsNote tells the resumed turn what the limit did to
// work it had running. Sub-agents and background commands die with the parent's
// limit and never report back, so waiting on them would stall the resume. The
// app cannot restart them itself; the parent can, from what they left behind.
const autoResumeBackgroundAgentsNote = "This conversation was paused by a usage limit, and the limit has now reset. " +
	"Any background agents, sub-agents or background commands you started before the pause were terminated at the limit and will not report back. " +
	"Do not wait for them. First list what was in flight and check what each one left behind (commits, files, workbench state, task output). " +
	"Then re-launch only the unfinished work from that saved progress and continue the task. " +
	"If you were waiting on a decision from me, say what you need instead of guessing."

func autoResumeContext() error {
	if os.Getenv("COMMANDEM_AGENT_RUN") == "1" || os.Getenv("COMMANDEM_PLUGIN") == "1" {
		return errors.New("announce: automatic resume is refused in unattended or plugin contexts")
	}
	return nil
}

func normalizeAutoAccount(account string) string {
	account = strings.TrimSpace(account)
	if account == "" || strings.EqualFold(account, "default") {
		return "default"
	}
	return account
}

func normalizeAutoSpec(s AutoResumeSpec) AutoResumeSpec {
	s.Binding.Account = normalizeAutoAccount(s.Binding.Account)
	s.Binding.RejectedAt = s.Binding.RejectedAt.UTC()
	s.Binding.ResetAt = s.Binding.ResetAt.UTC()
	return s
}

func validateAutoBinding(a *AutoResumeBinding) error {
	if a == nil || !validBoundedToken(a.Episode, maxReceiptIDBytes) ||
		!validBoundedToken(a.SessionID, maxReceiptIDBytes) || !ValidGateAgent(a.Agent) ||
		!ValidLaneAddress(a.OwnerAddress) || !strings.HasPrefix(a.OwnerAddress, a.Agent+"@") ||
		!autoAccountPattern.MatchString(a.Account) || a.Account != normalizeAutoAccount(a.Account) ||
		a.RejectedAt.IsZero() || a.ResetAt.IsZero() || a.ResetAt.Before(a.RejectedAt) {
		return errors.New("announce: invalid automatic resume binding")
	}
	return nil
}

func validDeferredSchema(d DeferredRecord) bool {
	if d.SchemaVersion == DeferredSchemaVersion {
		return d.AutoResume == nil
	}
	return d.SchemaVersion == AutoResumeSchemaVersion && validateAutoBinding(d.AutoResume) == nil &&
		d.Agent == d.AutoResume.Agent && d.Account == d.AutoResume.Account && d.Threshold == DefaultGateThreshold &&
		!d.AutoResume.RejectedAt.After(d.CreatedAt.Add(GateClockSkew)) && d.AutoResume.ResetAt.Before(d.ExpiresAt)
}

func validNamedSchema(n NamedRecord) bool {
	if n.SchemaVersion == NamedSchemaVersion {
		return n.AutoResume == nil
	}
	return n.SchemaVersion == AutoResumeSchemaVersion && validateAutoBinding(n.AutoResume) == nil
}

func validateAutoSpec(s AutoResumeSpec) error {
	if !validPreferenceKey(s.Project, s.PreferenceKey) {
		return errors.New("announce: invalid automatic resume tab")
	}
	return validateAutoBinding(&s.Binding)
}

func sameAutoBinding(a, b *AutoResumeBinding) bool {
	return a != nil && b != nil && a.Episode == b.Episode && a.OwnerAddress == b.OwnerAddress &&
		a.SessionID == b.SessionID && a.Agent == b.Agent && a.Account == b.Account &&
		a.RejectedAt.Equal(b.RejectedAt) && a.ResetAt.Equal(b.ResetAt)
}

func matchAutoSpec(d DeferredRecord, s AutoResumeSpec) bool {
	return d.Project == s.Project && SameLaneKey(d.PreferenceKey, s.PreferenceKey) && sameAutoBinding(d.AutoResume, &s.Binding)
}

func autoHash(parts ...string) string {
	h := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(h[:])[:40]
}

// AutoResumeID is known before staging, so a lost stage response can still
// be cancelled or reconciled. Episodes must be globally unique. Reusing an
// episode for a different tab is a metadata conflict, never a second intent.
// Wire algorithm: "auto-" + first 32 lowercase hex chars of SHA256(episode UTF8).
func AutoResumeID(spec AutoResumeSpec) string {
	sum := sha256.Sum256([]byte(spec.Binding.Episode))
	return "auto-" + hex.EncodeToString(sum[:16])
}

func ensureAutoName(s AutoResumeSpec, now time.Time, trace *mailboxLockTrace) (NameBinding, error) {
	bindings, err := ListNames()
	if err != nil {
		return NameBinding{}, err
	}
	for _, b := range bindings {
		if b.Project == s.Project && SameLaneKey(b.PreferenceKey, s.PreferenceKey) {
			return b, nil
		}
	}
	return setNameWithTrace(NameBinding{Name: "auto-" + autoHash(s.Project, s.PreferenceKey), Project: s.Project, PreferenceKey: s.PreferenceKey, CreatedAt: now}, trace, false)
}

// autoMailboxLock shares the existing nofollow, private-directory contract.
// When both locks are needed, the only order is deferred then named.
func autoMailboxLock(dir string) (func(), error) {
	trace := newMailboxLockTrace()
	release, err := autoMailboxLockScoped(dir, mailboxLockScope{}, trace)
	if err != nil {
		trace.flush()
		return nil, err
	}
	return func() { release(); trace.flush() }, nil
}

func autoMailboxLockScoped(dir string, scope mailboxLockScope, trace *mailboxLockTrace) (func(), error) {
	if dir == "" {
		return nil, errors.New("announce: support directory unavailable")
	}
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	info, err := os.Lstat(dir)
	if err != nil || !namedDirectorySafe(info) {
		return nil, errors.New("announce: automatic resume store is not a private owned directory")
	}
	return namedLockScoped(filepath.Join(dir, ".mailbox.lck"), scope, trace)
}

func writeAutoJSON(dir, id string, value any, limit int) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	if len(data) > limit {
		return errors.New("announce: automatic resume record exceeds size limit")
	}
	return namedWriteAtomic(filepath.Join(dir, id+".json"), data)
}

// StageAutoResume persists one continuation for the tab. It never replaces an
// active different episode, including a released note still waiting to send.
// Repeated episodes return their original record even after resolution.
// No raw user goal is accepted or persisted; only the bounded assistant tail
// selects the existing continuation template.
func StageAutoResume(spec AutoResumeSpec, lastAssistant string, now time.Time) (DeferredRecord, error) {
	trace := newMailboxLockTrace()
	defer trace.flush()
	if err := autoResumeContext(); err != nil {
		return DeferredRecord{}, err
	}
	spec = normalizeAutoSpec(spec)
	if err := validateAutoSpec(spec); err != nil {
		return DeferredRecord{}, err
	}
	now = now.UTC()
	if now.IsZero() || spec.Binding.RejectedAt.After(now.Add(GateClockSkew)) || !spec.Binding.ResetAt.Before(now.Add(DeferredTTL)) {
		return DeferredRecord{}, errors.New("announce: automatic resume rejection/reset is outside its delivery window")
	}
	unlock, err := autoMailboxLockScoped(DeferredDir(), mailboxLockScope{mailboxLockStoreDeferred, mailboxLockStageAutoResume}, trace)
	if err != nil {
		return DeferredRecord{}, err
	}
	defer unlock()
	records, err := listDeferred(DeferredDir())
	if err != nil {
		return DeferredRecord{}, err
	}
	// Named reads/writes use the second lock; the native claim must use it too.
	namedUnlock, err := autoMailboxLockScoped(NamedDir(), mailboxLockScope{mailboxLockStoreNamed, mailboxLockStageAutoResume}, trace)
	if err != nil {
		return DeferredRecord{}, err
	}
	defer namedUnlock()
	named, err := listNamed(NamedDir())
	if err != nil {
		return DeferredRecord{}, err
	}
	namedIDs := map[string]NamedRecord{}
	deferredIDs := map[string]DeferredRecord{}
	for _, d := range records {
		deferredIDs[d.ID] = d
	}
	for _, n := range named {
		namedIDs[n.ID] = n
	}
	// The named insert/claim may have committed before a crash interrupted
	// the deferred terminal write. Reconcile only the exact captured intent,
	// under BOTH locks, before deciding whether this tab still has active work.
	for i, d := range records {
		if d.AutoResume == nil || d.Outcome != DeferredPending || d.Project != spec.Project || !SameLaneKey(d.PreferenceKey, spec.PreferenceKey) {
			continue
		}
		n, found := namedIDs[d.ID]
		if !found {
			continue
		}
		if n.Name != d.Name || n.Project != d.Project || !SameLaneKey(n.PreferenceKey, d.PreferenceKey) || !sameAutoBinding(n.AutoResume, d.AutoResume) {
			return DeferredRecord{}, errors.New("announce: automatic resume named binding conflict")
		}
		outcome := DeferredReleased
		reason := ""
		switch n.Outcome {
		case OutcomeUncertain:
			reason = "automatic resume named claim is uncertain; prior episode will not replay"
		case OutcomeDelivered:
			reason = "automatic resume named delivery already accepted"
		case OutcomeExpired:
			reason = "automatic resume named delivery window already expired"
		case OutcomeCancelled:
			outcome = DeferredCancelled
			reason = "automatic resume named delivery already cancelled"
		}
		if reason == "" {
			continue
		}
		if err := finalizeDeferred(DeferredDir(), d, outcome, reason, now); err != nil {
			return DeferredRecord{}, err
		}
		resolved := now
		d.Outcome, d.Message, d.Options = outcome, "", nil
		d.ResolvedAt, d.ReleaseReason = &resolved, reason
		records[i], deferredIDs[d.ID] = d, d
	}
	stored := 0
	for _, d := range records {
		if d.Outcome == DeferredPending && now.Before(d.ExpiresAt) {
			stored++
		}
		if d.AutoResume == nil || d.Project != spec.Project || !SameLaneKey(d.PreferenceKey, spec.PreferenceKey) {
			continue
		}
		if d.AutoResume.Episode == spec.Binding.Episode {
			if !matchAutoSpec(d, spec) {
				return DeferredRecord{}, errors.New("announce: automatic resume episode conflicts with its original binding")
			}
			return d, nil
		}
		n, found := namedIDs[d.ID]
		active := d.Outcome == DeferredPending && now.Before(d.ExpiresAt)
		active = active || (found && n.Outcome == OutcomeStored && now.Before(n.ExpiresAt) && now.Before(d.ExpiresAt))
		if active {
			return DeferredRecord{}, errors.New("announce: this tab already has a pending automatic resume")
		}
	}
	for _, n := range named {
		if n.AutoResume == nil || n.Project != spec.Project || !SameLaneKey(n.PreferenceKey, spec.PreferenceKey) || n.Outcome != OutcomeStored || !now.Before(n.ExpiresAt) {
			continue
		}
		old, found := deferredIDs[n.ID]
		if !found || now.Before(old.ExpiresAt) {
			return DeferredRecord{}, errors.New("announce: this tab already has a stored automatic resume")
		}
	}
	if len(records) >= MaxDeferredRecords || stored >= MaxDeferredStored {
		return DeferredRecord{}, errors.New("announce: deferred mailbox capacity reached")
	}
	binding, err := ensureAutoName(spec, now, trace)
	if err != nil {
		return DeferredRecord{}, err
	}
	_, prompt := continuation.Compose("", continuation.Tail(lastAssistant))
	prompt = prompt + "\n\n" + autoResumeBackgroundAgentsNote
	id := AutoResumeID(spec)
	for _, d := range records {
		if d.ID == id {
			return DeferredRecord{}, errors.New("announce: automatic resume id conflict")
		}
	}
	if _, found := namedIDs[id]; found {
		return DeferredRecord{}, errors.New("announce: automatic resume named id conflict")
	}
	d := DeferredRecord{SchemaVersion: AutoResumeSchemaVersion, ID: id, Name: binding.Name, Project: spec.Project, PreferenceKey: spec.PreferenceKey,
		Message: prompt, Agent: spec.Binding.Agent, Account: spec.Binding.Account, Threshold: DefaultGateThreshold,
		CreatedAt: now, ExpiresAt: now.Add(DeferredTTL), Outcome: DeferredPending, AutoResume: &spec.Binding}
	if err := ValidateDeferredRecord(d); err != nil {
		return DeferredRecord{}, err
	}
	if err := writeAutoJSON(DeferredDir(), id, d, MaxDeferredRecordBytes); err != nil {
		return DeferredRecord{}, err
	}
	return d, nil
}

func findAutoRecord(id string, spec AutoResumeSpec) (DeferredRecord, error) {
	if !validBoundedToken(id, maxReceiptIDBytes) {
		return DeferredRecord{}, errors.New("announce: invalid automatic resume id")
	}
	if err := validateAutoSpec(spec); err != nil {
		return DeferredRecord{}, err
	}
	if id != AutoResumeID(spec) {
		return DeferredRecord{}, errors.New("announce: automatic resume id does not match its episode")
	}
	records, err := ListDeferred()
	if err != nil {
		return DeferredRecord{}, err
	}
	for _, d := range records {
		if d.ID == id {
			if !matchAutoSpec(d, spec) {
				return DeferredRecord{}, errors.New("announce: automatic resume does not match the current tab/session")
			}
			return d, nil
		}
	}
	return DeferredRecord{}, errAutoResumeNotFound
}

// EvaluateAutoResumeGate is pure and deliberately stricter than manual gates.
// The reader MUST return profile-bound evidence, not a display-only cache.
func EvaluateAutoResumeGate(d DeferredRecord, obs GateObservation, readErr error, now time.Time) (bool, string) {
	if d.AutoResume == nil || ValidateDeferredRecord(d) != nil {
		return false, "automatic resume binding invalid"
	}
	if d.Outcome != DeferredPending && d.Outcome != DeferredReleased {
		return false, "automatic resume is already resolved"
	}
	if !now.Before(d.ExpiresAt) {
		return false, "automatic resume delivery window expired"
	}
	a := d.AutoResume
	if now.Before(a.ResetAt) {
		return false, "automatic resume waits for the reported reset"
	}
	if readErr != nil {
		return false, "automatic resume usage unreadable"
	}
	if obs.Agent != a.Agent || normalizeAutoAccount(obs.Account) != a.Account {
		return false, "automatic resume usage identity does not match its bound agent/account"
	}
	if obs.ObservedAt.Before(a.ResetAt) || obs.ObservedAt.Before(a.RejectedAt) {
		return false, "automatic resume needs a post-reset usage observation"
	}
	for _, w := range obs.Windows {
		if math.IsNaN(w.UsedPercent) || math.IsInf(w.UsedPercent, 0) || w.UsedPercent < 0 || w.UsedPercent > 100 {
			return false, "automatic resume usage contains an invalid percentage"
		}
	}
	return EvaluateGate(obs, nil, d.Threshold, now, GateMaxSignalAge)
}

func checkAutoRecord(ctx context.Context, d DeferredRecord, reader GateReader, now time.Time) AutoResumeCheck {
	check := AutoResumeCheck{ID: d.ID, Outcome: string(d.Outcome)}
	// Lifecycle is projected before reader/context checks so terminal cards can
	// clear even when a usage reader is unavailable or its request was cancelled.
	if d.Outcome != DeferredPending && d.Outcome != DeferredReleased {
		check.Reason = "automatic resume is already resolved"
		return check
	}
	if !now.Before(d.ExpiresAt) {
		check.Outcome = string(DeferredExpired)
		check.Reason = "automatic resume delivery window expired"
		return check
	}
	if ctx.Err() != nil {
		check.Reason = "automatic resume usage check cancelled"
		return check
	}
	if now.Before(d.AutoResume.ResetAt) {
		check.Reason = "automatic resume waits for the reported reset"
		return check
	}
	if reader == nil {
		check.Reason = "automatic resume usage reader unavailable"
		return check
	}
	obs, err := reader(ctx, d.Agent, d.Account)
	if ctx.Err() != nil {
		check.Reason = "automatic resume usage check cancelled"
		return check
	}
	check.ObservedAt = obs.ObservedAt
	check.Ready, check.Reason = EvaluateAutoResumeGate(d, obs, err, now)
	return check
}

// AutoResumeLookup identifies the resumed provider conversation and its exact
// tab. An earlier process's lane address is returned only as part of the
// durable binding. Lookup does not authorize delivery or return message text.
type AutoResumeLookup struct {
	Project       string `json:"project"`
	PreferenceKey string `json:"preference_key"`
	Agent         string `json:"agent"`
	Account       string `json:"account"`
	SessionID     string `json:"session_id"`
}

type AutoResumeIntent struct {
	ID      string         `json:"id"`
	Spec    AutoResumeSpec `json:"spec"`
	Outcome string         `json:"outcome"`
}

func LookupAutoResume(key AutoResumeLookup, now time.Time) (*AutoResumeIntent, error) {
	if err := autoResumeContext(); err != nil {
		return nil, err
	}
	key.Account = normalizeAutoAccount(key.Account)
	if !validPreferenceKey(key.Project, key.PreferenceKey) || !ValidGateAgent(key.Agent) ||
		!autoAccountPattern.MatchString(key.Account) || !validBoundedToken(key.SessionID, maxReceiptIDBytes) {
		return nil, errors.New("announce: invalid automatic resume lookup")
	}
	records, err := ListDeferred()
	if err != nil {
		return nil, err
	}
	var intent *AutoResumeIntent
	for _, d := range records {
		b := d.AutoResume
		if b == nil || d.Project != key.Project || !SameLaneKey(d.PreferenceKey, key.PreferenceKey) ||
			b.Agent != key.Agent || b.Account != key.Account || b.SessionID != key.SessionID ||
			(d.Outcome != DeferredPending && d.Outcome != DeferredReleased) || !now.Before(d.ExpiresAt) {
			continue
		}
		if intent != nil {
			return nil, errors.New("announce: multiple automatic resume intents match this tab")
		}
		intent = &AutoResumeIntent{ID: d.ID, Spec: AutoResumeSpec{Project: d.Project,
			PreferenceKey: d.PreferenceKey, Binding: *b}, Outcome: string(d.Outcome)}
	}
	if intent == nil {
		return nil, nil
	}
	// The two stores can briefly disagree after a claim or interrupted
	// release. Use the same reconciliation as the live gate without fetching
	// usage. A named claim or terminal result must never restore a send.
	check, err := CheckAutoResume(context.Background(), intent.ID, intent.Spec, nil, now)
	if err != nil {
		return nil, err
	}
	switch check.Outcome {
	case string(DeferredPending), string(OutcomeStored):
		intent.Outcome = check.Outcome
		return intent, nil
	default:
		return nil, nil
	}
}

// CheckAutoResume does no persistence or dispatch. A ready result is only an
// observation; ReleaseAutoResume rechecks, and native admission must recheck
// immediately before claiming or starting the exact bound session.
func CheckAutoResume(ctx context.Context, id string, spec AutoResumeSpec, reader GateReader, now time.Time) (AutoResumeCheck, error) {
	if err := autoResumeContext(); err != nil {
		return AutoResumeCheck{}, err
	}
	d, err := findAutoRecord(id, normalizeAutoSpec(spec))
	if err != nil {
		return AutoResumeCheck{}, err
	}
	named, err := ListNamed()
	if err != nil {
		return AutoResumeCheck{}, err
	}
	found := false
	for _, n := range named {
		if n.ID != id {
			continue
		}
		found = true
		if n.Name != d.Name || n.Project != d.Project || !SameLaneKey(n.PreferenceKey, d.PreferenceKey) || !sameAutoBinding(n.AutoResume, d.AutoResume) {
			return AutoResumeCheck{}, errors.New("announce: automatic resume named binding conflict")
		}
		if n.Outcome != OutcomeStored {
			return AutoResumeCheck{ID: id, Outcome: string(n.Outcome), Reason: "automatic resume is already claimed or resolved"}, nil
		}
		if !now.Before(n.ExpiresAt) {
			return AutoResumeCheck{ID: id, Outcome: string(OutcomeExpired), Reason: "automatic resume named delivery window expired"}, nil
		}
	}
	if !found && d.Outcome == DeferredReleased {
		return AutoResumeCheck{}, errors.New("announce: released automatic resume has no named record")
	}

	check := checkAutoRecord(ctx, d, reader, now.UTC())
	if found && (check.Outcome == string(DeferredPending) || check.Outcome == string(DeferredReleased)) {
		check.Outcome = string(OutcomeStored)
	}
	return check, nil
}

// ReleaseAutoResume rechecks one exact ID/spec, then uses the shared named
// insertion helper. It never starts a process or writes to a chat pipe.
func ReleaseAutoResume(ctx context.Context, id string, spec AutoResumeSpec, reader GateReader, now time.Time) (AutoResumeCheck, error) {
	trace := newMailboxLockTrace()
	defer trace.flush()
	if err := autoResumeContext(); err != nil {
		return AutoResumeCheck{}, err
	}
	unlock, err := autoMailboxLockScoped(DeferredDir(), mailboxLockScope{mailboxLockStoreDeferred, mailboxLockReleaseAutoResume}, trace)
	if err != nil {
		return AutoResumeCheck{}, err
	}
	defer unlock()
	d, err := findAutoRecord(id, normalizeAutoSpec(spec))
	if err != nil {
		return AutoResumeCheck{}, err
	}
	now = now.UTC()
	check, err := CheckAutoResume(ctx, id, spec, reader, now)
	if err != nil {
		return check, err
	}
	if !check.Ready {
		return check, nil
	}
	namedUnlock, err := autoMailboxLockScoped(NamedDir(), mailboxLockScope{mailboxLockStoreNamed, mailboxLockReleaseAutoResume}, trace)
	if err != nil {
		return check, err
	}
	defer namedUnlock()
	named, err := listNamed(NamedDir())
	if err != nil {
		return check, err
	}
	var existing *NamedRecord
	for i := range named {
		if named[i].ID == id {
			existing = &named[i]
			break
		}
	}
	if existing != nil {
		if existing.Name != d.Name || existing.Project != d.Project || !SameLaneKey(existing.PreferenceKey, d.PreferenceKey) || !sameAutoBinding(existing.AutoResume, d.AutoResume) {
			return check, errors.New("announce: automatic resume named binding conflict")
		}
		if existing.Outcome != OutcomeStored {
			return AutoResumeCheck{ID: id, Outcome: string(existing.Outcome), Reason: "automatic resume is already claimed or resolved"}, nil
		}
	} else {
		if d.Outcome != DeferredPending {
			return check, errors.New("announce: released automatic resume has no named record")
		}
		n := NamedRecord{SchemaVersion: AutoResumeSchemaVersion, ID: d.ID, Name: d.Name, Project: d.Project, PreferenceKey: d.PreferenceKey,
			Message: d.Message, CreatedAt: now, ExpiresAt: now.Add(NamedTTL), Outcome: OutcomeStored, AutoResume: d.AutoResume}
		// Caller holds the same named lock as StageNamed and native claim/cancel.
		// A reader can return nil error after cancellation, or cancellation may
		// arrive while waiting for the named lock. Neither can authorize insertion.
		if ctx.Err() != nil {
			return AutoResumeCheck{ID: id, Outcome: check.Outcome, Reason: "automatic resume release cancelled"}, nil
		}
		if err := stageNamedRecordLocked(n, named, now); err != nil {
			return check, err
		}
	}
	check.Outcome = string(OutcomeStored)
	if ctx.Err() != nil {
		return AutoResumeCheck{ID: id, Outcome: check.Outcome, Reason: "automatic resume release cancelled"}, nil
	}
	if d.Outcome == DeferredPending {
		if err := finalizeDeferred(DeferredDir(), d, DeferredReleased, "automatic resume post-reset usage check passed", now); err != nil {
			return check, err
		}
	}
	return check, nil
}

// CancelAutoResume resolves pending and released-but-stored intents. Native
// claim uses the same named lock: either cancellation wins, or uncertain/
// delivered wins and cancellation truthfully refuses. Named is written first
// so an interrupted cancellation cannot leave a dispatchable note behind.
func CancelAutoResume(id string, spec AutoResumeSpec, now time.Time) error {
	return CancelAutoResumeWithSource(id, spec, now, "")
}

// CancelAutoResumeWithSource records a bounded caller category without exposing
// tab or provider content. An omitted source preserves the older wire behavior.
func CancelAutoResumeWithSource(id string, spec AutoResumeSpec, now time.Time, source string) error {
	switch source {
	case "", "manual_stop", "manual_send", "manual_release", "opt_out", "binding_change", "wrong_hello", "deadline", "stage_failure", "release_failure", "teardown":
	default:
		return errors.New("announce: invalid automatic resume cancellation source")
	}
	trace := newMailboxLockTrace()
	defer trace.flush()
	if err := autoResumeContext(); err != nil {
		return err
	}
	unlock, err := autoMailboxLockScoped(DeferredDir(), mailboxLockScope{mailboxLockStoreDeferred, mailboxLockCancelAutoResume}, trace)
	if err != nil {
		return err
	}
	defer unlock()
	spec = normalizeAutoSpec(spec)
	d, err := findAutoRecord(id, spec)
	missing := errors.Is(err, errAutoResumeNotFound)
	if err != nil && !missing {
		return err
	}
	now = now.UTC()
	if missing {
		// Cancellation is an instruction even when it beats the staging request.
		// The tombstone makes a delayed StageAutoResume return cancelled instead
		// of resurrecting an intent after native already cleared its pending card.
		if now.IsZero() || spec.Binding.RejectedAt.After(now.Add(GateClockSkew)) || !spec.Binding.ResetAt.Before(now.Add(DeferredTTL)) {
			return errors.New("announce: invalid automatic resume cancellation window")
		}
		d = DeferredRecord{SchemaVersion: AutoResumeSchemaVersion, ID: id, Project: spec.Project, PreferenceKey: spec.PreferenceKey,
			Agent: spec.Binding.Agent, Account: spec.Binding.Account, Threshold: DefaultGateThreshold, CreatedAt: now, ExpiresAt: now.Add(DeferredTTL), Outcome: DeferredPending, AutoResume: &spec.Binding}
	} else {
		if now.IsZero() || now.Before(d.CreatedAt) {
			return errors.New("announce: invalid automatic resume cancellation time")
		}
		if d.Outcome == DeferredCancelled {
			return nil
		}
		if d.Outcome != DeferredPending && d.Outcome != DeferredReleased {
			return errors.New("announce: automatic resume is already resolved")
		}
	}
	namedUnlock, err := autoMailboxLockScoped(NamedDir(), mailboxLockScope{mailboxLockStoreNamed, mailboxLockCancelAutoResume}, trace)
	if err != nil {
		return err
	}
	defer namedUnlock()
	named, err := listNamed(NamedDir())
	if err != nil {
		return err
	}
	found := false
	for _, n := range named {
		if n.ID != id {
			continue
		}
		found = true
		if missing {
			d.Name = n.Name
		}
		if n.Name != d.Name || n.Project != d.Project || !SameLaneKey(n.PreferenceKey, d.PreferenceKey) || !sameAutoBinding(n.AutoResume, d.AutoResume) {
			return errors.New("announce: automatic resume named binding conflict")
		}
		if n.Outcome == OutcomeCancelled {
			// An earlier attempt may have committed the named record only.
			source = n.CancelSource
			break
		}
		if n.Outcome != OutcomeStored {
			return fmt.Errorf("announce: automatic resume cancellation too late (%s)", n.Outcome)
		}
		n.Outcome, n.Message, n.Options = OutcomeCancelled, "", nil
		n.CancelSource = source
		n.ResolvedAt = &now
		if err := ValidateNamedRecord(n); err != nil {
			return err
		}
		if err := writeAutoJSON(NamedDir(), n.ID, n, MaxNamedRecordBytes); err != nil {
			return err
		}
	}
	if !found && d.Outcome == DeferredReleased {
		return errors.New("announce: released automatic resume has no named record")
	}
	if missing {
		records, err := ListDeferred()
		if err != nil {
			return err
		}
		if len(records) >= MaxDeferredRecords {
			return errors.New("announce: deferred mailbox capacity reached")
		}
		if d.Name == "" {
			binding, err := ensureAutoName(spec, now, trace)
			if err != nil {
				return err
			}
			d.Name = binding.Name
		}
	}
	d.CancelSource = source
	return finalizeDeferred(DeferredDir(), d, DeferredCancelled, "automatic resume cancelled", now)
}
