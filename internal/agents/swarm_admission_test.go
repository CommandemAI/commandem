package agents

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// This regression fixture reuses the existing fakeTurnAgent JSONL mapper.
// The only child is /bin/sh with builtins; vendor binaries are tripwires.
type swarmAdmissionPipeAgent struct {
	fakeTurnAgent
	input *os.File
}

func (a *swarmAdmissionPipeAgent) Command(ctx context.Context, dir, resumeID, prompt, model, mode, effort string) *exec.Cmd {
	cmd := a.fakeTurnAgent.Command(ctx, dir, resumeID, prompt, model, mode, effort)
	cmd.Stdin = a.input
	return cmd
}

type swarmAdmissionResult struct {
	text string
	sid  string
	err  error
}

type swarmAdmissionTurn struct {
	agent       *swarmAdmissionPipeAgent
	reader      *os.File
	writer      *os.File
	cancel      context.CancelFunc
	started     chan struct{}
	message     chan string
	done        chan swarmAdmissionResult
	startCount  atomic.Int32
	releaseOnce sync.Once
	result      *swarmAdmissionResult // test goroutine only
	unattended  bool
}

func swarmAdmissionEnvironment(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	// The first admission must open its real lock sentinel, not exercise the
	// inherited missing-parent fallback before the first holder is written.
	if err := os.MkdirAll(filepath.Join(home, "support"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, "privacy-receipts"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_SWARM_FIXTURE_HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	t.Setenv("COMMANDEM_PRIVACY_RECEIPT_HOME", filepath.Join(home, "privacy-receipts"))
	t.Setenv("CODEX_HOME", filepath.Join(home, "codex"))
	t.Setenv("GEMINI_CLI_HOME", filepath.Join(home, "gemini"))
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_MAX_AGENTS", "")
	t.Setenv("COMMANDEM_MAX_AGENTS_PER_PROJECT", "")
	t.Setenv("COMMANDEM_NO_DOTENV", "1")
	t.Setenv("COMMANDEM_LANG", "en")
	tools := filepath.Join(home, "tools")
	if err := os.MkdirAll(tools, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"claude", "codex", "gemini", "ollama", "gh", "git", "curl", "wget", "open", "osascript", "launchctl"} {
		path := filepath.Join(tools, name)
		body := "#!/bin/sh\nprintf 'invoked\\n' >> \"$COMMANDEM_SWARM_FIXTURE_HOME/provider-called\"\nexit 97\n"
		if err := os.WriteFile(path, []byte(body), 0o700); err != nil {
			t.Fatal(err)
		}
		if name == "claude" || name == "codex" || name == "gemini" {
			t.Setenv("COMMANDEM_"+strings.ToUpper(name)+"_BIN", path)
		}
	}
	// sh and ps are the fixture shell and existing process-identity diagnostic.
	t.Setenv("PATH", tools+string(os.PathListSeparator)+"/usr/bin"+string(os.PathListSeparator)+"/bin")
	return home
}

func swarmAdmissionWorkingDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	body := "name = \"swarm-admission-fixture\"\nforge = \"none\"\n[privacy]\nclassification = \"public\"\n"
	if err := os.WriteFile(filepath.Join(dir, "commandem.toml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func swarmAdmissionLaunch(t *testing.T, provider, dir string, unattended bool) *swarmAdmissionTurn {
	t.Helper()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	turn := &swarmAdmissionTurn{
		reader: reader, writer: writer, cancel: cancel,
		started: make(chan struct{}), message: make(chan string, 1),
		done: make(chan swarmAdmissionResult, 1), unattended: unattended,
	}
	turn.agent = &swarmAdmissionPipeAgent{
		fakeTurnAgent: fakeTurnAgent{name: provider, script: `
printf '%s\n' "{\"T\":\"msg\",\"Text\":\"marker=${COMMANDEM_AGENT_RUN:-unset}\"}"
IFS= read -r fixture_release
printf '%s\n' '{"T":"result","Sid":"fixture-session"}'
`},
		input: reader,
	}
	ctx = WithProviderRequestWriteHook(ctx, func() error {
		if turn.startCount.Add(1) == 1 {
			close(turn.started) // callback follows successful actual cmd.Start
		}
		return nil
	})
	t.Cleanup(func() {
		turn.release()
		turn.cancel()
		_ = turn.reader.Close()
		_ = turn.writer.Close()
		if turn.result == nil {
			select {
			case result := <-turn.done:
				turn.result = &result
			case <-time.After(7 * time.Second):
				t.Error("instrument_invalid: owned fixture turn failed to drain after cancellation")
			}
		}
	})
	go func() {
		var result swarmAdmissionResult
		if unattended {
			result.text, result.sid, _, result.err = UnattendedTurn(ctx, turn.agent,
				"swarm-admission-fixture", dir, "", "", "local fixture task", "")
		} else {
			var text strings.Builder
			result.sid, result.err = runAgentTurn(ctx, turn.agent,
				ChatOpts{Project: "swarm-admission-fixture", WorkingDir: dir, Mode: "plan",
					Unattended: false, InteractiveApproval: false}, "", "local fixture task",
				func(event ChatEvent) {
					if event.Event == "message" && event.Role == "assistant" {
						text.WriteString(event.Text)
						select {
						case turn.message <- event.Text:
						default:
						}
					}
				})
			result.text = text.String()
		}
		turn.done <- result
	}()
	return turn
}

func (turn *swarmAdmissionTurn) release() {
	turn.releaseOnce.Do(func() {
		_, _ = io.WriteString(turn.writer, "fixture-release\n")
		_ = turn.writer.Close()
	})
}

func (turn *swarmAdmissionTurn) requireStarted(t *testing.T) {
	t.Helper()
	select {
	case <-turn.started:
	case result := <-turn.done:
		turn.result = &result
		t.Fatalf("instrument_invalid: first fixture refused before child start: %v", result.err)
	case <-time.After(3 * time.Second):
		t.Fatal("instrument_invalid: fixture child start was not witnessed")
	}
}

func (turn *swarmAdmissionTurn) finish(t *testing.T, expectSuccess bool) {
	t.Helper()
	turn.release()
	if turn.result == nil {
		select {
		case result := <-turn.done:
			turn.result = &result
		case <-time.After(3 * time.Second):
			turn.cancel()
			t.Error("instrument_invalid: released fixture did not finish within bound")
			return
		}
	}
	if !expectSuccess {
		return
	}
	if turn.result.err != nil || turn.result.sid != "fixture-session" || turn.startCount.Load() != 1 {
		t.Errorf("instrument_invalid: healthy fake turn failed: sid=%q starts=%d err=%v",
			turn.result.sid, turn.startCount.Load(), turn.result.err)
	}
	wantMarker := "marker=unset"
	if turn.unattended {
		wantMarker = "marker=1"
		if turn.agent.gotMode != UnattendedAgentMode {
			t.Errorf("instrument_invalid: unattended mode=%q want=%q", turn.agent.gotMode, UnattendedAgentMode)
		}
	}
	if turn.result.text != wantMarker {
		t.Errorf("instrument_invalid: child treatment=%q want=%q", turn.result.text, wantMarker)
	}
}

func swarmAdmissionHolders(t *testing.T) []holder {
	t.Helper()
	var result []holder
	if err := withFileLock(LockPath(), func() {
		result = readLiveHolders(LockPath())
	}); err != nil {
		t.Fatal(err)
	}
	for _, entry := range result {
		t.Logf("held_fixture task=%q key=%q pid_is_test=%t", entry.Task, entry.Key, entry.PID == os.Getpid())
	}
	return result
}

func swarmAdmissionNoProvider(t *testing.T, home string) {
	t.Helper()
	if _, err := os.Lstat(filepath.Join(home, "provider-called")); !os.IsNotExist(err) {
		t.Errorf("instrument_invalid: a provider/tool tripwire was invoked: %v", err)
	}
}

func TestSwarmAdmissionSeparatesWatchedAndUnattendedTurns(t *testing.T) {
	t.Run("tripwire_discriminates", func(t *testing.T) {
		home := swarmAdmissionEnvironment(t)
		cmd := exec.Command(filepath.Join(home, "tools", "codex"))
		err := cmd.Run()
		var exit *exec.ExitError
		raw, readErr := os.ReadFile(filepath.Join(home, "provider-called"))
		if !errors.As(err, &exit) || exit.ExitCode() != 97 || readErr != nil || string(raw) != "invoked\n" {
			t.Fatalf("instrument_invalid: fake tripwire did not discriminate: run=%v read=%v", err, readErr)
		}
	})

	t.Run("pipe_lifecycle", func(t *testing.T) {
		home := swarmAdmissionEnvironment(t)
		turn := swarmAdmissionLaunch(t, "codex", swarmAdmissionWorkingDir(t), false)
		turn.requireStarted(t)
		select {
		case marker := <-turn.message:
			if marker != "marker=unset" {
				t.Errorf("instrument_invalid: watching child marker=%q", marker)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("instrument_invalid: actual pipe-held child message not delivered")
		}
		select {
		case result := <-turn.done:
			turn.result = &result
			t.Error("instrument_invalid: child completed before pipe release")
		default:
		}
		if got := len(swarmAdmissionHolders(t)); got != 1 {
			t.Errorf("instrument_invalid: held turn ledger=%d want1", got)
		}
		turn.finish(t, true)
		if got := len(swarmAdmissionHolders(t)); got != 0 {
			t.Errorf("instrument_invalid: final fixture ledger=%d want0", got)
		}
		swarmAdmissionNoProvider(t, home)
	})

	cases := []struct {
		name              string
		firstUnattended   bool
		secondUnattended  bool
		distinctDirs      bool
		perProject        string
		global            string
		wantBlocked       bool
		wantGlobalRefusal bool
	}{
		{"watched_coexist", false, false, false, "", "", false, false},
		{"unattended_distinct_dirs", true, true, true, "", "", false, false},
		{"explicit_project_one", true, true, false, "1", "", true, false},
		{"explicit_global_one", true, true, true, "", "1", true, true},
		{"default_unattended_same_dir", true, true, false, "", "", true, false},
		{"default_watched_then_unattended", false, true, false, "", "", true, false},
		{"default_unattended_then_watched", true, false, false, "", "", true, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			home := swarmAdmissionEnvironment(t)
			t.Setenv("COMMANDEM_MAX_AGENTS_PER_PROJECT", c.perProject)
			t.Setenv("COMMANDEM_MAX_AGENTS", c.global)
			firstDir := swarmAdmissionWorkingDir(t)
			secondDir := firstDir
			if c.distinctDirs {
				secondDir = swarmAdmissionWorkingDir(t)
			}
			first := swarmAdmissionLaunch(t, "codex", firstDir, c.firstUnattended)
			first.requireStarted(t)
			if got := len(swarmAdmissionHolders(t)); got != 1 {
				t.Fatalf("instrument_invalid: first admission ledger=%d want1", got)
			}
			second := swarmAdmissionLaunch(t, "gemini", secondDir, c.secondUnattended)
			secondStarted := false
			secondRefused := false
			select {
			case <-second.started:
				secondStarted = true
			case result := <-second.done:
				second.result = &result
				var busy *ErrBusy
				secondRefused = errors.As(result.err, &busy)
				if !secondRefused || busy.Global != c.wantGlobalRefusal || busy.Limit != 1 || second.startCount.Load() != 0 {
					t.Errorf("instrument_invalid: refusal is not expected admission cause: err=%v", result.err)
				}
			case <-time.After(3 * time.Second):
				t.Error("instrument_invalid: second fixture produced neither start nor refusal")
			}
			t.Logf("admission_verdict want_blocked=%t second_started=%t second_busy=%t", c.wantBlocked, secondStarted, secondRefused)
			if c.wantBlocked {
				if secondStarted || !secondRefused {
					t.Error("intended_singleflight_violation: second turn started while same-dir unattended or explicit capped holder remained active")
				}
			} else if !secondStarted || secondRefused {
				t.Error("positive_control_failure: allowed fixture concurrency did not start")
			}
			wantHeld := 1
			if secondStarted {
				wantHeld = 2
			}
			if got := len(swarmAdmissionHolders(t)); got != wantHeld {
				t.Errorf("instrument_invalid: witnessed held ledger=%d want%d", got, wantHeld)
			}
			// All verdicts precede release. Same-PID/same-dir release removes
			// every such holder, so this does NOT certify per-holder retirement.
			first.release()
			second.release()
			first.finish(t, true)
			second.finish(t, secondStarted)
			if got := len(swarmAdmissionHolders(t)); got != 0 {
				t.Errorf("instrument_invalid: drained fixture ledger=%d want0", got)
			}
			swarmAdmissionNoProvider(t, home)
		})
	}
}
