package privacyreceipt

import (
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/CommandemAI/commandem/internal/privacy"
	"github.com/CommandemAI/commandem/internal/support"
)

const overrideAuditLimit int64 = 16 << 20

// OverrideAuthorization is content-free attribution, not an authorization
// capability. Digests must be installation-separated by the future caller;
// this persistence API cannot authenticate their derivation or the owner.
// There is deliberately no runtime caller or provider-send hook in this unit.
type OverrideAuthorization struct {
	OccurrenceID     string                 `json:"occurrence_id"`
	BindingDigest    string                 `json:"binding_digest"`
	ProfileDigest    string                 `json:"profile_digest"`
	PolicyDigest     string                 `json:"policy_digest"`
	Provider         string                 `json:"provider"`
	Mode             privacy.Mode           `json:"mode"`
	OriginalDecision privacy.DecisionName   `json:"original_decision"`
	OriginalCause    privacy.DecisionCause  `json:"original_cause"`
	Route            privacy.OverrideRoute  `json:"override_route"`
	Classification   privacy.Classification `json:"classification"`
}

// OverrideAuditError never exposes input, paths or underlying system errors.
// MayHaveAppended means a write was attempted: an error cannot establish that
// no bytes persisted. Callers must deny sending and must not retry blindly.
type OverrideAuditError struct {
	Stage           string
	MayHaveAppended bool
}

func (e *OverrideAuditError) Error() string {
	stage := e.Stage
	switch stage {
	case "record", "unsupported", "test_guard", "directory", "open", "lock", "file", "tail", "capacity", "write", "file_sync", "directory_sync", "changed", "file_close", "directory_close":
	default:
		stage = "unavailable"
	}
	return "privacy override audit: " + stage + "; durable authorization not established. Keep the original refusal; check the owner support directory."
}

func overrideAuditError(stage string, attempted bool) error {
	return &OverrideAuditError{Stage: stage, MayHaveAppended: attempted}
}

func marshalOverrideAuthorization(r OverrideAuthorization) ([]byte, error) {
	validHex := func(v string) bool {
		if len(v) != 64 {
			return false
		}
		_, err := hex.DecodeString(v)
		return err == nil
	}
	if !validHex(r.OccurrenceID) || !validHex(r.BindingDigest) || !validHex(r.ProfileDigest) || !validHex(r.PolicyDigest) {
		return nil, overrideAuditError("record", false)
	}
	switch r.Provider {
	case "claude", "codex", "gemini", "grok", "local", "apple":
	default:
		return nil, overrideAuditError("record", false)
	}
	switch r.Mode {
	case privacy.ModeStandard, privacy.ModeIncognito, privacy.ModeStrict:
	default:
		return nil, overrideAuditError("record", false)
	}
	switch r.Classification {
	case privacy.ClassificationPublic, privacy.ClassificationInternal, privacy.ClassificationConfidential, privacy.ClassificationRestricted:
	default:
		return nil, overrideAuditError("record", false)
	}
	switch r.Route {
	case privacy.OverrideSensitive:
		if r.OriginalDecision != privacy.DecisionRequireAck || (r.OriginalCause != privacy.CauseSensitiveFindings && r.OriginalCause != privacy.CauseSensitiveCategories) {
			return nil, overrideAuditError("record", false)
		}
	case privacy.OverrideClassified:
		if r.OriginalDecision != privacy.DecisionBlock || r.OriginalCause != privacy.CauseClassificationPosture || (r.Classification != privacy.ClassificationConfidential && r.Classification != privacy.ClassificationRestricted) {
			return nil, overrideAuditError("record", false)
		}
	default:
		return nil, overrideAuditError("record", false)
	}
	return json.Marshal(struct {
		SchemaVersion int       `json:"schema_version"`
		Kind          string    `json:"kind"`
		RecordedAt    time.Time `json:"recorded_at"`
		OverrideAuthorization
	}{1, "override_authorization", time.Now().UTC(), r})
}

// AppendOverrideAuthorization returns nil only after the line, file sync,
// directory sync and both checked closes succeed. The existing support parent
// must already exist; this API never creates/migrates a directory or rotates a
// journal. It serializes cooperating appenders; it is not a tamper-proof ledger,
// a physical power-loss guarantee or permission to send. Unsupported platforms
// fail closed. Future consumers must retain the original refusal on any error.
func AppendOverrideAuthorization(r OverrideAuthorization) error {
	b, err := marshalOverrideAuthorization(r)
	if err != nil {
		return err
	}
	return appendOverrideAuthorizationAt(support.InspectionPath("privacy_override_authorizations.jsonl"), b, defaultOverrideAuditOps())
}

