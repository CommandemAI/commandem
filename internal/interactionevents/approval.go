package interactionevents

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/CommandemAI/commandem/internal/support"
)

var errApprovalQueueFull = errors.New("interaction approval journal queue full")

type approvalAppend struct {
	journal   Journal
	event     Event
	account   string
	saltPath  string
	incognito bool
	flush     chan struct{}
}

var (
	approvalQueueOnce sync.Once
	approvalQueue     chan approvalAppend
	approvalDropped   atomic.Int64
	approvalWriteFail atomic.Int64
)

func defaultApprovalQueue() chan approvalAppend {
	approvalQueueOnce.Do(func() {
		approvalQueue = make(chan approvalAppend, 256)
		go runApprovalWriter(approvalQueue)
	})
	return approvalQueue
}

func runApprovalWriter(queue <-chan approvalAppend) {
	for request := range queue {
		journal := request.journal
		if journal.Path == "" {
			journal = DefaultJournal()
		}
		if request.flush != nil {
			flushApprovalCaptureErrors(journal)
			close(request.flush)
			continue
		}
		if request.account != "" {
			request.event.AccountID, _ = accountIDAt(request.saltPath, request.account)
			if request.event.AccountID != "" {
				request.event.AccountIDKind = "hmac-sha256-v1"
			}
		}
		_ = os.MkdirAll(filepath.Dir(journal.Path), 0o700)
		if _, err := journal.Append(request.event, request.incognito); err != nil {
			approvalWriteFail.Add(1)
			continue
		}
		flushApprovalCaptureErrors(journal)
	}
}

func flushApprovalCaptureErrors(journal Journal) {
	writeCounter := func(counter *atomic.Int64, outcome string) {
		count := counter.Swap(0)
		if count == 0 {
			return
		}
		_, err := journal.Append(Event{
			ID: NewID(), Family: "approval", Stage: "capture_error",
			Outcome: outcome, ObservedAt: time.Now().UTC(),
			DroppedCount: int(count), Producer: "go_proxy", Redaction: "content-free",
		}, false)
		if err != nil {
			counter.Add(count)
		}
	}
	writeCounter(&approvalDropped, "queue_full")
	writeCounter(&approvalWriteFail, "write_failed")
}

func enqueueApproval(queue chan<- approvalAppend, request approvalAppend) error {
	select {
	case queue <- request:
		return nil
	default:
		approvalDropped.Add(1)
		return errApprovalQueueFull
	}
}

// ApprovalContext contains only stable identifiers and categorical routing
// metadata. Tool arguments, diffs, reasons, and permission patterns are
// deliberately absent so callers cannot accidentally retain them here.
type ApprovalContext struct {
	ID          string
	ProjectID   string
	SessionID   string
	Provider    string
	AccountID   string
	ActionClass string
	CommandHead string // from CommandHead(); empty for non-command approvals
	Incognito   bool
	StartedAt   time.Time
	Journal     *Journal
}

// ApprovalLifecycle writes the content-free stages of one approval under the
// same confirmation ID. time.Time retains its monotonic component in memory,
// so elapsed time is not distorted by a wall-clock adjustment.
type ApprovalLifecycle struct {
	context ApprovalContext
	started time.Time
}

func NewApprovalLifecycle(context ApprovalContext) *ApprovalLifecycle {
	started := context.StartedAt
	if started.IsZero() {
		started = time.Now()
	}
	return &ApprovalLifecycle{context: context, started: started}
}

// Record appends one stage. Callers intentionally treat the returned error as
// best effort: evidence must never gate or delay the approval decision itself.
func (l *ApprovalLifecycle) Record(stage, outcome, source, scope, surface string) error {
	return l.RecordReason(stage, outcome, source, scope, surface, "")
}

// SetCommandHead attaches the safe command summary to every later stage.
func (l *ApprovalLifecycle) SetCommandHead(head string) {
	if l != nil && validCommandHead(head) {
		l.context.CommandHead = head
	}
}

// RecordReason is Record plus a categorical reason token (the cause that made
// a card appear). An invalid token is dropped rather than failing the row.
func (l *ApprovalLifecycle) RecordReason(stage, outcome, source, scope, surface, reason string) error {
	if l == nil {
		return nil
	}
	if len(reason) > 64 || strings.ContainsAny(reason, " \t\r\n") {
		reason = ""
	}
	now := time.Now()
	event := Event{
		ID: l.context.ID, Family: "approval", Stage: stage,
		Outcome: outcome, ObservedAt: now.UTC(), ElapsedMS: time.Since(l.started).Milliseconds(),
		ApprovalID: l.context.ID, ProjectID: l.context.ProjectID,
		SessionID: l.context.SessionID, Provider: l.context.Provider,
		ActionClass: l.context.ActionClass, CommandHead: l.context.CommandHead, Reason: reason,
		Source: source, Scope: scope, Surface: surface,
		Producer: "go_proxy", Redaction: "content-free",
	}
	if l.context.Journal != nil {
		if l.context.AccountID != "" {
			event.AccountID, _ = PseudonymizeAccount(l.context.AccountID)
			if event.AccountID != "" {
				event.AccountIDKind = "hmac-sha256-v1"
			}
		}
		_, err := l.context.Journal.Append(event, l.context.Incognito)
		return err
	}
	if l.context.Incognito {
		return nil
	}
	request := approvalAppend{journal: DefaultJournal(), event: event, account: l.context.AccountID,
		saltPath: support.Path("interaction_event_salt")}
	return enqueueApproval(defaultApprovalQueue(), request)
}

