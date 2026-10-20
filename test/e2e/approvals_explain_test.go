package e2e

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/approvalexplain"
	"github.com/CommandemAI/commandem/internal/interactionevents"
)

func explanationFixtureSnapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	result := map[string]string{}
	if err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		result[rel] = info.Mode().String()
		if info.Mode().IsRegular() {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			digest := sha256.Sum256(data)
			result[rel] += string(digest[:])
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return result
}

func runExplanationBinary(t *testing.T, home, override string, args ...string) (string, string, int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binPath, args...)
	cmd.Dir = home
	cmd.Env = append(baseEnv(home), "CFFIXED_USER_HOME="+home, "COMMANDEM_HOME="+override, "POLARIS_HOME=", "COMMANDEM_NO_ROADMAP_AUTOSYNC=1")
	cmd.WaitDelay = time.Second
	var out, errs strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &errs
	err := cmd.Run()
	if ctx.Err() != nil {
		t.Fatal("private explanation child exceeded its bound")
	}
	if exit, ok := err.(*exec.ExitError); ok {
		return out.String(), errs.String(), exit.ExitCode()
	}
	if err != nil {
		t.Fatal("private explanation child failed to start or drain")
	}
	return out.String(), errs.String(), 0
}

func TestApprovalsExplainBinaryReadOnly(t *testing.T) {
	t.Parallel()
	modes := []string{"override"}
	if runtime.GOOS == "darwin" {
		modes = append(modes, "legacy")
	}
	for _, mode := range modes {
		t.Run(mode, func(t *testing.T) {
			home := t.TempDir()
			state := filepath.Join(home, "private-state")
			override := state
			if mode == "legacy" {
				state = filepath.Join(home, "Library", "Application Support", "polaris")
				override = ""
			}
			abandoned := filepath.Join(state, "incognito", "abandoned-fixture")
			registry := filepath.Join(state, "approvals")
			for _, dir := range []string{abandoned, registry} {
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
			}
			event := interactionevents.Event{SchemaVersion: 1, ID: "PRIVATE_QUERY", ApprovalID: "PRIVATE_QUERY", Family: "approval", Stage: "expired", Outcome: "allow", Source: "timeout", Provider: "claude", ActionClass: "network", Producer: "go_proxy", Redaction: "content-free", ObservedAt: time.Now().UTC()}
			if err := event.Validate(); err != nil {
				t.Fatal("invalid private event fixture")
			}
			raw, err := json.Marshal(event)
			if err != nil {
				t.Fatal(err)
			}
			for name, data := range map[string][]byte{
				"interaction_go.jsonl": append(raw, '\n'),
				".env":                 []byte("COMMANDEM_EXPLAIN_PRIVATE_CANARY=PRIVATE_ENV\n"),
				"incognito/abandoned-fixture/tombstone.json": []byte(`{"schema_version":1,"id":"abandoned-fixture","pid":2147483647,"state":"active"}`),
				"approvals/dead.json":                        []byte(`{"id":"PRIVATE_QUERY","owner_pid":2147483647,"socket":"PRIVATE_SOCKET","nonce":"PRIVATE_NONCE","preview":"PRIVATE_PREVIEW"}`),
			} {
				if err := os.WriteFile(filepath.Join(state, name), data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			before := explanationFixtureSnapshot(t, home)
			out, errs, code := runExplanationBinary(t, home, override, "approvals", "--explain=PRIVATE_QUERY", "--json")
			var got approvalexplain.Explanation
			if code != 0 || errs != "" || json.Unmarshal([]byte(out), &got) != nil || got.Kind != "commandem.approval-explanation" {
				t.Fatalf("safe explanation missing: code=%d", code)
			}
			if runtime.GOOS == "darwin" || runtime.GOOS == "linux" {
				if got.State != "expired_allow" || got.MatchedRows != 1 {
					t.Fatal("recorded allowance lost or invented", got.State, got.MatchedRows)
				}
			} else if got.State != "unobserved" || !got.Incomplete {
				t.Fatal("unsupported reader invented an outcome")
			}
			if !strings.Contains(out, "Tool identity and browser ownership remain unknown.") || !strings.Contains(out, "not proof of a currently pending request") {
				t.Fatal("missing ownership and historical uncertainty")
			}
			for _, canary := range []string{"PRIVATE_QUERY", "PRIVATE_ENV", "PRIVATE_SOCKET", "PRIVATE_NONCE", "PRIVATE_PREVIEW", home} {
				if strings.Contains(out+errs, canary) {
					t.Fatal("private value leaked")
				}
			}
			if !reflect.DeepEqual(before, explanationFixtureSnapshot(t, home)) {
				t.Fatal("explanation changed private state, migration or abandoned recovery ran")
			}
		})
	}
}

func TestApprovalsExplainBinaryMalformedIsReadOnly(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{
		{"approvals", "--explain="}, {"approvals", "--explain"},
		{"approvals", "--explain=PRIVATE_QUERY", "--explain=PRIVATE_SECOND"},
		{"approvals", "--explain=PRIVATE_QUERY", "--unknown=PRIVATE_VALUE"},
		{"approvals", "--explain=PRIVATE_QUERY", "--all-workspaces"},
	} {
		home := t.TempDir()
		state := filepath.Join(home, "private-state")
		if err := os.MkdirAll(state, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(state, ".env"), []byte("COMMANDEM_EXPLAIN_PRIVATE_CANARY=PRIVATE_ENV\n"), 0600); err != nil {
			t.Fatal(err)
		}
		before := explanationFixtureSnapshot(t, home)
		out, errs, code := runExplanationBinary(t, home, state, args...)
		if code != 2 || out != "" || strings.TrimSpace(errs) != "commandem: invalid approval explanation invocation." {
			t.Fatalf("fixed refusal missing: code=%d", code)
		}
		if !reflect.DeepEqual(before, explanationFixtureSnapshot(t, home)) {
			t.Fatal("malformed explanation changed state")
		}
	}
}

func TestApprovalsExplainBinaryDefaultListCompatible(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	state := filepath.Join(home, "private-state")
	if err := os.MkdirAll(state, 0700); err != nil {
		t.Fatal(err)
	}
	out, errs, code := runExplanationBinary(t, home, state, "approvals", "--json")
	if code != 0 || strings.TrimSpace(out) != "[]" || errs != "" {
		t.Fatalf("ordinary list changed: code=%d", code)
	}
}