type overrideAuditFile interface {
	io.ReaderAt
	Write([]byte) (int, error)
	Stat() (os.FileInfo, error)
	Sync() error
	Close() error
}

type overrideAuditOps struct {
	supported bool
	lstat     func(string) (os.FileInfo, error)
	openDir   func(string) (overrideAuditFile, error)
	openFile  func(string) (overrideAuditFile, error)
	lock      func(overrideAuditFile) (bool, error)
	private   func(os.FileInfo) bool
}

// sameOverrideAuditFile checks observed identity, not hostile filesystem races.
func sameOverrideAuditFile(a, b os.FileInfo) bool {
	return a != nil && b != nil && os.SameFile(a, b) && a.Mode().Type() == b.Mode().Type()
}

func appendOverrideAuthorizationAt(path string, b []byte, ops overrideAuditOps) (err error) {
	if !ops.supported {
		return overrideAuditError("unsupported", false)
	}
	if path == "" || !filepath.IsAbs(path) {
		return overrideAuditError("directory", false)
	}
	if support.GuardTestWrite(path) != nil {
		return overrideAuditError("test_guard", false)
	}
	parent := filepath.Dir(path)
	beforeDir, e := ops.lstat(parent)
	if e != nil || !beforeDir.IsDir() || beforeDir.Mode()&os.ModeSymlink != 0 {
		return overrideAuditError("directory", false)
	}
	dir, e := ops.openDir(parent)
	if e != nil {
		return overrideAuditError("directory", false)
	}
	attempted := false
	defer func() {
		if e := dir.Close(); e != nil && err == nil {
			err = overrideAuditError("directory_close", attempted)
		}
	}()
	openedDir, e := dir.Stat()
	if e != nil || !sameOverrideAuditFile(beforeDir, openedDir) {
		return overrideAuditError("directory", false)
	}
	f, e := ops.openFile(path)
	if e != nil {
		return overrideAuditError("open", false)
	}
	defer func() {
		// Close releases the descriptor's advisory lock. Keep it held through
		// every write/sync/path check; even a close error keeps the caller denied.
		if e := f.Close(); e != nil && err == nil {
			err = overrideAuditError("file_close", attempted)
		}
	}()
	locked, e := ops.lock(f)
	if e != nil || !locked {
		return overrideAuditError("lock", false)
	}
	info, e := f.Stat()
	if e != nil || !info.Mode().IsRegular() || !ops.private(info) {
		return overrideAuditError("file", false)
	}
	current, e := ops.lstat(path)
	if e != nil || !sameOverrideAuditFile(info, current) {
		return overrideAuditError("changed", false)
	}
	line := append(append([]byte(nil), b...), '\n')
	if len(b) == 0 || len(b) > 4096 || info.Size() < 0 || info.Size() > overrideAuditLimit-int64(len(line)) {
		return overrideAuditError("capacity", false)
	}
	if info.Size() > 0 {
		var tail [1]byte
		n, e := f.ReadAt(tail[:], info.Size()-1)
		if e != nil || n != 1 || tail[0] != '\n' {
			return overrideAuditError("tail", false)
		}
	}
	attempted = true
	n, e := f.Write(line)
	if e != nil || n != len(line) {
		return overrideAuditError("write", true)
	}
	if e := f.Sync(); e != nil {
		return overrideAuditError("file_sync", true)
	}
	// Sync even for an existing file: a prior failed creation must not skip its
	// directory persistence boundary on a later call. No ancestor is created.
	if e := dir.Sync(); e != nil {
		return overrideAuditError("directory_sync", true)
	}
	after, e := f.Stat()
	if e != nil || !sameOverrideAuditFile(info, after) || after.Size() != info.Size()+int64(len(line)) {
		return overrideAuditError("changed", true)
	}
	current, e = ops.lstat(path)
	if e != nil || !sameOverrideAuditFile(after, current) || current.Size() != after.Size() {
		return overrideAuditError("changed", true)
	}
	currentDir, e := ops.lstat(parent)
	if e != nil || !sameOverrideAuditFile(openedDir, currentDir) {
		return overrideAuditError("changed", true)
	}
	return nil
}
