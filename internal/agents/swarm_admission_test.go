package agents

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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
	// Keep the fixture hermetic: a developer's configured key would reroute
	// Gemini through a throwaway home (geminikeyhome.go).
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("GOOGLE_AI_STUDIO_API_KEY", "")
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
				ChatOpts{Project: "swarm-admission-fixture", WorkingDir: dir, Mode: "default",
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

type swarmAdmissionGraceObservation struct {
	progress chan struct{}
	waits    atomic.Int32
	emitted  atomic.Int32
	micros   chan int64
}

// Registered before launch: its restore runs after both owned turn cleanups.
// The actual production wait is retained, not replaced with an immediate return.
func swarmAdmissionObserveGrace(t *testing.T) *swarmAdmissionGraceObservation {
	t.Helper()
	witness := &swarmAdmissionGraceObservation{
		progress: make(chan struct{}, 16), micros: make(chan int64, 16),
	}
	previous := agentTurnSlotGraceWait
	agentTurnSlotGraceWait = func(ctx context.Context) bool {
		began := time.Now()
		completed := previous(ctx)
		if completed {
			witness.waits.Add(1)
			select {
			case witness.micros <- time.Since(began).Microseconds():
			default:
			}
			select {
			case witness.progress <- struct{}{}:
				witness.emitted.Add(1)
			default:
			}
		}
		return completed
	}
	t.Cleanup(func() { agentTurnSlotGraceWait = previous })
	return witness
}

func swarmAdmissionObserveSecond(turn *swarmAdmissionTurn, progress <-chan struct{}) (started, refused, stalled bool, observed int) {
	timer := time.NewTimer(3 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-turn.started:
			return true, false, false, observed
		case result := <-turn.done:
			turn.result = &result
			var busy *ErrBusy
			// All wait callbacks precede the turn result. Drain any last event
			// whose arrival raced selection of the already completed result.
			for {
				select {
				case <-progress:
					observed++
				default:
					return false, errors.As(result.err, &busy), false, observed
				}
			}
		case <-progress:
			observed++
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer.Reset(3 * time.Second)
		case <-timer.C:
			return false, false, true, observed
		}
	}
}

func swarmAdmissionRequireGrace(t *testing.T, witness *swarmAdmissionGraceObservation, observed, want int) {
	t.Helper()
	if int(witness.waits.Load()) != want {
		t.Errorf("instrument_invalid: completed grace waits=%d want%d", witness.waits.Load(), want)
	}
	if int(witness.emitted.Load()) != want || observed != want {
		t.Errorf("intended_progress_delivery_failure: emitted=%d observed=%d want%d", witness.emitted.Load(), observed, want)
	}
	for i := 0; i < int(witness.waits.Load()); i++ {
		select {
		case elapsed := <-witness.micros:
			if elapsed < 150000 {
				t.Errorf("instrument_invalid: actual grace wait=%dus below150000us", elapsed)
			}
		default:
			t.Error("instrument_invalid: completed grace wait duration missing")
		}
	}
}

