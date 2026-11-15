package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/policy"
)

func inactiveGrantCLIHome(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	t.Setenv("COMMANDEM_NO_DOTENV", "1")
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
}

// Synchronous, nonparallel cmdPolicy entry; no provider, subprocess or real
// policy writer is invoked. Both bounded pipe readers join through EOF.
func inactiveGrantCaptureCLI(t *testing.T, jsonOut bool, revoke string) (int, string, string) {
	t.Helper()
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		outR.Close()
		outW.Close()
		t.Fatal(err)
	}
	previousOut, previousErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = outW, errW
	defer func() {
		os.Stdout, os.Stderr = previousOut, previousErr
		outW.Close()
		errW.Close()
		outR.Close()
		errR.Close()
	}()
	type captured struct {
		b   []byte
		err error
	}
	read := func(r *os.File) <-chan captured {
		done := make(chan captured, 1)
		go func() { b, err := io.ReadAll(io.LimitReader(r, 64*1024)); done <- captured{b, err} }()
		return done
	}
	outDone, errDone := read(outR), read(errR)
	cmd := &cobra.Command{}
	cmd.Flags().Bool("json", jsonOut, "")
	cmd.Flags().Bool("primary", false, "")
	cmd.Flags().String("revoke", revoke, "")
	code := cmdPolicy(cmd, []string{"grants"})
	outW.Close()
	errW.Close()
	os.Stdout, os.Stderr = previousOut, previousErr
	join := func(done <-chan captured, r *os.File) string {
		select {
		case got := <-done:
			if got.err != nil || len(got.b) >= 64*1024 {
				t.Fatalf("INSTRUMENT_INVALID: CLI stream error or byte bound: bytes=%d err=%v", len(got.b), got.err)
			}
			return string(got.b)
		case <-time.After(2 * time.Second):
			r.Close()
			select {
			case <-done:
			case <-time.After(2 * time.Second):
				t.Error("INSTRUMENT_INVALID: CLI stream reader did not join after owned close")
			}
			t.Fatal("INSTRUMENT_INVALID: CLI stream did not reach EOF")
			return ""
		}
	}
	return code, join(outDone, outR), join(errDone, errR)
}

func inactiveGrantCLISeed(t *testing.T, actions []policy.GrantAction) policy.Grant {
	t.Helper()
	if err := policy.AddGrant("synthetic-project", "synthetic-conversation", "synthetic", "session", actions); err != nil {
		t.Fatal(err)
	}
	doc, err := policy.ReadGrants()
	if err != nil || len(doc.Grants) == 0 {
		t.Fatalf("seed readback: %+v %v", doc, err)
	}
	return doc.Grants[len(doc.Grants)-1]
}

