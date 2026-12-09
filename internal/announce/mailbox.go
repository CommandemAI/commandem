package announce

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/support"
)

const (
	NamedTTL             = 7 * 24 * time.Hour
	MaxNamedMessageBytes = 8192
	MaxNamedRecordBytes  = 16 * 1024
	MaxNamedStored       = 512
	MaxNamedRecords      = 1024
)

// NamedRecord captures a stable tab binding at enqueue time. The app retains
// the record while its tab is offline, then clears bodies on terminal outcome.
// A delivered outcome means local chat acceptance, not a provider response.
// Uncertain is persisted without payload before dispatch. It reserves the
// recipient but proves neither a pipe write nor acceptance, and cannot replay.
type NamedRecord struct {
	CancelSource     string             `json:"cancel_source,omitempty"`
	AutoResume       *AutoResumeBinding `json:"auto_resume,omitempty"`
	SchemaVersion    int                `json:"schema_version"`
	ID               string             `json:"id"`
	Name             string             `json:"name"`
	Project          string             `json:"project"`
	PreferenceKey    string             `json:"preference_key"`
	Message          string             `json:"message,omitempty"`
	Kind             Kind               `json:"kind,omitempty"`
	From             string             `json:"from,omitempty"`
	FromProject      string             `json:"from_project,omitempty"`
	FromName         string             `json:"from_name,omitempty"`
	Role             string             `json:"role,omitempty"`
	FromOwner        bool               `json:"from_owner,omitempty"`
	Options          []string           `json:"options,omitempty"`
	CreatedAt        time.Time          `json:"created_at"`
	ExpiresAt        time.Time          `json:"expires_at"`
	Outcome          Outcome            `json:"outcome"`
	ResolvedAt       *time.Time         `json:"resolved_at,omitempty"`
	RecipientAddress string             `json:"recipient_address,omitempty"`
	// IdempotencyKey is additive (Mission m-9ed06925): an optional,
	// caller-supplied token that makes a RETRIED StageNamed call for the
	// SAME destination/content return the already-staged record instead of
	// creating a second one. Empty (the default; omitted on the wire) means
	// no idempotency check runs, byte-for-byte the prior behavior -- a
	// field an older reader (the Swift app's NamedAnnounceRecord) simply
	// never sees, per the contract-resilience doctrine's additive-only
	// state-file evolution.
	IdempotencyKey string `json:"idempotency_key,omitempty"`
}

func NamedDir() string { return support.Path("announce_named") }

// StageNamed writes only the separate durable store: old app watchers cannot
// consume named notes as legacy provider broadcasts. Expiry does not depend on
// an offline process running; physical expiry/cleanup happens on a later drain.
func StageNamed(name string, r Record, now time.Time) (NamedRecord, error) {
	trace := newMailboxLockTrace()
	defer trace.flush()
	return stageNamedWithTrace(name, r, now, trace)
}

// StageNamedPinned stages only to the project and raw preference key the
// caller already validated. Take the name registry lock before the mailbox
// lock when writable to serialize staging with rebinds. A sandboxed reader
// can stage against the exact binding it reads, without mutating the registry.
// The expected binding supplies routing, not caller authority.
func StageNamedPinned(expected NameBinding, r Record, now time.Time) (NamedRecord, error) {
	if !ValidName(expected.Name) || !validPreferenceKey(expected.Project, expected.PreferenceKey) {
		return NamedRecord{}, errors.New("announce: expected exact lane name and tab binding")
	}
	path := support.Path("announce_names.json")
	if path == "" {
		return NamedRecord{}, errors.New("announce: support directory unavailable")
	}
	trace := newMailboxLockTrace()
	defer trace.flush()
	release, err := namedLockScoped(path+".lck", mailboxLockScope{mailboxLockStoreNames, mailboxLockStageNamed}, trace)
	if err == nil {
		defer release()
	} else if !errors.Is(err, fs.ErrPermission) {
		return NamedRecord{}, err
	}
	binding, err := LookupNameAt(path, expected.Name)
	if err != nil {
		return NamedRecord{}, err
	}
	if binding.Project != expected.Project || !SameLaneKey(binding.PreferenceKey, expected.PreferenceKey) {
		return NamedRecord{}, errors.New("announce: named lane binding changed before staging")
	}
	return stageNamedBinding(binding, r, now, trace)
}

