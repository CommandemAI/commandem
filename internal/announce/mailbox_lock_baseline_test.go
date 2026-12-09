package announce

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Uses only APIs available before the timing instrument exists.
func TestMailboxLockBaselineChild(t *testing.T) {
	if os.Getenv("COMMANDEM_MAILBOX_BASELINE_CHILD") != "1" {
		t.Skip("subprocess helper")
	}
	root := os.Getenv("COMMANDEM_HOME")
	if root == "" || NamedDir() != filepath.Join(root, "announce_named") {
		t.Fatal("BASELINE_PRIVATE_STORAGE_INVALID")
	}
	now := time.Now().UTC()
	binding := NameBinding{Name: "baseline", Project: "Fixture", PreferenceKey: "Fixture\x01tab:0", CreatedAt: now}
	if _, err := SetName(binding); err != nil {
		t.Fatal("BASELINE_SET_NAME_FAILED")
	}
	const message = "synthetic baseline exact private payload"
	request := Record{ID: "baseline-note", Project: "Fixture", To: "@baseline", Message: message, Options: []string{"continue", "pause"}}
	if _, err := StageNamed("baseline", request, now); err != nil {
		t.Fatal("BASELINE_STAGE_FAILED")
	}
	records, err := ListNamed()
	if err != nil || len(records) != 1 {
		t.Fatal("BASELINE_READBACK_FAILED")
	}
	o := records[0]
	if o.ID != request.ID || o.Name != binding.Name || o.Project != binding.Project || o.PreferenceKey != binding.PreferenceKey || o.Message != message || o.Outcome != OutcomeStored || len(o.Options) != 2 || o.Options[0] != "continue" || o.Options[1] != "pause" {
		t.Fatal("BASELINE_EXACT_PAYLOAD_NOT_STORED")
	}
}

func mailboxBaselineChild(t *testing.T, trace string) ([]byte, string, int) {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal("BASELINE_EXECUTABLE_UNAVAILABLE")
	}
	root := t.TempDir()
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal("BASELINE_PRIVATE_ROOT_FAILED")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, executable, "-test.run=^TestMailboxLockBaselineChild$", "-test.count=1")
	overrides := map[string]string{
		"COMMANDEM_MAILBOX_BASELINE_CHILD": "1",
		"COMMANDEM_TRACE_MAILBOX_LOCKS":    trace,
		"COMMANDEM_HOME":                   root,
		"COMMANDEM_SUPPORT_DIR":            root,
		"POLARIS_HOME":                     "",
		"POLARIS_SUPPORT_DIR":              "",
	}
	for _, item := range os.Environ() {
		key, _, _ := strings.Cut(item, "=")
		if _, replaced := overrides[key]; !replaced {
			command.Env = append(command.Env, item)
		}
	}
	for key, value := range overrides {
		command.Env = append(command.Env, key+"="+value)
	}
	var stdout, stderr bytes.Buffer
	command.Stdout, command.Stderr = &stdout, &stderr
	if err := command.Run(); err != nil {
		t.Fatal("BASELINE_PIPELINE_INVALID: actual storage child failed")
	}
	return stderr.Bytes(), root, command.Process.Pid
}

// Local schema prevents a compile failure from masquerading as semantic RED.
type mailboxBaselineObservation struct {
	SchemaVersion  int        `json:"schema_version"`
	ObservedAt     time.Time  `json:"observed_at"`
	AcquiredAt     *time.Time `json:"acquired_at,omitempty"`
	ReleasedAt     *time.Time `json:"released_at,omitempty"`
	Producer       string     `json:"producer"`
	PID            int        `json:"pid"`
	Store          string     `json:"store"`
	Operation      string     `json:"operation"`
	WaitNS         int64      `json:"wait_ns"`
	HoldNS         *int64     `json:"hold_ns,omitempty"`
	Attempts       int        `json:"attempts"`
	Acquire        string     `json:"acquire"`
	Release        string     `json:"release"`
	HoldLowerBound bool       `json:"hold_lower_bound"`
}

func TestMailboxLockBaselineEnabledRequiresTypedObservations(t *testing.T) {
	stderr, root, childPID := mailboxBaselineChild(t, "1")
	if len(bytes.TrimSpace(stderr)) == 0 {
		t.Fatal("MAILBOX_LOCK_OBSERVATION_MISSING: actual SetName and StageNamed stored the exact synthetic payload but emitted zero typed lock observations")
	}
	if bytes.Contains(stderr, []byte(root)) || bytes.Contains(stderr, []byte("synthetic baseline exact private payload")) {
		t.Fatal("MAILBOX_LOCK_BASELINE_PRIVATE_INPUT_LEAK")
	}
	lines := bytes.Split(bytes.TrimSpace(stderr), []byte("\n"))
	if len(lines) != 2 {
		t.Fatalf("MAILBOX_LOCK_OBSERVATION_COUNT: got=%d want=2", len(lines))
	}
	for i, line := range lines {
		prefix := []byte("commandem-mailbox-lock: ")
		if !bytes.HasPrefix(line, prefix) {
			t.Fatal("MAILBOX_LOCK_OBSERVATION_PREFIX_INVALID")
		}
		decoder := json.NewDecoder(bytes.NewReader(bytes.TrimPrefix(line, prefix)))
		decoder.DisallowUnknownFields()
		var o mailboxBaselineObservation
		if err := decoder.Decode(&o); err != nil {
			t.Fatal("MAILBOX_LOCK_OBSERVATION_SCHEMA_INVALID")
		}
		if err := decoder.Decode(new(any)); err != io.EOF {
			t.Fatal("MAILBOX_LOCK_OBSERVATION_TRAILING_DATA")
		}
		if o.SchemaVersion != 1 || o.Producer != "cli" || o.PID != childPID || o.Acquire != "acquired" || o.Release != "released" || o.Attempts < 1 || o.WaitNS < 0 || o.HoldNS == nil || *o.HoldNS < 0 || o.HoldLowerBound || o.ObservedAt.IsZero() || o.AcquiredAt == nil || o.AcquiredAt.IsZero() || o.ReleasedAt == nil || o.ReleasedAt.IsZero() {
			t.Fatal("MAILBOX_LOCK_OBSERVATION_FIELDS_INVALID")
		}
		if o.ObservedAt.Location() != time.UTC || o.AcquiredAt.Location() != time.UTC || o.ReleasedAt.Location() != time.UTC {
			t.Fatal("MAILBOX_LOCK_OBSERVATION_TIMESTAMPS_NOT_UTC")
		}
		if (i == 0 && (o.Store != "names" || o.Operation != "set_name")) || (i == 1 && (o.Store != "named_mailbox" || o.Operation != "stage_named")) {
			t.Fatal("MAILBOX_LOCK_OBSERVATION_OPERATION_INVALID")
		}
	}
}

func TestMailboxLockBaselineDisabledKeepsActualStorageHealthy(t *testing.T) {
	stderr, _, _ := mailboxBaselineChild(t, "0")
	if len(stderr) != 0 {
		t.Fatal("MAILBOX_LOCK_DISABLED_TRACE_EMITTED_OUTPUT")
	}
}
