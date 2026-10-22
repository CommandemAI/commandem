//go:build darwin || linux

package privacyreceipt

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/filelock"
	"github.com/CommandemAI/commandem/internal/privacy"
)

func auditFixtureRecord() OverrideAuthorization {
	return OverrideAuthorization{
		OccurrenceID: strings.Repeat("1", 64), BindingDigest: strings.Repeat("2", 64),
		ProfileDigest: strings.Repeat("3", 64), PolicyDigest: strings.Repeat("4", 64),
		Provider: "codex", Mode: privacy.ModeStandard, OriginalDecision: privacy.DecisionRequireAck,
		OriginalCause: privacy.CauseSensitiveFindings, Route: privacy.OverrideSensitive,
		Classification: privacy.ClassificationInternal,
	}
}

type auditObservedFile struct {
	*os.File
	name       string
	trace      *[]string
	fail       string
	partial    bool
	afterWrite func()
}

func (f *auditObservedFile) Write(b []byte) (int, error) {
	*f.trace = append(*f.trace, "file.write")
	if f.fail == "write" {
		return 0, errors.New("private-canary")
	}
	if f.partial {
		return f.File.Write(b[:len(b)/2])
	}
	n, err := f.File.Write(b)
	if f.afterWrite != nil {
		f.afterWrite()
	}
	return n, err
}
func (f *auditObservedFile) ReadAt(b []byte, off int64) (int, error) {
	*f.trace = append(*f.trace, "file.tail")
	if f.fail == "tail" {
		return 0, io.ErrUnexpectedEOF
	}
	return f.File.ReadAt(b, off)
}
func (f *auditObservedFile) Sync() error {
	*f.trace = append(*f.trace, f.name+".sync")
	if f.fail == f.name+"_sync" {
		return errors.New("private-canary")
	}
	return f.File.Sync()
}
func (f *auditObservedFile) Close() error {
	*f.trace = append(*f.trace, f.name+".close")
	err := f.File.Close()
	if f.fail == f.name+"_close" {
		return errors.New("private-canary")
	}
	return err
}

type auditHarness struct {
	path   string
	ops    overrideAuditOps
	trace  []string
	files  []*auditObservedFile
	fail   string
	mutate func()
}

func newAuditHarness(t *testing.T, fail string) *auditHarness {
	t.Helper()
	h := &auditHarness{path: filepath.Join(t.TempDir(), "journal.jsonl"), fail: fail}
	h.ops = defaultOverrideAuditOps()
	dirOpen, fileOpen, lock := h.ops.openDir, h.ops.openFile, h.ops.lock
	h.ops.openDir = func(path string) (overrideAuditFile, error) {
		h.trace = append(h.trace, "directory.open")
		if fail == "directory" {
			return nil, errors.New("private-canary")
		}
		f, err := dirOpen(path)
		if err != nil {
			return nil, err
		}
		observed := &auditObservedFile{File: f.(*os.File), name: "directory", trace: &h.trace, fail: fail}
		h.files = append(h.files, observed)
		return observed, nil
	}
	h.ops.openFile = func(path string) (overrideAuditFile, error) {
		h.trace = append(h.trace, "file.open")
		if fail == "open" {
			return nil, errors.New("private-canary")
		}
		f, err := fileOpen(path)
		if err != nil {
			return nil, err
		}
		observed := &auditObservedFile{File: f.(*os.File), name: "file", trace: &h.trace, fail: fail, partial: fail == "short_write", afterWrite: func() {
			if h.mutate != nil {
				h.mutate()
			}
		}}
		h.files = append(h.files, observed)
		return observed, nil
	}
	h.ops.lock = func(f overrideAuditFile) (bool, error) {
		h.trace = append(h.trace, "file.lock")
		if fail == "lock" {
			return false, errors.New("private-canary")
		}
		return lock(f.(*auditObservedFile).File)
	}
	return h
}

func (h *auditHarness) run(t *testing.T) error {
	t.Helper()
	b, err := marshalOverrideAuthorization(auditFixtureRecord())
	if err != nil {
		t.Fatal(err)
	}
	err = appendOverrideAuthorizationAt(h.path, b, h.ops)
	if err == nil {
		h.trace = append(h.trace, "fake.send")
	}
	for _, f := range h.files {
		if _, err := f.File.Stat(); !errors.Is(err, os.ErrClosed) {
			t.Fatalf("owned descriptor not closed: %s %v", f.name, err)
		}
	}
	return err
}