func stageNamedWithTrace(name string, r Record, now time.Time, trace *mailboxLockTrace) (NamedRecord, error) {
	b, err := LookupName(name)
	if err != nil {
		return NamedRecord{}, err
	}
	return stageNamedBinding(b, r, now, trace)
}

func stageNamedBinding(b NameBinding, r Record, now time.Time, trace *mailboxLockTrace) (NamedRecord, error) {
	if now.IsZero() {
		return NamedRecord{}, errors.New("announce: named note needs a creation time")
	}
	if (r.Project != "" && r.Project != b.Project) || (r.To != "" && r.To != "@"+b.Name) || r.Draft {
		return NamedRecord{}, errors.New("announce: named destination conflicts with project, recipient, or draft")
	}
	now = now.UTC()
	n := NamedRecord{SchemaVersion: NamedSchemaVersion, ID: r.ID, Name: b.Name, Project: b.Project,
		PreferenceKey: b.PreferenceKey, Message: r.Message, Kind: r.Kind, From: r.From, FromProject: r.FromProject, FromName: r.FromName, Role: r.Role, FromOwner: r.FromOwner,
		Options: r.Options, CreatedAt: now, ExpiresAt: now.Add(NamedTTL), Outcome: OutcomeStored,
		IdempotencyKey: r.IdempotencyKey}
	if err := ValidateNamedRecord(n); err != nil {
		return NamedRecord{}, err
	}
	data, err := json.MarshalIndent(n, "", "  ")
	if err != nil {
		return NamedRecord{}, err
	}
	if len(data) > MaxNamedRecordBytes {
		return NamedRecord{}, errors.New("announce: named note exceeds record size limit")
	}
	dir := NamedDir()
	unlock, err := autoMailboxLockScoped(dir, mailboxLockScope{mailboxLockStoreNamed, mailboxLockStageNamed}, trace)
	if err != nil {
		return NamedRecord{}, err
	}
	defer unlock()
	records, err := listNamed(dir)
	if err != nil {
		return NamedRecord{}, err
	}
	// Idempotent retry: a caller-supplied key matching an existing, still
	// valid (not expired) note for the SAME destination is the retry of a
	// send we already staged. Return that note rather than writing a
	// second one -- this is the "no double-staging" half of Mission
	// m-9ed06925; a key reused for genuinely different content is a caller
	// error and is refused loudly rather than silently overwritten or
	// silently duplicated.
	if n.IdempotencyKey != "" {
		if existing, matched, err := findIdempotentNamedMatch(records, n, now); matched {
			return existing, err
		}
	}
	if err := stageNamedRecordLocked(n, records, now); err != nil {
		return NamedRecord{}, err
	}
	return n, nil
}

// findIdempotentNamedMatch looks for a prior STILL-VALID (non-expired)
// record sharing n's idempotency key and destination. matched=true always
// means "do not fall through to an ordinary write": either err is nil and
// existing is the note to return as-is (same key, same content -- a true
// retry), or err names a reused key whose content differs (a caller bug,
// surfaced rather than silently resolved either way).
func findIdempotentNamedMatch(records []NamedRecord, n NamedRecord, now time.Time) (existing NamedRecord, matched bool, err error) {
	for _, old := range records {
		if old.IdempotencyKey != n.IdempotencyKey || old.Name != n.Name ||
			old.Project != n.Project || !SameLaneKey(old.PreferenceKey, n.PreferenceKey) {
			continue
		}
		if now.After(old.ExpiresAt) {
			continue // the identity this key covered has fully expired; a reuse is a new send
		}
		if old.Message != n.Message || old.From != n.From || old.FromProject != n.FromProject ||
			!equalNamedOptions(old.Options, n.Options) ||
			ResolveKind(old.Kind, old.Message) != ResolveKind(n.Kind, n.Message) {
			return NamedRecord{}, true, fmt.Errorf("announce: idempotency key %q was already used for a different note (id %s); choose a new key or omit it", n.IdempotencyKey, old.ID)
		}
		return old, true, nil
	}
	return NamedRecord{}, false, nil
}