// Keep the first holder in place while observing this SAME late attempt. A
// missing final result is an invalid instrument, never admission evidence.
func swarmAdmissionDrainLateResult(t *testing.T, turn *swarmAdmissionTurn) {
	t.Helper()
	select {
	case result := <-turn.done:
		turn.result = &result
	case <-time.After(4 * time.Second):
		t.Fatal("instrument_invalid: same late attempt did not finish within fixture context")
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
			grace := swarmAdmissionObserveGrace(t)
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
			secondStarted, secondRefused, stalled, observedProgress := swarmAdmissionObserveSecond(second, grace.progress)
			if stalled {
				swarmAdmissionDrainLateResult(t, second)
				secondStarted = second.startCount.Load() != 0
				var busy *ErrBusy
				secondRefused = errors.As(second.result.err, &busy)
			}
			global, limit := false, 0
			if second.result != nil {
				var busy *ErrBusy
				errors.As(second.result.err, &busy)
				if busy != nil {
					global, limit = busy.Global, busy.Limit
				}
				if !secondRefused || busy.Global != c.wantGlobalRefusal || busy.Limit != 1 || second.startCount.Load() != 0 {
					t.Errorf("instrument_invalid: refusal is not expected admission cause: err=%v", second.result.err)
				}
			}
			if stalled {
				t.Error("intended_progress_observation_failure: shared observer expired before the same attempt's final result")
			}
			t.Logf("admission_verdict want_blocked=%t second_started=%t second_busy=%t final_global=%t final_limit=%d grace_waits=%d emitted=%d observed=%d late_drain=%t", c.wantBlocked, secondStarted, secondRefused, global, limit, grace.waits.Load(), grace.emitted.Load(), observedProgress, stalled)
			if c.wantBlocked {
				if secondStarted {
					t.Error("intended_singleflight_violation: second turn started while same-dir unattended or explicit capped holder remained active")
				} else if !secondRefused {
					t.Error("instrument_invalid: blocked attempt has no typed busy refusal")
				}
			} else if !secondStarted || secondRefused {
				t.Error("positive_control_failure: allowed fixture concurrency did not start")
			}
			wantProgress := 0
			if c.wantBlocked && !c.wantGlobalRefusal {
				wantProgress = 12
			}
			swarmAdmissionRequireGrace(t, grace, observedProgress, wantProgress)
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

// Synthetic identity delay distinguishes a correct late busy refusal from an
// actual second-child admission. The corrected total-budget baseline qualified;
// the current progress treatment retains every actual production wait.
func TestSwarmAdmissionDelayedIdentityProgress(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("local identity wrapper requires Unix ps and sleep")
	}
	for _, c := range []struct {
		name    string
		blocked bool
		global  bool
	}{
		{"watched_healthy", false, false},
		{"global_refusal", true, true},
		{"project_refusal_after_progress", true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			home := swarmAdmissionEnvironment(t)
			// Every request is fixed-shaped, goes to the real system identity
			// observer, and records a completed delay. No provider is launched.
			t.Setenv("COMMANDEM_SWARM_IDENTITY_PID", fmt.Sprint(os.Getpid()))
			body := `#!/bin/sh
if [ "$#" -ne 4 ] || [ "$1" != '-p' ] || [ "$2" != "$COMMANDEM_SWARM_IDENTITY_PID" ] || [ "$3" != '-o' ] || [ "$4" != 'lstart=' ]; then
  printf 'invalid\n' >> "$COMMANDEM_SWARM_FIXTURE_HOME/identity-delay"
  exit 98
fi
printf 'begin\n' >> "$COMMANDEM_SWARM_FIXTURE_HOME/identity-delay"
/bin/sleep 0.120 || exit 98
/bin/ps "$@"
result=$?
printf 'end\n' >> "$COMMANDEM_SWARM_FIXTURE_HOME/identity-delay"
exit "$result"
`
			if err := os.WriteFile(filepath.Join(home, "tools", "ps"), []byte(body), 0o700); err != nil {
				t.Fatal(err)
			}
			original, err := exec.Command("/bin/ps", "-p", fmt.Sprint(os.Getpid()), "-o", "lstart=").Output()
			if err != nil || strings.TrimSpace(string(original)) == "" {
				t.Fatal("instrument_invalid: direct self identity unavailable")
			}
			if got := ProcLstart(os.Getpid()); got != strings.TrimSpace(string(original)) {
				t.Fatal("instrument_invalid: delayed identity changed the real self observation")
			}
			if c.global {
				t.Setenv("COMMANDEM_MAX_AGENTS", "1")
			}
			grace := swarmAdmissionObserveGrace(t)
			dir := swarmAdmissionWorkingDir(t)
			first := swarmAdmissionLaunch(t, "codex", dir, c.blocked)
			first.requireStarted(t)
			before, beforeErr := os.ReadFile(filepath.Join(home, "identity-delay"))
			if beforeErr != nil || string(before) != "begin\nend\nbegin\nend\n" {
				t.Fatal("instrument_invalid: self calibration and first acquisition were not delivered exactly")
			}
			secondDir := dir
			if c.global {
				// A shared key would hit the per-project cap BEFORE the global
				// cap; the original matrix also isolates global via distinct keys.
				secondDir = swarmAdmissionWorkingDir(t)
			}
			second := swarmAdmissionLaunch(t, "gemini", secondDir, false)
			began := time.Now()
			started, refused, stalled, observedProgress := swarmAdmissionObserveSecond(second, grace.progress)
			// Drain the SAME attempt while the first holder is still held. A
			// later correct refusal is the independent mechanism witness.
			if stalled {
				swarmAdmissionDrainLateResult(t, second)
			}
			var busy *ErrBusy
			finalRefusal := second.result != nil && errors.As(second.result.err, &busy)
			if c.blocked && (!finalRefusal || busy.Global != c.global || busy.Limit != 1 || second.startCount.Load() != 0) {
				global, limit := false, 0
				if busy != nil {
					global, limit = busy.Global, busy.Limit
				}
				t.Fatalf("instrument_invalid: expected typed refusal not delivered: started=%t busy=%t global=%t limit=%d starts=%d", started, finalRefusal, global, limit, second.startCount.Load())
			}
			if !c.blocked && (!started || refused || stalled || second.startCount.Load() != 1) {
				t.Fatal("positive_control_failure: healthy watched child was not admitted")
			}
			raw, readErr := os.ReadFile(filepath.Join(home, "identity-delay"))
			begins, ends := strings.Count(string(raw), "begin\n"), strings.Count(string(raw), "end\n")
			// Observed before either release: one known held identity is read
			// once for global busy, twice for healthy admission (read + store),
			// and on thirteen attempts for non-global busy. The two pre-second
			// calls above are independently bounded and not retry evidence.
			wantQueries := 4
			if c.global {
				wantQueries = 3
			} else if c.blocked {
				wantQueries = 15
			}
			if readErr != nil || begins != wantQueries || ends != wantQueries || strings.Contains(string(raw), "invalid") {
				t.Fatalf("instrument_invalid: identity delay delivery missing or unfinished: begins=%d ends=%d want=%d", begins, ends, wantQueries)
			}
			t.Logf("delay_delivery completed=%d elapsed=%s observation_stalled=%t final_busy=%t actual_second_starts=%d grace_waits=%d emitted=%d observed=%d", ends, time.Since(began), stalled, finalRefusal, second.startCount.Load(), grace.waits.Load(), grace.emitted.Load(), observedProgress)
			if stalled {
				t.Error("intended_total_budget_failure: correct typed refusal arrived after shared three-second observation")
			}
			wantProgress := 0
			if c.blocked && !c.global {
				wantProgress = 12
			}
			swarmAdmissionRequireGrace(t, grace, observedProgress, wantProgress)
			first.release()
			second.release()
			first.finish(t, true)
			second.finish(t, started)
			swarmAdmissionNoProvider(t, home)
		})
	}
}