func TestOverrideAuditDurableBoundaryAndNoEarlySend(t *testing.T) {
	for _, fail := range []string{"healthy", "directory", "open", "lock", "write", "short_write", "file_sync", "directory_sync", "file_close", "directory_close"} {
		t.Run(fail, func(t *testing.T) {
			h := newAuditHarness(t, fail)
			err := h.run(t)
			if fail == "healthy" {
				want := []string{"directory.open", "file.open", "file.lock", "file.write", "file.sync", "directory.sync", "file.close", "directory.close", "fake.send"}
				if err != nil || !reflect.DeepEqual(h.trace, want) {
					t.Fatalf("durability order: %v; err %v", h.trace, err)
				}
				b, e := os.ReadFile(h.path)
				var got map[string]any
				if e != nil || len(b) == 0 || b[len(b)-1] != '\n' || json.Unmarshal(b, &got) != nil || got["kind"] != "override_authorization" || got["original_decision"] != "require_ack" {
					t.Fatalf("healthy reopened record: %s %v", b, e)
				}
				return
			}
			var typed *OverrideAuditError
			if !errors.As(err, &typed) || strings.Contains(err.Error(), "private-canary") || strings.Contains(err.Error(), h.path) || containsAuditTrace(h.trace, "fake.send") {
				t.Fatalf("must deny with private typed cause: err=%v trace=%v", err, h.trace)
			}
			stage := fail
			if fail == "short_write" {
				stage = "write"
			}
			attempted := containsAuditTrace(h.trace, "file.write")
			if typed.Stage != stage || typed.MayHaveAppended != attempted {
				t.Fatalf("outcome %v; attempted=%v", typed, attempted)
			}
		})
	}
}

func containsAuditTrace(trace []string, item string) bool {
	for _, s := range trace {
		if s == item {
			return true
		}
	}
	return false
}

func TestOverrideAuditPartialTailNeverJoinedToNextRecord(t *testing.T) {
	h := newAuditHarness(t, "short_write")
	if h.run(t) == nil {
		t.Fatal("short write accepted")
	}
	before, err := os.ReadFile(h.path)
	if err != nil || len(before) == 0 || before[len(before)-1] == '\n' {
		t.Fatalf("partial write not delivered: %q %v", before, err)
	}
	b, _ := marshalOverrideAuthorization(auditFixtureRecord())
	err = appendOverrideAuthorizationAt(h.path, b, defaultOverrideAuditOps())
	var typed *OverrideAuditError
	if !errors.As(err, &typed) || typed.Stage != "tail" || typed.MayHaveAppended {
		t.Fatalf("ragged tail not refused before append: %v", err)
	}
	after, _ := os.ReadFile(h.path)
	if string(after) != string(before) {
		t.Fatal("prior partial record was changed or silently joined")
	}
}

func TestOverrideAuditRecordValidationAndPublicEntry(t *testing.T) {
	for _, kind := range []string{"healthy", "classified", "occurrence", "binding", "profile", "policy", "provider", "mode", "classification", "route", "decision", "cause", "classified_public"} {
		t.Run(kind, func(t *testing.T) {
			r := auditFixtureRecord()
			switch kind {
			case "classified", "classified_public":
				r.Route, r.OriginalDecision, r.OriginalCause, r.Classification = privacy.OverrideClassified, privacy.DecisionBlock, privacy.CauseClassificationPosture, privacy.ClassificationRestricted
				if kind == "classified_public" {
					r.Classification = privacy.ClassificationPublic
				}
			case "occurrence":
				r.OccurrenceID = "private-canary"
			case "binding":
				r.BindingDigest = "private-canary"
			case "profile":
				r.ProfileDigest = "private-canary"
			case "policy":
				r.PolicyDigest = "private-canary"
			case "provider":
				r.Provider = "private-canary"
			case "mode":
				r.Mode = "private-canary"
			case "classification":
				r.Classification = "private-canary"
			case "route":
				r.Route = privacy.OverrideIneligible
			case "decision":
				r.OriginalDecision = privacy.DecisionAllow
			case "cause":
				r.OriginalCause = privacy.CauseCredential
			}
			root := t.TempDir()
			t.Setenv("COMMANDEM_HOME", root)
			err := AppendOverrideAuthorization(r)
			if kind == "healthy" || kind == "classified" {
				if err != nil {
					t.Fatal(err)
				}
				b, e := os.ReadFile(filepath.Join(root, "privacy_override_authorizations.jsonl"))
				if e != nil || !json.Valid(b) {
					t.Fatalf("actual public append failed %v", e)
				}
				return
			}
			entries, _ := os.ReadDir(root)
			if err == nil || strings.Contains(err.Error(), "private-canary") || len(entries) != 0 {
				t.Fatalf("invalid input wrote state or exposed value: %v %d", err, len(entries))
			}
		})
	}
}

func TestOverrideAuditCooperatingLockBusyRefuses(t *testing.T) {
	h := newAuditHarness(t, "healthy")
	f, err := os.OpenFile(h.path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	locked, err := filelock.TryLock(f)
	if err != nil || !locked {
		t.Fatalf("control lock not delivered: %v", err)
	}
	err = h.run(t)
	var typed *OverrideAuditError
	if !errors.As(err, &typed) || typed.Stage != "lock" || containsAuditTrace(h.trace, "file.write") {
		t.Fatalf("busy lock admitted: %v %v", err, h.trace)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	b, _ := marshalOverrideAuthorization(auditFixtureRecord())
	if err := appendOverrideAuthorizationAt(h.path, b, defaultOverrideAuditOps()); err != nil {
		t.Fatalf("released-lock healthy opposite: %v", err)
	}
}