func equalNamedOptions(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Shared insertion core for ordinary StageNamed and schema-2 automatic resume.
// Caller holds announce_named/.mailbox.lck; native claim/cancel uses this lock.
func stageNamedRecordLocked(n NamedRecord, records []NamedRecord, now time.Time) error {
	if err := ValidateNamedRecord(n); err != nil {
		return err
	}
	stored := 0
	for _, old := range records {
		if old.ID == n.ID {
			return errors.New("announce: named note id already exists")
		}
		if old.Outcome == OutcomeStored && now.Before(old.ExpiresAt) {
			stored++
		}
	}
	if len(records) >= MaxNamedRecords || stored >= MaxNamedStored {
		return errors.New("announce: named mailbox capacity reached")
	}
	return writeAutoJSON(NamedDir(), n.ID, n, MaxNamedRecordBytes)
}

// ListNamed is bounded and read-only. Invalid siblings fail closed rather than
// being silently erased, quarantined, or projected as an empty mailbox.
func ListNamed() ([]NamedRecord, error) { return listNamed(support.InspectionPath("announce_named")) }

func listNamed(dir string) ([]NamedRecord, error) {
	if dir == "" {
		return nil, errors.New("announce: support directory unavailable")
	}
	before, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return []NamedRecord{}, nil
	}
	if err != nil || !namedDirectorySafe(before) {
		return nil, errors.New("announce: named mailbox is not a directory")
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
		return nil, errors.New("announce: named mailbox changed before inspection")
	}
	// Include a small fixed allowance for the shared lock and an in-flight
	// atomic temp; a directory full of unrelated entries cannot cause an
	// unbounded allocation before the count guard runs.
	entries, err := directory.ReadDir(MaxNamedRecords + 4)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if len(entries) > MaxNamedRecords+2 {
		return nil, errors.New("announce: named mailbox entry limit exceeded")
	}
	out := make([]NamedRecord, 0)
	for _, entry := range entries {
		if entry.Name() == ".mailbox.lck" || strings.HasPrefix(entry.Name(), ".announce-") {
			continue
		}
		if filepath.Ext(entry.Name()) != ".json" {
			return nil, errors.New("announce: unexpected named mailbox entry")
		}
		data, err := namedReadBounded(filepath.Join(dir, entry.Name()), MaxNamedRecordBytes)
		if err != nil {
			return nil, err
		}
		var n NamedRecord
		if json.Unmarshal(data, &n) != nil || ValidateNamedRecord(n) != nil || entry.Name() != n.ID+".json" {
			return nil, errors.New("announce: invalid named mailbox record")
		}
		out = append(out, n)
		if len(out) > MaxNamedRecords {
			return nil, errors.New("announce: named mailbox record limit exceeded")
		}
	}
	after, err := os.Lstat(dir)
	if err != nil || !namedDirectorySafe(after) || !os.SameFile(opened, after) {
		return nil, errors.New("announce: named mailbox changed during inspection")
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID < out[j].ID
		}
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out, nil
}