var (
	approvalSaltMu    sync.Mutex
	approvalSaltCache = map[string][]byte{}
)

// PseudonymizeAccount produces the cross-producer account join key. Swift uses
// the same salt file, HMAC, and 12-byte truncation.
func PseudonymizeAccount(account string) (string, error) {
	return accountIDAt(support.Path("interaction_event_salt"), account)
}

func accountIDAt(path, account string) (string, error) {
	if path == "" {
		return "", errors.New("interaction approval salt path unavailable")
	}
	approvalSaltMu.Lock()
	defer approvalSaltMu.Unlock()
	salt := approvalSaltCache[path]
	if len(salt) == 0 {
		var err error
		salt, err = readOrCreateAccountSalt(path)
		if err != nil || len(salt) < 32 {
			return "", errors.New("interaction approval salt unavailable")
		}
		approvalSaltCache[path] = salt
	}
	mac := hmac.New(sha256.New, salt)
	_, _ = mac.Write([]byte(account))
	return "acct-" + hex.EncodeToString(mac.Sum(nil)[:12]), nil
}

// readOrCreateAccountSalt uses O_EXCL so the first producer wins and every
// other process rereads that exact salt. The short retry covers the interval
// after the winner creates the inode and before its 32-byte write is visible.
func readOrCreateAccountSalt(path string) ([]byte, error) {
	if salt, err := os.ReadFile(path); err == nil && len(salt) == 32 {
		return salt, nil
	}
	// This writes raw (not through store.WriteAtomic), so it needs its own
	// test-write guard: Mission 770's sweep found an unisolated gemini test
	// creating this file under the real support dir on first use.
	if err := support.GuardTestWrite(path); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	created := make([]byte, 32)
	if _, err := rand.Read(created); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err == nil {
		ok := false
		defer func() {
			_ = f.Close()
			if !ok {
				_ = os.Remove(path)
			}
		}()
		if _, err = f.Write(created); err == nil {
			err = f.Sync()
		}
		if err == nil {
			err = f.Close()
		}
		if err != nil {
			return nil, err
		}
		ok = true
		_ = os.Chmod(path, 0o600)
		return created, nil
	}
	if !os.IsExist(err) {
		return nil, err
	}
	for attempt := 0; attempt < 100; attempt++ {
		salt, readErr := os.ReadFile(path)
		if readErr == nil && len(salt) == 32 {
			return salt, nil
		}
		time.Sleep(2 * time.Millisecond)
	}
	return nil, errors.New("interaction account salt creator did not finish")
}

// FlushApprovalJournal waits for lifecycle rows queued before this call. It is
// for orderly proxy teardown and deterministic tests, never an interaction hot
// path. Chat exit keeps this unbounded wait so a slow disk still lands the
// rows. Tests use FlushApprovalJournalTimeout.
func FlushApprovalJournal() {
	done := make(chan struct{})
	defaultApprovalQueue() <- approvalAppend{journal: DefaultJournal(), flush: done}
	<-done
}

// FlushApprovalJournalTimeout is FlushApprovalJournal with a wall-clock cap.
// The cap covers both getting onto the queue and the worker finishing. A full
// queue or a stalled writer returns an error that names the deadline instead
// of blocking until some outer runner kills the test.
func FlushApprovalJournalTimeout(timeout time.Duration) error {
	return flushApprovalQueue(defaultApprovalQueue(), DefaultJournal(), timeout)
}

func flushApprovalQueue(queue chan<- approvalAppend, journal Journal, timeout time.Duration) error {
	if timeout <= 0 {
		return errors.New("approval journal flush deadline must be positive")
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	done := make(chan struct{})
	select {
	case queue <- approvalAppend{journal: journal, flush: done}:
	case <-timer.C:
		return fmt.Errorf("approval journal queue did not accept a flush within %s", timeout)
	}
	select {
	case <-done:
		return nil
	case <-timer.C:
		return fmt.Errorf("approval journal worker did not finish a flush within %s", timeout)
	}
}
