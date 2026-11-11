package agents

// EXTERNAL UNRUN DRAFT. Existing-API expected-GREEN equivalence controls,
// not a claim that the declaration is implemented or native behavior tested.
import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// Embedding retains the existing agent event mapper. Command construction is
// an explicit sentinel; empty input must never need a vendor command at all.
type noticeEquivalenceNoTurnAgent struct {
	antigravityAgent
	name  string
	calls int
}

func (a *noticeEquivalenceNoTurnAgent) Name() string { return a.name }
func (a *noticeEquivalenceNoTurnAgent) Command(context.Context, string, string, string, string, string, string) *exec.Cmd {
	a.calls++
	panic("NOTICE_EQUIVALENCE_UNEXPECTED_TURN_COMMAND")
}

func TestAntigravityNoticeExistingAPIEquivalence(t *testing.T) {
	// Independent literals for the reviewed per-mode disclosure, shared by both APIs.
	const native = "Antigravity uses native permissions with the terminal sandbox enabled. Headless calls needing approval are denied; native Accept edits can apply edits automatically. Commandem approval cards and shared grants are unavailable. Plan is separate: Commandem's own gate enforces it."
	const hook = "Antigravity approvals use a PreToolUse hook in .agents/hooks.json with native permissions delegated to Commandem. Known read tools pass automatically. Default asks about writes, commands and other tools unless an eligible shared grant applies. Accept edits auto-approves only resolved mapped edits inside the workspace; outside, missing or unresolvable targets ask once without grants. Full access ordinary calls auto-approve, including unknown non-floor tools. Protected gate controls and unclassifiable shell execution require a one-call decision, without reusable or saved grants, in every hooked mode. Recognized hard-floor commands are denied before grants with no override: this is best effort by name, not an OS boundary. Plan uses a separate card-less read-only gate that denies every write and unclassified command. Native hook failure, reload behavior, scripts and path races remain outside that guarantee."
	const plan = "Antigravity Plan is read-only, enforced by Commandem's own PreToolUse gate, not by Antigravity's native plan flag (inert while slash commands are disabled). The gate denies every file write, edit and notebook edit, every shell command not recognized as read-only (only a literal git status with plain output flags, or command -v; any env prefix, wrapper, redirect or config override is denied) and every unrecognized or state-changing tool; read-only tools pass with no card. The native terminal sandbox stays on as a second layer. Writes to the hook config .agents/hooks.json are denied in every mode. This is a lexical guard, not an OS boundary or a proof that no command executes code: scripts, repository config already on disk, native hook failure or reload behavior, and anything the hook is not sent, remain outside that guarantee."
	const full = "Antigravity Full access is active: its native --dangerously-skip-permissions mode auto-approves every tool and disables the terminal sandbox. Live approval cards and shared project grants are unavailable."
	cases := []struct {
		name     string
		mode     string
		watching bool
		agentRun string
		identity string
		want     string
	}{
		{"default-unwatched-native", "default", false, "", "antigravity", native},
		{"accept-edits-unwatched-native", "acceptEdits", false, "", "antigravity", native},
		{"bypass-unwatched-full", "bypassPermissions", false, "", "antigravity", full},
		{"default-watched-hook", "default", true, "", "antigravity", hook},
		{"accept-edits-watched-hook", "acceptEdits", true, "", "antigravity", hook},
		{"hook-priority-over-bypass", "bypassPermissions", true, "", "antigravity", hook},
		{"plan-watched-gate", "plan", true, "", "antigravity", plan},
		{"agent-run-default-native", "default", true, "1", "antigravity", native},
		{"agent-run-bypass-full", "bypassPermissions", true, "1", "antigravity", full},
		{"agent-run-plan-gate", "plan", true, "1", "antigravity", plan},
		{"unrelated-agent-no-notice", "default", false, "", "owned-unrelated-fixture", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			for _, dir := range []string{root, filepath.Join(root, "home"), filepath.Join(root, "support"), filepath.Join(root, "config"), filepath.Join(root, "cache"), filepath.Join(root, "data")} {
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatalf("INSTRUMENT_INVALID private directory: %v", err)
				}
			}
			for k, v := range map[string]string{
				"HOME": filepath.Join(root, "home"), "USERPROFILE": filepath.Join(root, "home"),
				"COMMANDEM_HOME": filepath.Join(root, "support"), "POLARIS_HOME": "",
				"XDG_CONFIG_HOME": filepath.Join(root, "config"), "XDG_CACHE_HOME": filepath.Join(root, "cache"),
				"XDG_DATA_HOME": filepath.Join(root, "data"), "COMMANDEM_AGENT_RUN": tc.agentRun,
				"COMMANDEM_PLUGIN": "",
			} {
				t.Setenv(k, v)
			}
			a := &noticeEquivalenceNoTurnAgent{name: tc.identity}
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			var out bytes.Buffer
			err := ChatViaAgent(ctx, a, ChatOpts{Project: "OwnedNoticeEquivalence", WorkingDir: root, Mode: tc.mode, InteractiveApproval: tc.watching, NoSeed: true}, bytes.NewReader(nil), &out)
			if err != nil {
				t.Fatalf("INSTRUMENT_INVALID public entrypoint: %v", err)
			}
			if contextErr := ctx.Err(); contextErr != nil {
				t.Fatalf("INSTRUMENT_INVALID context after entrypoint: %v", contextErr)
			}
			if a.calls != 0 {
				t.Fatal("NOTICE_EQUIVALENCE_UNEXPECTED_TURN_COMMAND")
			}
			dec := json.NewDecoder(bytes.NewReader(out.Bytes()))
			index, hello, notices, ready := 0, -1, 0, 0
			for {
				var event ChatEvent
				err := dec.Decode(&event)
				if errors.Is(err, io.EOF) {
					break
				}
				if err != nil {
					t.Fatalf("INSTRUMENT_INVALID NDJSON: %v", err)
				}
				switch event.Event {
				case "hello", "notice":
				case "ready":
					ready++
					if hello < 0 {
						t.Fatal("INSTRUMENT_INVALID ready before hello")
					}
				default:
					t.Fatalf("INSTRUMENT_INVALID unexpected zero-turn event: %s", event.Event)
				}
				if event.Event == "hello" {
					if hello != -1 {
						t.Fatal("NOTICE_EQUIVALENCE_DUPLICATE_HELLO")
					}
					hello = index
				}
				if event.Event == "notice" {
					notices++
					if event.Text != tc.want {
						t.Fatalf("NOTICE_EQUIVALENCE_TEXT_CHANGED: got %q want %q", event.Text, tc.want)
					}
					if hello != -1 {
						t.Fatal("NOTICE_EQUIVALENCE_ORDER_CHANGED")
					}
				}
				index++
			}
			wantCount := 1
			if tc.want == "" {
				wantCount = 0
			}
			if hello < 0 || ready != 1 || notices != wantCount {
				t.Fatalf("NOTICE_EQUIVALENCE_CARDINALITY_CHANGED: hello=%d ready=%d notices=%d want=%d", hello, ready, notices, wantCount)
			}
			t.Logf("NOTICE_EQUIVALENCE_OBSERVATION case=%s notice_count=%d hello_index=%d ready_count=%d command_calls=%d", tc.name, notices, hello, ready, a.calls)
		})
	}
}