func inactiveGrantCLIBytes(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile(policy.GrantsPath())
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestPolicyGrantsInactiveLabelsDescribeActualRecordWithoutTouch(t *testing.T) {
	command := func(s string) policy.GrantAction {
		return policy.GrantAction{Kind: "command", Resource: s, Directory: "."}
	}
	for _, tc := range []struct {
		name     string
		actions  []policy.GrantAction
		inactive bool
	}{
		{"raw_floor", []policy.GrantAction{command("ssh fixture-host")}, true},
		{"wrapped_floor", []policy.GrantAction{command("sh -c 'ssh fixture-host'")}, true},
		{"late_floor", []policy.GrantAction{command("printf synthetic && ssh fixture-host")}, true},
		{"mixed_ordinary_plus_floor", []policy.GrantAction{command("printf synthetic"), command("ssh fixture-host")}, true},
		{"ordinary", []policy.GrantAction{command("printf synthetic")}, false},
		{"elevated_session", []policy.GrantAction{command("git push origin main")}, false},
		{"ordinary_broad_shell_prefix", []policy.GrantAction{command("sh")}, false},
		{"file_path_is_data", []policy.GrantAction{{Kind: "file.write", Resource: "ssh fixture-host"}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			inactiveGrantCLIHome(t)
			seed := inactiveGrantCLISeed(t, tc.actions)
			if agents.SharedGrantReusable(seed) == tc.inactive || seed.LastUsedAt != nil {
				t.Fatalf("INSTRUMENT_INVALID: actual classification/seed mismatch: %+v", seed)
			}
			before := inactiveGrantCLIBytes(t)
			code, output, stderr := inactiveGrantCaptureCLI(t, false, "")
			if code != 0 || stderr != "" || !strings.Contains(output, seed.ID) {
				t.Fatalf("grants listing failed: code=%d stdout=%q stderr=%q", code, output, stderr)
			}
			label := "Inactive: this saved permission includes a hard-guardrail command. Request a fresh approval or revoke it."
			wantLabels := 0
			if tc.inactive {
				wantLabels = 1
			}
			if strings.Count(output, label) != wantLabels {
				t.Errorf("INACTIVE_LABEL_DID_NOT_DESCRIBE_ACTUAL_STORED_RECORD: output=%q", output)
			}
			for _, action := range tc.actions {
				if !strings.Contains(output, action.Kind+": "+action.Resource) {
					t.Errorf("LISTING_HID_SAVED_ACTION: %+v", action)
				}
			}
			if !bytes.Equal(before, inactiveGrantCLIBytes(t)) {
				t.Error("READ_ONLY_LISTING_REWROTE_OR_STAMPED_RECORD")
			}
			code, rawJSON, stderr := inactiveGrantCaptureCLI(t, true, "")
			var got policy.GrantDoc
			if code != 0 || stderr != "" || json.Unmarshal([]byte(rawJSON), &got) != nil || len(got.Grants) != 1 || !reflect.DeepEqual(got.Grants[0], seed) {
				t.Errorf("FROZEN_JSON_RECORD_CHANGED: code=%d output=%q stderr=%q", code, rawJSON, stderr)
			}
			// The existing JSON output is the unannotated GrantDoc, byte-for-byte
			// after its one print newline. Text-only labels never enter wire data.
			if !bytes.Equal(bytes.TrimSpace([]byte(rawJSON)), bytes.TrimSpace(before)) || !bytes.Equal(before, inactiveGrantCLIBytes(t)) {
				t.Error("JSON_LISTING_ALTERED_FROZEN_SHAPE_OR_DISK_BYTES")
			}
		})
	}
}

func TestPolicyGrantsInactiveRecordRemainsListableAndRevocable(t *testing.T) {
	inactiveGrantCLIHome(t)
	inactive := inactiveGrantCLISeed(t, []policy.GrantAction{{Kind: "command", Resource: "sh -c 'ssh fixture-host'", Directory: "."}})
	ordinary := inactiveGrantCLISeed(t, []policy.GrantAction{{Kind: "command", Resource: "printf keep-this-record", Directory: "."}})
	code, out, stderr := inactiveGrantCaptureCLI(t, true, inactive.ID)
	var listed policy.GrantDoc
	if code != 0 || stderr != "" || json.Unmarshal([]byte(out), &listed) != nil || len(listed.Grants) != 1 || !reflect.DeepEqual(listed.Grants[0], ordinary) {
		t.Fatalf("INACTIVE_REVOKE_FAILED_OR_TOUCHED_UNRELATED: code=%d stdout=%q stderr=%q", code, out, stderr)
	}
	before := inactiveGrantCLIBytes(t)
	code, out, stderr = inactiveGrantCaptureCLI(t, true, inactive.ID)
	if code == 0 || out != "" || !strings.Contains(stderr, "commandem: permission grant not found") || !bytes.Equal(before, inactiveGrantCLIBytes(t)) {
		t.Errorf("REPEATED_REVOKE_FALSE_SUCCESS_OR_WRITE: code=%d stdout=%q stderr=%q", code, out, stderr)
	}
}
