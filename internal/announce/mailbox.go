package announce

import (
	"encoding/json"
	"errors"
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
	AutoResume       *AutoResumeBinding `json:"auto_resume,omitempty"`
	SchemaVersion    int                `json:"schema_version"`
	ID               string             `json:"id"`
	Name             string             `json:"name"`
	Project          string             `json:"project"`
	PreferenceKey    string             `json:"preference_key"`
	Message          string             `json:"message,omitempty"`
	From             string             `json:"from,omitempty"`
	FromProject      string             `json:"from_project,omitempty"`
	Options          []string           `json:"options,omitempty"`
	CreatedAt        time.Time          `json:"created_at"`
	ExpiresAt        time.Time          `json:"expires_at"`
	Outcome          Outcome            `json:"outcome"`
	ResolvedAt       *time.Time         `json:"resolved_at,omitempty"`
	RecipientAddress string             `json:"recipient_address,omitempty"`
}

func NamedDir() string { return support.Path("announce_named") }

// StageNamed writes only the separate durable store: old app watchers cannot
// consume named notes as legacy provider broadcasts. Expiry does not depend on
// an offline process running; physical expiry/cleanup happens on a later drain.
func StageNamed(name string, r Record, now time.Time) (NamedRecord, error) {
	b, err := LookupName(name)
	if err != nil {
		return NamedRecord{}, err
	}
	if now.IsZero() {
		return NamedRecord{}, errors.New("announce: named note needs a creation time")
	}
	if (r.Project != "" && r.Project != b.Project) || (r.To != "" && r.To != "@"+name) || r.Draft {
		return NamedRecord{}, errors.New("announce: named destination conflicts with project, recipient, or draft")
	}
	now = now.UTC()
	n := NamedRecord{SchemaVersion: NamedSchemaVersion, ID: r.ID, Name: b.Name, Project: b.Project,
		PreferenceKey: b.PreferenceKey, Message: r.Message, From: r.From, FromProject: r.FromProject,
		Options: r.Options, CreatedAt: now, ExpiresAt: now.Add(NamedTTL), Outcome: OutcomeStored}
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
	unlock, err := autoMailboxLock(dir)
	if err != nil {
		return NamedRecord{}, err
	}
	defer unlock()
	records, err := listNamed(dir)
	if err != nil {
		return NamedRecord{}, err
	}
	if err := stageNamedRecordLocked(n, records, now); err != nil {
		return NamedRecord{}, err
	}
	return n, nil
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
		r := Receipt{SchemaVersion: ReceiptSchemaVersion, ID: n.ID, Project: n.Project, LaneName: n.Name,
			Outcome: n.Outcome, StagedAt: n.CreatedAt, ResolvedAt: n.CreatedAt, To: "@" + n.Name, From: n.From,
			Reason: ReasonNamedMailboxStored}
		if n.Outcome == OutcomeStored && !now.Before(n.ExpiresAt) {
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
		if err := ValidateReceipt(r); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ResolvedAt.After(out[j].ResolvedAt) })
	return out, nil
}