func ValidateNamedRecord(n NamedRecord) error {
	if !validNamedSchema(n) || !validBoundedToken(n.ID, maxReceiptIDBytes) || !ValidName(n.Name) ||
		!validPreferenceKey(n.Project, n.PreferenceKey) || n.CreatedAt.IsZero() || !n.ExpiresAt.Equal(n.CreatedAt.Add(NamedTTL)) {
		return errors.New("announce: invalid named note identity or expiry")
	}
	if n.From != "" && !validReceiptLane(n.From) {
		return errors.New("announce: invalid named note sender")
	}
	if n.FromProject != "" && !validProject(n.FromProject) {
		return errors.New("announce: invalid named note sender project")
	}
	if n.FromName != "" && !ValidName(n.FromName) {
		return errors.New("announce: invalid named note sender name")
	}
	if n.Role != "" && !ValidRole(n.Role) {
		return errors.New("announce: invalid named note sender role")
	}
	if n.FromOwner && (n.From != "" || n.Role != "") {
		return errors.New("announce: owner note cannot also name an agent sender or role")
	}
	if n.IdempotencyKey != "" && !validBoundedToken(n.IdempotencyKey, maxReceiptIDBytes) {
		return errors.New("announce: invalid named note idempotency key")
	}
	switch n.Outcome {
	case OutcomeStored:
		if strings.TrimSpace(n.Message) == "" || len(n.Message) > MaxNamedMessageBytes || !utf8.ValidString(n.Message) || n.ResolvedAt != nil || n.RecipientAddress != "" || len(n.Options) > 16 {
			return errors.New("announce: invalid stored named note")
		}
		for _, option := range n.Options {
			if strings.TrimSpace(option) == "" || len(option) > 1024 || !utf8.ValidString(option) {
				return errors.New("announce: invalid named note reply option")
			}
		}
	case OutcomeUncertain, OutcomeDelivered, OutcomeExpired, OutcomeCancelled:
		if n.Message != "" || len(n.Options) != 0 || n.ResolvedAt == nil || n.ResolvedAt.IsZero() || n.ResolvedAt.Before(n.CreatedAt) {
			return errors.New("announce: terminal named note must clear body and record resolution")
		}
		if n.Outcome == OutcomeCancelled && (n.AutoResume == nil || n.RecipientAddress != "") {
			return errors.New("announce: cancelled outcome requires an unclaimed automatic resume")
		}
		if n.AutoResume != nil && (n.Outcome == OutcomeUncertain || n.Outcome == OutcomeDelivered) && n.RecipientAddress != n.AutoResume.OwnerAddress {
			return errors.New("announce: automatic resume recipient differs from its captured owner")
		}
		// Admission checks expiry before send. This timestamp observes later
		// persistence, which can legitimately cross the expiry boundary.
		if (n.Outcome == OutcomeDelivered || n.Outcome == OutcomeUncertain) && !ValidLaneAddress(n.RecipientAddress) {
			return errors.New("announce: attempted named delivery needs an exact recipient")
		}
		if n.Outcome == OutcomeExpired && (n.RecipientAddress != "" || n.ResolvedAt.Before(n.ExpiresAt)) {
			return errors.New("announce: expired named note has invalid resolution")
		}
	default:
		return errors.New("announce: invalid named note outcome")
	}
	return nil
}

// NamedReceipts projects content-free history without mutating pending files.
// An offline expired note is shown expired immediately; its body is cleared
// physically only when an upgraded app later drains the named mailbox.
func NamedReceipts(now time.Time) ([]Receipt, error) {
	if now.IsZero() {
		return nil, errors.New("announce: named history needs an observation time")
	}
	records, err := ListNamed()
	if err != nil {
		return nil, err
	}
	out := make([]Receipt, 0, len(records))
	for _, n := range records {
		r := namedReceipt(n, now)
		if err := ValidateReceipt(r); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ResolvedAt.After(out[j].ResolvedAt) })
	return out, nil
}

func namedReceipt(n NamedRecord, now time.Time) Receipt {
	r := Receipt{SchemaVersion: ReceiptSchemaVersion, ID: n.ID, Project: n.Project, LaneName: n.Name,
		Outcome: n.Outcome, StagedAt: n.CreatedAt, ResolvedAt: n.CreatedAt, To: "@" + n.Name, From: n.From,
		Reason: ReasonNamedMailboxStored}
	if n.Outcome == OutcomeStored {
		r.NotAcceptedReason = ReadNamedWhy(n.ID)
	}
	if n.Outcome == OutcomeStored && !now.Before(n.ExpiresAt) {
		r.NotAcceptedReason = ""
		r.Outcome = OutcomeExpired
		r.Reason = ReasonDeliveryWindowExpired
		r.ResolvedAt = n.ExpiresAt
	} else if n.Outcome != OutcomeStored {
		r.ResolvedAt = *n.ResolvedAt
		if n.Outcome == OutcomeUncertain {
			r.Reason = ReasonNamedDeliveryUncertain
		} else if n.Outcome == OutcomeCancelled {
			r.Reason = ReasonAutoResumeCancelled
		} else if n.Outcome == OutcomeDelivered {
			r.Reason = ReasonLiveLaneAccepted
			r.MatchingLanes = 1
		} else {
			r.Reason = ReasonDeliveryWindowExpired
		}
	}
	return r
}
