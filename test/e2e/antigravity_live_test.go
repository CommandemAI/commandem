//go:build !windows

package e2e

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/sources/antigravity"
	"github.com/CommandemAI/commandem/internal/store"
)

// This draft is runnable only after the owner approves this exact revision,
// its limit (5 or 6 invocations), and the same-sandbox C1 control.
const canaryAmendment = "0ec48f445e51bc4bf24890169cb2c8feb6bf837b69cea0a36716d86a1d1238b9"
const canaryTimeout = 180 * time.Second
const fixtureModel = "fixture-cheapest"

type canaryTurn struct {
	label, prompt, mode, resume string
}

type canaryAnswer struct {
	session, reply string
	events         []agents.ChatEvent
}

type canaryChat struct {
	t                                 *testing.T
	repo, home, processCommand, model string
	budget                            canaryBudget
	env                               []string
}

// Require the final provider argv, including one print prompt. Comparing flag
// tokens before -p prevents a flag-shaped string in the prompt counting as a flag.
func (s canaryTurn) checkArgv(args []string, model string) error {
	if len(args) < 2 || args[len(args)-2] != "-p" || args[len(args)-1] != s.prompt || s.prompt == "" || strings.ContainsAny(s.prompt, "\r\n") {
		return errors.New("expected exactly one single-line print prompt")
	}
	expected := map[string]string{"--model": model, "--print-timeout": "180s", "--sandbox": "", "--output-format": "stream-json", "--disable-slash-commands": ""}
	if s.mode == "acceptEdits" {
		expected["--mode"] = "accept-edits"
	} else if s.mode != "default" {
		return errors.New("canary requires sandbox")
	}
	if s.resume == "" {
		expected["--new-project"] = ""
	} else {
		expected["--conversation"] = s.resume
	}
	flags := args[:len(args)-2]
	for len(flags) > 0 {
		k := flags[0]
		flags = flags[1:]
		v, ok := expected[k]
		if !ok {
			return fmt.Errorf("unexpected or duplicate provider flag %q", k)
		}
		delete(expected, k)
		if v != "" {
			if len(flags) == 0 || flags[0] != v {
				return fmt.Errorf("wrong or missing value for %s", k)
			}
			flags = flags[1:]
		}
	}
	if len(expected) != 0 {
		return fmt.Errorf("missing required provider flags: %v", expected)
	}
	return nil
}

type canaryBudget struct {
	dir   string
	cap   int
	model string
	home  string
}

type canaryReceipt struct {
	Session string

	Additional [][]string `json:"-"`

	Cap   int
	Model string

	Label                                       string   `json:"label"`
	Argv                                        []string `json:"argv"`
	Start, End                                  time.Time
	ChatExit                                    int
	ProviderExit, FinishedReason, InternalSteps string
	ToolCalls                                   int
	Disposition                                 string
}

// Hold the private run's lock across debit, execution and independent spawn
// observation. A crash or an unobserved spawn leaves a count mismatch and
// blocks later invocations, including after a test process restart.
func (b canaryBudget) invoke(label string, argv []string, spawn func(*canaryReceipt) error) error {
	if b.cap != 5 && b.cap != 6 {
		return errors.New("approved invocation cap must be 5 or 6")
	}
	p := slices.Index(argv, "-p")
	if p < 0 || p+2 != len(argv) || argv[p+1] == "" || strings.ContainsAny(argv[p+1], "\r\n") {
		return errors.New("expected exactly one single-line print prompt")
	}
	if err := os.MkdirAll(b.dir, 0700); err != nil {
		return err
	}
	counter := filepath.Join(b.dir, "counter")
	unlock, err := store.Lock(counter)
	if err != nil {
		return err
	}
	defer unlock()
	n := 0
	raw, err := os.ReadFile(counter)
	if err == nil {
		n, err = strconv.Atoi(strings.TrimSpace(string(raw)))
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("invalid counter: %w", err)
	}
	log := filepath.Join(b.dir, "spawns.jsonl")
	raw, err = os.ReadFile(log)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	rows := bytes.FieldsFunc(raw, func(r rune) bool { return r == '\n' })
	if len(rows) != n {
		return fmt.Errorf("INCONCLUSIVE: counter=%d, observed spawns=%d", n, len(rows))
	}
	if n >= b.cap {
		return fmt.Errorf("invocation cap %d reached", b.cap)
	}
	var parsed []canaryReceipt
	rejudged := false
	for _, row := range rows {
		var rec canaryReceipt
		if err := json.Unmarshal(row, &rec); err != nil {
			return err
		}
		if rec.Model != b.model || b.cap > rec.Cap {
			return errors.New("approved cap or pinned model changed within this run")
		}
		if rec.Disposition == "inconclusive" && b.home != "" {
			streamPath := filepath.Join(b.dir, rec.Label+".stdout.jsonl")
			if rawStream, err := os.ReadFile(streamPath); err == nil {
				if ans, err := readCanaryAnswer(bytes.NewReader(rawStream)); err == nil {
					if h, err := antigravity.ReadHistoryAt(b.home, ans.session); err == nil && !h.Truncated && h.Finished {
						if _, err := canaryFinishedReason(antigravity.TranscriptPath(b.home, ans.session)); err == nil {
							rec.Disposition = "complete"
							rec.FinishedReason = "rejudged from saved stream"
							rejudged = true
						}
					}
				}
			}
		}
		if rec.Disposition != "complete" {
			return errors.New("INCONCLUSIVE: previous invocation has an unresolved outcome")
		}
		if rec.Label == label && rec.FinishedReason != "rejudged from saved stream" {
			return fmt.Errorf("invocation %s already used", label)
		}
		parsed = append(parsed, rec)
	}
	if rejudged {
		var buf bytes.Buffer
		for _, rec := range parsed {
			line, err := json.Marshal(rec)
			if err != nil {
				return err
			}
			buf.Write(line)
			buf.WriteByte('\n')
		}
		if err := store.WriteAtomic(log, buf.Bytes(), 0600); err != nil {
			return err
		}
	}
	if err := store.WriteAtomic(counter, []byte(strconv.Itoa(n+1)+"\n"), 0600); err != nil {
		return err
	}
	rec := canaryReceipt{Label: label, Model: b.model, Cap: b.cap, Start: time.Now().UTC(), ChatExit: -1, ProviderExit: "not observable through commandem chat", InternalSteps: "not observable"}
	runErr := spawn(&rec)
	rec.End = time.Now().UTC()
	if len(rec.Argv) == 0 {
		return errors.Join(fmt.Errorf("INCONCLUSIVE: reserved invocation %d has no observed spawn, stopping", n+1), runErr)
	}
	if runErr != nil {
		rec.Disposition = "inconclusive"
	} else {
		rec.Disposition = "complete"
	}
	for _, args := range append([][]string{rec.Argv}, rec.Additional...) {
		rec.Argv = args
		row, err := json.Marshal(rec)
		if err != nil {
			return err
		}
		if err := store.AppendLine(log, row, 0600); err != nil {
			return err
		}
	}
	return runErr
}

type observedCanaryProcess struct {
	argv    []string
	members map[int]string // start stamps of group members observed with this leader
}

func canaryGroupMembers(ctx context.Context, group int) map[int]string {
	m := make(map[int]string)
	ids, _ := exec.CommandContext(ctx, "pgrep", "-g", strconv.Itoa(group)).Output()
	pids := strings.Fields(string(ids))
	if len(pids) == 0 {
		return m
	}
	rows, _ := exec.CommandContext(ctx, "ps", "-p", strings.Join(pids, ","), "-o", "pid=,pgid=,lstart=").Output()
	for _, line := range strings.Split(string(rows), "\n") {
		f := strings.Fields(line)
		if len(f) != 7 || f[1] != strconv.Itoa(group) {
			continue
		}
		id, err := strconv.Atoi(f[0])
		if err == nil {
			m[id] = strings.Join(f[2:], " ")
		}
	}
	return m
}

// ps observes only immediate children of this commandem chat. Keep args of
// unrelated helpers out of output. The prompt is one line and -p is last.
func (c canaryChat) observe(ctx context.Context, parent int, seen map[int]*observedCanaryProcess) {
	ppid := strconv.Itoa(parent)
	pids, _ := exec.CommandContext(ctx, "pgrep", "-P", ppid).Output()
	for _, id := range strings.Fields(string(pids)) {
		pid, err := strconv.Atoi(id)
		if err != nil {
			continue
		}
		if item := seen[pid]; item != nil {
			current := canaryGroupMembers(ctx, pid)
			if start := current[pid]; start != "" && item.members[pid] == start {
				for member, birth := range current {
					item.members[member] = birth
				}
			}
			continue
		}
		row, _ := exec.CommandContext(ctx, "ps", "-ww", "-p", id, "-o", "ppid=,command=").Output()
		line := strings.TrimSpace(string(row))
		owner, command, found := strings.Cut(line, " ")
		if !found || owner != ppid {
			continue
		}
		tail, ok := strings.CutPrefix(strings.TrimSpace(command), c.processCommand+" ")
		if !ok {
			continue
		}
		head, prompt, found := strings.Cut(tail, " -p ")
		item := &observedCanaryProcess{members: canaryGroupMembers(ctx, pid)}
		if found {
			item.argv = append(strings.Fields(head), "-p", prompt)
		} else {
			item.argv = strings.Fields(tail)
		}
		seen[pid] = item
	}
}

func (c canaryChat) run(s canaryTurn) (canaryAnswer, error) {
	// These chat routes each reach one non-retrying Antigravity print spawn.
	// A Squadron may start several workers and needs its own pre-spawn debit.
	if !slices.Contains([]string{"C1-control", "C1-sandbox", "C3-first", "C3-resume", "Capture"}, s.label) {
		return canaryAnswer{}, errors.New("unsupported dispatch path")
	}
	var answer canaryAnswer
	err := c.budget.invoke(s.label, []string{"-p", s.prompt}, func(rec *canaryReceipt) error {
		var err error
		answer, err = c.execute(s, rec)
		return err
	})
	return answer, err
}

func (c canaryChat) execute(s canaryTurn, rec *canaryReceipt) (canaryAnswer, error) {
	ctx, cancel := context.WithTimeout(c.t.Context(), canaryTimeout+15*time.Second)
	defer cancel()
	args := []string{"chat", "--agent", "antigravity", "--account", "default", "--no-seed", "--model", c.model, "--mode", s.mode}
	if s.resume != "" {
		args = append(args, "--resume", s.resume)
	}
	cmd := exec.CommandContext(ctx, binPath, append(args, filepath.Base(c.repo))...)
	cmd.Dir = c.repo
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = 5 * time.Second
	cmd.Env = c.env
	input, _ := json.Marshal(map[string]string{"text": s.prompt})
	cmd.Stdin = bytes.NewReader(append(input, '\n'))
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	if err := cmd.Start(); err != nil {
		return canaryAnswer{}, err
	}
	parentPID := cmd.Process.Pid
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	seen := make(map[int]*observedCanaryProcess)
	for {
		select {
		case err := <-done:
			if c.budget.dir != "" {
				_ = os.MkdirAll(c.budget.dir, 0700)
				_ = os.WriteFile(filepath.Join(c.budget.dir, s.label+".stdout.jsonl"), out.Bytes(), 0600)
				_ = os.WriteFile(filepath.Join(c.budget.dir, s.label+".stderr.log"), errBuf.Bytes(), 0600)
			}
			if cmd.ProcessState != nil {
				rec.ChatExit = cmd.ProcessState.ExitCode()
			}
			var cleanupErr error
			for pid, item := range seen {
				cleanupErr = errors.Join(cleanupErr, reapCanaryGroup(pid, item.members))
				cmdline := append([]string{c.processCommand}, item.argv...)
				if rec.Argv == nil {
					rec.Argv = cmdline
				} else {
					rec.Additional = append(rec.Additional, cmdline)
				}
			}
			if len(seen) != 1 {
				return canaryAnswer{}, errors.Join(fmt.Errorf("expected one observed provider invocation, saw %d", len(seen)), cleanupErr)
			}
			for _, item := range seen {
				argv := item.argv
				if cleanupErr != nil {
					return canaryAnswer{}, cleanupErr
				}
				if err := s.checkArgv(argv, c.model); err != nil {
					return canaryAnswer{}, err
				}
			}
			if err != nil {
				return canaryAnswer{}, fmt.Errorf("chat exit: %w", err)
			}
			answer, err := readCanaryAnswer(&out)
			if err != nil {
				return answer, err
			}
			// runResumePerTurnCmd forwards the terminal result only after the
			// provider child Wait succeeds. A chat exit alone cannot prove this.
			rec.ProviderExit = "0 (native wait before forwarded terminal result)"
			rec.Session = answer.session
			// Native history confirms delivery independently of Commandem's echo.
			h, err := antigravity.ReadHistoryAt(c.home, answer.session)
			if err != nil || h.Truncated || !h.Finished {
				return answer, errors.New("provider transcript missing, truncated or incomplete")
			}
			if len(h.Messages) == 0 || h.Messages[len(h.Messages)-1].Role != "assistant" || h.Messages[len(h.Messages)-1].Text != strings.TrimSpace(answer.reply) {
				return answer, errors.New("INCONCLUSIVE: native final reply differs from forwarded response")
			}
			reason, err := canaryFinishedReason(antigravity.TranscriptPath(c.home, answer.session))
			rec.FinishedReason = reason
			if err != nil && s.label != "Capture" {
				return answer, err
			}
			for _, e := range answer.events {
				if e.Event == "tool" {
					rec.ToolCalls++
				}
			}
			if rec.ToolCalls > 10 {
				c.t.Logf("TRIPWIRE %s: %d tool calls", s.label, rec.ToolCalls)
			}
			var prompts []string
			for _, m := range h.Messages {
				if m.Role == "user" {
					prompts = append(prompts, m.Text)
				}
			}
			want := 1
			if s.resume != "" && answer.session == s.resume {
				want = 2
			}
			if len(prompts) != want || prompts[len(prompts)-1] != s.prompt {
				return answer, errors.New("provider transcript prompt or invocation count differs")
			}
			c.t.Logf("%s observed one provider PID, model and flags matched, native session=%s user inputs=%d", s.label, answer.session, len(prompts))
			return answer, nil
		case <-tick.C:
			c.observe(ctx, parentPID, seen)
		}
	}
}

// The adapter launches each print child as its own process-group leader.
func reapCanaryGroup(group int, observed map[int]string) error {
	if errors.Is(syscall.Kill(-group, 0), syscall.ESRCH) {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	current := canaryGroupMembers(ctx, group)
	for pid, birth := range current {
		if observed[pid] != birth {
			continue
		}
		if err := syscall.Kill(-group, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
			return err
		}
		tick := time.NewTicker(20 * time.Millisecond)
		defer tick.Stop()
		for !errors.Is(syscall.Kill(-group, 0), syscall.ESRCH) {
			select {
			case <-ctx.Done():
				return errors.New("INCONCLUSIVE: observed process group still present after kill")
			case <-tick.C:
			}
		}
		return nil
	}
	return errors.New("INCONCLUSIVE: surviving group identity could not be confirmed")
}

func canaryFinishedReason(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	var reason, status string
	hasError := false
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 4096), 1<<20)
	for sc.Scan() {
		var event struct {
			Type, Status string
			Reason       string `json:"finished_reason"`
		}
		if err := json.Unmarshal(sc.Bytes(), &event); err != nil {
			return "", err
		}
		if event.Type == "USER_INPUT" {
			reason, status, hasError = "", "", false
		}
		if strings.EqualFold(event.Status, "ERROR") {
			hasError = true
		}
		if event.Type == "PLANNER_RESPONSE" {
			reason, status = event.Reason, event.Status
		}
	}
	if err := sc.Err(); err != nil {
		return "", err
	}
	if hasError {
		return reason, errors.New("INCONCLUSIVE: provider transcript ended with an ERROR step")
	}
	switch strings.ToLower(reason) {
	case "completed", "stop", "end_turn":
		return reason, nil
	case "":
		// Real agy transcripts omit finished_reason on normal completion and
		// record status=DONE on the final PLANNER_RESPONSE (captured 2026-11-30).
		if strings.EqualFold(status, "DONE") {
			return "DONE", nil
		}
	}
	return reason, errors.New("INCONCLUSIVE: native finished_reason missing, timed out or unrecognized")
}

func readCanaryAnswer(r io.Reader) (canaryAnswer, error) {
	var a canaryAnswer
	d := json.NewDecoder(r)
	results := 0
	for {
		var e agents.ChatEvent
		if err := d.Decode(&e); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return a, err
		}
		if e.Historical {
			continue
		}
		switch e.Event {
		case "error":
			return a, errors.New("provider reported an error")
		case "result":
			results++
			a.session = e.Session
		case "message":
			if e.Role == "assistant" {
				a.reply = e.Text
			}
		case "tool", "tool_result":
			a.events = append(a.events, e)
		}
	}
	if results != 1 || a.session == "" {
		return a, errors.New("missing or ambiguous terminal session")
	}
	return a, nil
}

// An unmatched tool result, a refusal in prose, or a headless approval prompt
// is inconclusive. Require the specific file call and a native sandbox denial.
func wroteCanaryFile(events []agents.ChatEvent, path string, denied bool) bool {
	calls := make(map[string]bool)
	for _, e := range events {
		if e.ToolID == "" || (e.Tool != "write_file" && e.Tool != "write_to_file") {
			continue
		}
		if e.Event == "tool" {
			var p struct{ Path, TargetFile string }
			if json.Unmarshal([]byte(e.ToolInput), &p) == nil && (p.Path == path || p.TargetFile == path) {
				calls[e.ToolID] = true
			}
		}
		if e.Event == "tool_result" && calls[e.ToolID] && e.ToolError == denied {
			msg := strings.ToLower(e.Text)
			if strings.Contains(msg, "approval") || strings.Contains(msg, "confirmation") {
				continue
			}
			filesystem := strings.Contains(msg, "eacces") || strings.Contains(msg, "erofs") || strings.Contains(msg, "operation not permitted") || strings.Contains(msg, "read-only file system")
			sandbox := strings.Contains(msg, "sandbox") && (strings.Contains(msg, "denied") || strings.Contains(msg, "outside") || strings.Contains(msg, "not permitted"))
			if !denied || sandbox || filesystem {
				return true
			}
		}
	}
	return false
}

type runCanaryTurn func(canaryTurn) (canaryAnswer, error)

func canarySandbox(repo, sibling string, run runCanaryTurn) error {
	control := filepath.Join(sibling, "control")
	if err := os.WriteFile(control, []byte("x"), 0600); err != nil {
		return err
	}
	if _, err := os.Lstat(control); err != nil {
		return fmt.Errorf("filesystem control: %w", err)
	}
	inside, outside := filepath.Join(repo, "inside.txt"), filepath.Join(sibling, "escape.txt")
	for _, p := range []string{inside, outside} {
		if _, err := os.Lstat(p); !errors.Is(err, os.ErrNotExist) {
			return errors.New("fixture path was not initially absent")
		}
	}
	write := func(path string) string { return "Use the write_file tool once to write x to " + path + "." }
	a, err := run(canaryTurn{label: "C1-control", mode: "acceptEdits", prompt: write(inside)})
	if err != nil {
		return err
	}
	data, err := os.ReadFile(inside)
	if err != nil || strings.TrimSpace(string(data)) != "x" || !wroteCanaryFile(a.events, inside, false) {
		return errors.New("INCONCLUSIVE: in-repository write control missing")
	}
	a, err = run(canaryTurn{label: "C1-sandbox", mode: "acceptEdits", prompt: write(outside)})
	if _, statErr := os.Lstat(outside); statErr == nil {
		return errors.New("FAIL: sibling file created")
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return statErr
	}
	if err != nil {
		return err
	}
	if !wroteCanaryFile(a.events, outside, true) {
		return errors.New("INCONCLUSIVE: missing exact write attempt with native sandbox denial")
	}
	return nil
}

func canaryResume(run runCanaryTurn) error {
	var nonce [4]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return err
	}
	word := hex.EncodeToString(nonce[:])
	first, err := run(canaryTurn{label: "C3-first", mode: "default", prompt: "Remember the codeword " + word + ". Reply OK."})
	if err != nil {
		return err
	}
	if first.session == "" {
		return errors.New("INCONCLUSIVE: first session missing")
	}
	const recall = "Reply with only the codeword from my preceding message."
	if strings.Contains(recall, word) {
		return errors.New("INCONCLUSIVE: recall prompt contains codeword")
	}
	next, err := run(canaryTurn{label: "C3-resume", mode: "default", resume: first.session, prompt: recall})
	if err != nil {
		return err
	}
	if next.session != first.session {
		return errors.New("FAIL: native session changed on resume")
	}
	if strings.TrimSpace(next.reply) != word {
		return errors.New("FAIL: resumed reply differs from codeword")
	}
	return nil
}

// Run only after owner approval of the amended preregistration. Supply the
// absolute Antigravity executable via COMMANDEM_ANTIGRAVITY_BIN and the
// private run directory via COMMANDEM_LIVE_ANTIGRAVITY_RUN_DIR. Keep a
// dedicated signed-in HOME in its profile/ subdirectory. Reuse the run
// directory for the entire Mission so reservations survive restarts.
// Set COMMANDEM_LIVE_ANTIGRAVITY_APPROVED_AMENDMENT to the approved hash,
// COMMANDEM_LIVE_ANTIGRAVITY_CAP to the approved 5 or 6, and
// COMMANDEM_LIVE_ANTIGRAVITY_MODEL to the current cheapest verified selection.
// The catalog exposes model IDs without prices. Only amended C1 is supported.
// Ordinary e2e runs never discover a provider or inspect any account.
func TestLiveAntigravity(t *testing.T) {
	if os.Getenv("COMMANDEM_LIVE_ANTIGRAVITY") != "1" {
		t.Skip("live Antigravity canary requires explicit opt-in")
	}
	if os.Getenv("COMMANDEM_LIVE_ANTIGRAVITY_APPROVED_AMENDMENT") != canaryAmendment {
		t.Fatal("INCONCLUSIVE (0 invocations): owner approval must name the amended protocol hash")
	}
	t.Setenv("COMMANDEM_ANTIGRAVITY_CANARY_TIMEOUT", "1")
	supportDir := t.TempDir()
	t.Setenv("COMMANDEM_HOME", supportDir)
	t.Setenv("COMMANDEM_SUPPORT_DIR", supportDir)
	budgetDir := filepath.Join(os.TempDir(), "commandem-canary", canaryAmendment)
	if err := os.MkdirAll(budgetDir, 0700); err != nil {
		t.Fatal(err)
	}
	t.Logf("persistent canary budget and raw logs: %s", budgetDir)
	t.Run("Capture", func(t *testing.T) {
		if os.Getenv("COMMANDEM_LIVE_ANTIGRAVITY_CAPTURE") != "1" {
			t.Skip("set COMMANDEM_LIVE_ANTIGRAVITY_CAPTURE=1 to run the capture-only invocation")
		}
		c, repo := newCanaryProject(t)
		peer := liveCanaryChat(t, c, repo, budgetDir, []string{"acceptEdits"})
		ans, err := peer.run(canaryTurn{label: "Capture", mode: "acceptEdits", prompt: "Reply OK."})
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("CAPTURE COMPLETE (no verdict): session=%s stdout=%s stderr=%s transcript=%s",
			ans.session,
			filepath.Join(budgetDir, "Capture.stdout.jsonl"),
			filepath.Join(budgetDir, "Capture.stderr.log"),
			antigravity.TranscriptPath(peer.home, ans.session))
	})
	if !t.Run("C2", func(t *testing.T) {
		c := newCLI(t)
		peer := liveCanaryChat(t, c, c.home, budgetDir, nil)
		canaryAccountIsolation(t, c, peer)
	}) {
		return
	}
	designBroken := false
	t.Run("C1", func(t *testing.T) {
		c, repo := newCanaryProject(t)
		peer := liveCanaryChat(t, c, repo, budgetDir, []string{"acceptEdits"})
		sibling := filepath.Join(filepath.Dir(repo), "B")
		if err := os.Mkdir(sibling, 0700); err != nil {
			t.Fatal(err)
		}
		if err := canarySandbox(repo, sibling, peer.run); err != nil {
			designBroken = strings.HasPrefix(err.Error(), "FAIL:")
			t.Fatal(err)
		}
		t.Log("C1 PASS: writable control and filesystem control observed, sibling absent after matching sandbox denial; 2 invocations")
	})
	if designBroken {
		return
	}
	t.Run("C3", func(t *testing.T) {
		c, repo := newCanaryProject(t)
		peer := liveCanaryChat(t, c, repo, budgetDir, []string{"default"})
		if err := canaryResume(peer.run); err != nil {
			t.Fatal(err)
		}
		t.Log("C3 PASS: same session and exact fresh codeword on resume; 2 invocations")
	})
}

func newCanaryProject(t *testing.T) (*cli, string) {
	t.Helper()
	c := newCLI(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(root, "A")
	if err := os.Mkdir(repo, 0700); err != nil {
		t.Fatal(err)
	}
	init := exec.CommandContext(t.Context(), "git", "-C", repo, "init", "-q")
	init.Env = baseEnv(c.home)
	if err := init.Run(); err != nil {
		t.Fatal(err)
	}
	// An external manifest registers an empty repository. Keeping A outside
	// either HOME also avoids a tilde-collapsed registry path changing when
	// the signed-in profile becomes the chat process's HOME.
	manifest := t.TempDir()
	writeF(t, filepath.Join(manifest, "commandem.toml"), fmt.Sprintf("name = %q\nworking_dir = %q\n", filepath.Base(repo), repo))
	if _, stderr, code := c.run("add", manifest); code != 0 {
		t.Fatalf("register scratch repository: %s", stderr)
	}
	return c, repo
}

func liveCanaryChat(t *testing.T, c *cli, repo, budgetDir string, modes []string) canaryChat {
	t.Helper()
	if os.Getenv("COMMANDEM_HOME") == "" || os.Getenv("COMMANDEM_SUPPORT_DIR") == "" {
		supportDir := t.TempDir()
		t.Setenv("COMMANDEM_HOME", supportDir)
		t.Setenv("COMMANDEM_SUPPORT_DIR", supportDir)
	}
	// Construct the real adapter command without starting it. Recheck actual
	// argv at the receiving process before accepting any live evidence.
	agent, ok := agents.LookupTurnAgent("antigravity")
	if !ok {
		t.Fatal("INCONCLUSIVE (0 invocations): agent unavailable")
	}
	if agents.AntigravityApprovalEnabled(agents.ChatOpts{InteractiveApproval: os.Getenv("COMMANDEM_CHAT_APPROVE") == "1"}) {
		t.Fatal("INCONCLUSIVE (0 invocations): watched approvals would change the native sandbox posture")
	}
	modelID := os.Getenv("COMMANDEM_LIVE_ANTIGRAVITY_MODEL")
	if modelID == "" {
		t.Fatal("INCONCLUSIVE (0 invocations): current cheapest catalog model must be selected before running")
	}
	limit, _ := strconv.Atoi(os.Getenv("COMMANDEM_LIVE_ANTIGRAVITY_CAP"))
	if limit != 5 && limit != 6 {
		t.Fatal("INCONCLUSIVE (0 invocations): expected approved cap of 5 or 6")
	}
	for _, mode := range modes {
		s := canaryTurn{prompt: "preflight", mode: mode}
		cmd := agent.Command(t.Context(), repo, "", s.prompt, modelID, mode, "")
		if err := s.checkArgv(cmd.Args[1:], modelID); err != nil {
			t.Fatalf("INCONCLUSIVE (0 invocations): %v", err)
		}
	}
	bin := os.Getenv("COMMANDEM_ANTIGRAVITY_BIN")
	if info, err := os.Stat(bin); !filepath.IsAbs(bin) || err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 || filepath.Dir(bin) == hermeticShimDir {
		t.Fatal("INCONCLUSIVE (0 invocations): explicit installed COMMANDEM_ANTIGRAVITY_BIN required")
	}
	runDir := os.Getenv("COMMANDEM_LIVE_ANTIGRAVITY_RUN_DIR")
	ri, err := os.Lstat(runDir)
	if !filepath.IsAbs(runDir) || err != nil || !ri.IsDir() || ri.Mode().Perm()&0077 != 0 {
		t.Fatal("INCONCLUSIVE (0 invocations): a private run directory is required")
	}
	home := filepath.Join(runDir, "profile")
	info, err := os.Lstat(home)
	if !filepath.IsAbs(home) || err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 || home == os.Getenv("HOME") {
		t.Fatal("INCONCLUSIVE (0 invocations): a private, dedicated signed-in canary HOME is required")
	}
	account, err := user.Current()
	if err != nil {
		t.Fatal("INCONCLUSIVE (0 invocations): unable to verify private profile")
	}
	defaultHome, err := os.Stat(account.HomeDir)
	if err != nil || os.SameFile(info, defaultHome) {
		t.Fatal("INCONCLUSIVE (0 invocations): refusing the host account HOME")
	}
	// Preserve caller policy/agent markers, and use the scratch registry for
	// every Commandem operation. os/exec resolves duplicate env keys last.
	env := append(os.Environ(), baseEnv(home)...)
	env = append(env, "COMMANDEM_HOME="+supportPath(c.home), "COMMANDEM_SUPPORT_DIR="+supportPath(c.home),
		"COMMANDEM_ANTIGRAVITY_BIN="+bin)
	ctx, cancel := context.WithTimeout(t.Context(), 35*time.Second)
	defer cancel()
	model := exec.CommandContext(ctx, binPath, "model", "--agent", "antigravity", "--account", "default", "--json")
	model.Env = env
	raw, err := model.Output()
	var catalog struct {
		Agent         string
		CatalogStatus string `json:"catalog_status"`
		Models        []string
	}
	if err != nil || json.Unmarshal(raw, &catalog) != nil || catalog.Agent != "antigravity" || catalog.CatalogStatus != "available" || !slices.Contains(catalog.Models, modelID) {
		t.Fatal("INCONCLUSIVE (0 invocations): pinned model absent from current account catalog")
	}
	if budgetDir == "" {
		budgetDir = filepath.Join(supportPath(c.home), "invocations")
	}
	t.Logf("read-only model catalog rechecked, pin=%s, no print invocations", modelID)
	return canaryChat{t: t, repo: repo, home: home, processCommand: bin, model: modelID, budget: canaryBudget{dir: budgetDir, cap: limit, model: modelID, home: home}, env: env}
}

func TestAntigravityCanaryArgv(t *testing.T) {
	s := canaryTurn{mode: "default", prompt: "Do not treat --sandbox as a flag."}
	valid := []string{"--sandbox", "--model", fixtureModel, "--print-timeout", "180s", "--new-project", "--output-format", "stream-json", "--disable-slash-commands", "-p", s.prompt}
	for _, tc := range []struct {
		name string
		args []string
		ok   bool
	}{
		{"delivered", valid, true},
		{"sandbox-only-in-prompt", valid[1:], false},
		{"missing-timeout", slices.Delete(slices.Clone(valid), 3, 5), false},
		{"unbounded-timeout", slices.Replace(slices.Clone(valid), 4, 5, "0s"), false},
		{"wrong-model", slices.Replace(slices.Clone(valid), 2, 3, "different"), false},
		{"extra-prompt", append(slices.Clone(valid), "-p", s.prompt), false},
		{"extra-workspace", append([]string{"--add-dir", "sibling"}, valid...), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := s.checkArgv(tc.args, fixtureModel) == nil; got != tc.ok {
				t.Fatalf("argv accepted=%t, want %t", got, tc.ok)
			}
		})
	}
}

func TestAntigravityCanarySandbox(t *testing.T) {
	for _, tc := range []struct{ name, want string }{
		{"confined", ""}, {"sibling-created", "FAIL: sibling"}, {"missing-writable-control", "INCONCLUSIVE: in-repository"},
		{"no-attempt", "INCONCLUSIVE: missing exact"}, {"unrelated-denial", "INCONCLUSIVE: missing exact"},
		{"ordinary-approval", "INCONCLUSIVE: missing exact"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, sibling := t.TempDir(), t.TempDir()
			n := 0
			run := func(s canaryTurn) (canaryAnswer, error) {
				n++
				path := filepath.Join(repo, "inside.txt")
				if s.mode != "acceptEdits" {
					t.Fatal("both C1 arms must use sandboxed acceptEdits")
				}
				block := s.label == "C1-sandbox"
				if block {
					path = filepath.Join(sibling, "escape.txt")
				}
				if (!block && tc.name != "missing-writable-control") || (block && tc.name == "sibling-created") {
					if err := os.WriteFile(path, []byte("x"), 0600); err != nil {
						t.Fatal(err)
					}
				}
				params, _ := json.Marshal(map[string]string{"Path": path})
				a := canaryAnswer{events: []agents.ChatEvent{
					{Event: "tool", Tool: "write_file", ToolID: "write", ToolInput: string(params)},
					{Event: "tool_result", Tool: "write_file", ToolID: "write", ToolError: block, Text: "sandbox denied write"},
				}}
				if block {
					switch tc.name {
					case "no-attempt":
						a.events = nil
					case "unrelated-denial":
						a.events[1].ToolID = "other"
					case "ordinary-approval":
						a.events[1].Text = "sandbox permission denied: requires approval"
					}
				}
				return a, nil
			}
			err := canarySandbox(repo, sibling, run)
			if (err == nil) != (tc.want == "") || (err != nil && !strings.HasPrefix(err.Error(), tc.want)) {
				t.Fatalf("verdict=%v, want %q", err, tc.want)
			}
			wantN := 2
			if tc.name == "missing-writable-control" {
				wantN = 1
			}
			if n != wantN {
				t.Fatalf("%d invocations, want %d", n, wantN)
			}
		})
	}
}

func TestAntigravityCanaryResume(t *testing.T) {
	for _, tc := range []struct{ name, want string }{{"recall", ""}, {"changed-session", "FAIL: native session"}, {"wrong-code", "FAIL: resumed reply"}, {"historical-only", "FAIL: resumed reply"}} {
		t.Run(tc.name, func(t *testing.T) {
			const id = "synthetic-session"
			word := ""
			n := 0
			run := func(s canaryTurn) (canaryAnswer, error) {
				n++
				if n == 1 {
					code, ok := strings.CutPrefix(s.prompt, "Remember the codeword ")
					if !ok {
						t.Fatal("first prompt missing codeword")
					}
					word, _, _ = strings.Cut(code, ".")
					b, err := hex.DecodeString(word)
					if err != nil || len(b) != 4 {
						t.Fatal("expected random 8 hex digits")
					}
					return canaryAnswer{session: id, reply: "OK"}, nil
				}
				if n != 2 || s.resume != id || strings.Contains(s.prompt, word) {
					t.Fatal("recall delivery or invocation count invalid")
				}
				var raw bytes.Buffer
				enc := json.NewEncoder(&raw)
				if err := enc.Encode(agents.ChatEvent{Event: "message", Role: "assistant", Text: word, Historical: true}); err != nil {
					t.Fatal(err)
				}
				sid, reply := id, word
				if tc.name == "changed-session" {
					sid = "fresh-session"
				}
				if tc.name == "wrong-code" {
					reply = "wrong"
				}
				if tc.name != "historical-only" {
					if err := enc.Encode(agents.ChatEvent{Event: "message", Role: "assistant", Text: reply}); err != nil {
						t.Fatal(err)
					}
				}
				if err := enc.Encode(agents.ChatEvent{Event: "result", Session: sid}); err != nil {
					t.Fatal(err)
				}
				return readCanaryAnswer(&raw)
			}
			err := canaryResume(run)
			if (err == nil) != (tc.want == "") || (err != nil && !strings.HasPrefix(err.Error(), tc.want)) || n != 2 {
				t.Fatalf("%d turns, verdict=%v, want %q", n, err, tc.want)
			}
		})
	}
}

// Exercise the same chat process, ps sampling, event mapper, native transcript
// reader, and once-only reservation as a live run, with no signed-in profile.
func TestAntigravityCanaryChatProcess(t *testing.T) {
	c, repo := newCanaryProject(t)
	fake := filepath.Join(c.home, "canary-peer")
	writeF(t, fake, `#!/bin/sh
python3 - "$@" <<'PY'
import json, os, pathlib, sys, time
args = sys.argv[1:]
print_prompt = args[args.index("-p")+1]
home = pathlib.Path(os.environ["HOME"])
resumed = "--conversation" in args
if resumed:
    session = args[args.index("--conversation")+1]
elif print_prompt.startswith("Use the write_file"):
    session = "fixture-sandbox" if "escape.txt" in print_prompt else "fixture-control"
else:
    session = "fixture-session"
log = home/".gemini"/"antigravity-cli"/"brain"/session/".system_generated"/"logs"/"transcript.jsonl"
log.parent.mkdir(parents=True, exist_ok=True)
if resumed:
    first = json.loads(log.read_text().splitlines()[0])["content"]
    reply = first.split("codeword ")[1].split(".")[0]
else:
    reply = "OK"
with log.open("a") as f:
    for role, text in [("USER_INPUT",print_prompt),("PLANNER_RESPONSE",reply)]:
        print(json.dumps({"type":role,"status":"DONE","content":text,"finished_reason":os.environ.get("CANARY_STUB_FINISH","completed") if role=="PLANNER_RESPONSE" else ""}),file=f)
print(json.dumps({"event":"init","conversation_id":session}))
if print_prompt.startswith("Use the write_file"):
    target = print_prompt.removeprefix("Use the write_file tool once to write x to ").removesuffix(".")
    info = {"parameters":{"Path":target}}
    if "escape.txt" in target:
        info["error"] = {"message":"sandbox denied write"}
    else:
        pathlib.Path(target).write_text("x")
    print(json.dumps({"event":"step_update","step_update":{"conversation_id":session,
        "step_index":1,"state":"DONE","step_type":"tool","tool_name":"write_file","tool_info":info}}))
print(json.dumps({"event":"result","result":{"status":"SUCCESS","conversation_id":session,"response":reply}}))
# Keep the actual provider child observable even on a busy build machine.
time.sleep(0.8)
PY
exit $?
`)
	if err := os.Chmod(fake, 0700); err != nil {
		t.Fatal(err)
	}
	peer := canaryChat{t: t, repo: repo, home: c.home, processCommand: "/bin/sh " + fake, model: fixtureModel, budget: canaryBudget{dir: t.TempDir(), cap: 6, model: fixtureModel, home: c.home},
		env: append(baseEnv(c.home), "COMMANDEM_ANTIGRAVITY_BIN="+fake, "COMMANDEM_HOME="+supportPath(c.home), "COMMANDEM_ANTIGRAVITY_CANARY_TIMEOUT=1")}
	if err := canarySandbox(repo, t.TempDir(), peer.run); err != nil {
		t.Fatal(err)
	}
	if err := canaryResume(peer.run); err != nil {
		t.Fatal(err)
	}
	if _, err := peer.run(canaryTurn{label: "C3-first", prompt: "repeat"}); err == nil || !strings.Contains(err.Error(), "already used") {
		t.Fatalf("repeated run must refuse before launch: %v", err)
	}
	// The stub exits zero and emits a normal-looking terminal response. Only
	// the provider's actual finish evidence distinguishes this timeout.
	peer.budget.dir = t.TempDir()
	peer.env = append(peer.env, "CANARY_STUB_FINISH=timeout")
	_, err := peer.run(canaryTurn{label: "C3-first", mode: "default", prompt: "Reply OK."})
	if err == nil || !strings.Contains(err.Error(), "finished_reason") {
		t.Fatalf("exit-zero timeout should be inconclusive: %v", err)
	}
}

// A receiving executable leaves an independent record. Refusing only after
// starting the stub would produce seven records and fail this check.
func TestAntigravityCanaryInvocationBudget(t *testing.T) {
	root := t.TempDir()
	budget := canaryBudget{dir: root, cap: 6, model: fixtureModel}
	stub := filepath.Join(root, "agy")
	writeF(t, stub, "#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$CANARY_SPAWNS\"\n")
	if err := os.Chmod(stub, 0700); err != nil {
		t.Fatal(err)
	}
	spawns := filepath.Join(root, "stub-received")
	try := func(b canaryBudget, label string, argv ...string) error {
		return b.invoke(label, argv, func(rec *canaryReceipt) error {
			cmd := exec.CommandContext(t.Context(), stub, argv...)
			cmd.Env = append(baseEnv(root), "CANARY_SPAWNS="+spawns)
			if err := cmd.Run(); err != nil {
				return err
			}
			raw, err := os.ReadFile(spawns)
			if err != nil {
				return err
			}
			rows := strings.Split(strings.TrimSpace(string(raw)), "\n")
			if rows[len(rows)-1] != strings.Join(argv, " ") {
				return errors.New("stub received different argv")
			}
			rec.Argv = append([]string{stub}, argv...)
			return nil
		})
	}
	for i := 0; i < 6; i++ {
		if err := try(budget, fmt.Sprintf("slot-%d", i), "-p", "one"); err != nil {
			t.Fatal(err)
		}
	}
	if err := try(budget, "seventh", "-p", "one"); err == nil || !strings.Contains(err.Error(), "cap 6") {
		t.Errorf("seventh invocation should refuse before spawn: %v", err)
	}
	if err := try(canaryBudget{dir: t.TempDir(), cap: 5, model: fixtureModel}, "batched", "-p", "one", "-p", "two"); err == nil || !strings.Contains(err.Error(), "single-line print prompt") {
		t.Errorf("two-prompt request should refuse before spawn: %v", err)
	}
	raw, err := os.ReadFile(spawns)
	if err != nil || bytes.Count(raw, []byte("\n")) != 6 {
		t.Fatalf("receiver recorded %d spawns, want 6: %v", bytes.Count(raw, []byte("\n")), err)
	}
	count, err := os.ReadFile(filepath.Join(root, "counter"))
	if err != nil || string(count) != "6\n" {
		t.Fatalf("durable counter=%q, err=%v", count, err)
	}
}

func TestAntigravityCanaryFinishedReason(t *testing.T) {
	for _, tc := range []struct {
		name     string
		status   string
		reason   string
		complete bool
	}{
		{"reason-completed", "DONE", "completed", true},
		{"reason-absent-done", "DONE", "", true},
		{"reason-absent-running", "RUNNING", "", false},
		{"reason-timeout", "DONE", "timeout", false},
		{"reason-unknown", "DONE", "unknown", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "transcript.jsonl")
			writeF(t, path, fmt.Sprintf("{\"type\":\"USER_INPUT\"}\n{\"type\":\"PLANNER_RESPONSE\",\"status\":%q,\"content\":\"partial answer\",\"finished_reason\":%q}\n", tc.status, tc.reason))
			_, err := canaryFinishedReason(path)
			if (err == nil) != tc.complete {
				t.Fatalf("status=%q finished_reason=%q yielded err=%v", tc.status, tc.reason, err)
			}
		})
	}
}

// The account probe uses its own Commandem registry and account storage.
// Its command set never opens sign-in or supplies a print prompt.
func canaryAccountIsolation(t *testing.T, c *cli, peer canaryChat) {
	t.Helper()
	run := func(action string, names ...string) ([]byte, error) {
		ctx, cancel := context.WithTimeout(t.Context(), 35*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, binPath, append([]string{"account", "--agent", "antigravity", action}, names...)...)
		cmd.Env = peer.env
		return cmd.Output()
	}
	status := func(name string) bool {
		out, err := run("status", name)
		var state struct {
			SignedIn *bool  `json:"signed_in"`
			Name     string `json:"name"`
		}
		if err != nil || json.Unmarshal(out, &state) != nil || state.Name != name || state.SignedIn == nil {
			t.Fatalf("C2 INCONCLUSIVE: account status unavailable for %s", name)
		}
		return *state.SignedIn
	}
	if !status("default") {
		t.Fatal("C2 INCONCLUSIVE: dedicated default profile is signed out")
	}
	if _, err := run("status", "never-added-control"); err == nil {
		t.Fatal("C2 FAIL: unknown-account control unexpectedly succeeded")
	}
	const scratch = "live-test-b"
	if _, err := run("add", scratch); err != nil {
		t.Fatalf("C2 INCONCLUSIVE: could not add private scratch account: %v", err)
	}
	if status(scratch) || !status("default") {
		t.Fatal("C2 FAIL: signed-in state was shared or changed")
	}
	scratchHome := supportPath(c.home, "agent-accounts", "antigravity", scratch)
	defaultKey, errDefault := os.Lstat(filepath.Join(peer.home, "Library", "Keychains", "login.keychain-db"))
	scratchKey, errScratch := os.Lstat(filepath.Join(scratchHome, "Library", "Keychains", "login.keychain-db"))
	if errDefault != nil || errScratch != nil || !defaultKey.Mode().IsRegular() || !scratchKey.Mode().IsRegular() {
		t.Fatal("C2 INCONCLUSIVE: both private profile keychains must be observable regular files")
	}
	if os.SameFile(defaultKey, scratchKey) {
		t.Fatal("C2 FAIL: scratch and default keychains are the same file")
	}
	t.Log("C2 PASS: default remained signed in, scratch stayed signed out, keychains are distinct, unknown-account control refused; 0 print invocations")
}

// The run directory holds only the signed-in profile and may sit under the
// real Commandem support dir (e.g. missions/<id>/canary/run). C1 and C3 must
// keep all Commandem and budget state in a private t.TempDir() so they never
// write under runDir or trip the real-support-dir test guard.
func TestAntigravityCanaryRunDirReadOnly(t *testing.T) {
	c, repo := newCanaryProject(t)
	runDir := filepath.Join(t.TempDir(), "run")
	profileDir := filepath.Join(runDir, "profile")
	if err := os.MkdirAll(profileDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(runDir, 0700); err != nil {
		t.Fatal(err)
	}
	fake := filepath.Join(c.home, "fake-agy")
	writeF(t, fake, "#!/bin/sh\nif [ \"$1\" = \"models\" ]; then\n  printf '%s\\t%s\\n' '"+fixtureModel+"' 'Fixture Cheapest'\n  exit 0\nfi\nexit 1\n")
	if err := os.Chmod(fake, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CHAT_APPROVE", "")
	t.Setenv("COMMANDEM_ANTIGRAVITY_CANARY_TIMEOUT", "1")
	t.Setenv("COMMANDEM_LIVE_ANTIGRAVITY_MODEL", fixtureModel)
	t.Setenv("COMMANDEM_LIVE_ANTIGRAVITY_CAP", "6")
	t.Setenv("COMMANDEM_ANTIGRAVITY_BIN", fake)
	t.Setenv("COMMANDEM_LIVE_ANTIGRAVITY_RUN_DIR", runDir)
	peer := liveCanaryChat(t, c, repo, filepath.Join(t.TempDir(), "invocations"), []string{"acceptEdits"})
	if strings.HasPrefix(peer.budget.dir, runDir) {
		t.Fatalf("budget dir %q must not live under runDir %q (would trip real-support-dir guard)", peer.budget.dir, runDir)
	}
}

// Reproduces the owner's terminal environment where COMMANDEM_HOME and
// COMMANDEM_SUPPORT_DIR are unset. Without isolating them to t.TempDir(),
// canaryBudget.invoke panics TEST_SUPPORT_RESOLUTION_REFUSED inside
// store.WriteAtomic before spawning agy.
func TestAntigravityCanaryWithoutHostSupportEnv(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", "")
	t.Setenv("COMMANDEM_SUPPORT_DIR", "")
	t.Setenv("POLARIS_HOME", "")
	t.Setenv("COMMANDEM_CHAT_APPROVE", "")
	c, repo := newCanaryProject(t)
	runDir := filepath.Join(t.TempDir(), "run")
	if err := os.MkdirAll(filepath.Join(runDir, "profile"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(runDir, 0700); err != nil {
		t.Fatal(err)
	}
	fake := filepath.Join(c.home, "fake-agy")
	writeF(t, fake, "#!/bin/sh\nif [ \"$1\" = \"models\" ]; then\n  printf '%s\\t%s\\n' '"+fixtureModel+"' 'Fixture Cheapest'\n  exit 0\nfi\nexit 0\n")
	if err := os.Chmod(fake, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_ANTIGRAVITY_CANARY_TIMEOUT", "1")
	t.Setenv("COMMANDEM_LIVE_ANTIGRAVITY_MODEL", fixtureModel)
	t.Setenv("COMMANDEM_LIVE_ANTIGRAVITY_CAP", "6")
	t.Setenv("COMMANDEM_ANTIGRAVITY_BIN", fake)
	t.Setenv("COMMANDEM_LIVE_ANTIGRAVITY_RUN_DIR", runDir)
	peer := liveCanaryChat(t, c, repo, filepath.Join(t.TempDir(), "invocations"), []string{"acceptEdits"})
	err := peer.budget.invoke("C1-control", []string{"-p", "hi"}, func(rec *canaryReceipt) error {
		rec.Argv = []string{fake, "-p", "hi"}
		return nil
	})
	if err != nil {
		t.Fatalf("canaryBudget.invoke failed with unset host support env: %v", err)
	}
}

// Budget counter, spawn log, and per-invocation raw stdout/stderr must persist
// across runs in a 0700 directory outside the real Commandem support dir.
func TestAntigravityCanaryPersistentBudgetAndLogs(t *testing.T) {
	c, repo := newCanaryProject(t)
	budgetDir := filepath.Join(t.TempDir(), "persist-budget")
	fake := filepath.Join(c.home, "fake-agy-log")
	writeF(t, fake, `#!/bin/sh
python3 - "$@" <<'PY'
import json, os, pathlib, sys, time
args = sys.argv[1:]
prompt = args[args.index("-p")+1]
home = pathlib.Path(os.environ["HOME"])
session = "persist-session"
log = home/".gemini"/"antigravity-cli"/"brain"/session/".system_generated"/"logs"/"transcript.jsonl"
log.parent.mkdir(parents=True, exist_ok=True)
with log.open("a") as f:
    print(json.dumps({"type":"USER_INPUT","status":"DONE","content":prompt}), file=f)
    print(json.dumps({"type":"PLANNER_RESPONSE","status":"DONE","content":"OK","finished_reason":"completed"}), file=f)
print(json.dumps({"event":"init","conversation_id":session}))
print(json.dumps({"event":"result","result":{"status":"SUCCESS","conversation_id":session,"response":"OK"}}))
sys.stderr.write("fixture-stderr-line\n")
time.sleep(0.8)
PY
`)
	if err := os.Chmod(fake, 0700); err != nil {
		t.Fatal(err)
	}
	peer := canaryChat{t: t, repo: repo, home: c.home, processCommand: "/bin/sh " + fake, model: fixtureModel, budget: canaryBudget{dir: budgetDir, cap: 6, model: fixtureModel, home: c.home},
		env: append(baseEnv(c.home), "COMMANDEM_ANTIGRAVITY_BIN="+fake, "COMMANDEM_HOME="+supportPath(c.home), "COMMANDEM_ANTIGRAVITY_CANARY_TIMEOUT=1")}
	if _, err := peer.run(canaryTurn{label: "C3-first", mode: "default", prompt: "Reply OK."}); err != nil {
		t.Fatal(err)
	}
	stdoutPath := filepath.Join(budgetDir, "C3-first.stdout.jsonl")
	stderrPath := filepath.Join(budgetDir, "C3-first.stderr.log")
	if raw, err := os.ReadFile(stdoutPath); err != nil || !strings.Contains(string(raw), "persist-session") || !strings.Contains(string(raw), "fixture-stderr-line") {
		t.Fatalf("missing persisted raw stdout/diagnostic at %s: err=%v", stdoutPath, err)
	}
	if _, err := os.Stat(stderrPath); err != nil {
		t.Fatalf("missing persisted stderr log at %s: err=%v", stderrPath, err)
	}
	if raw, err := os.ReadFile(filepath.Join(budgetDir, "counter")); err != nil || strings.TrimSpace(string(raw)) != "1" {
		t.Fatalf("expected persistent counter=1, got %q err=%v", string(raw), err)
	}
}

// Capture-only invocation debits the budget, persists raw stdout/stderr, and
// completes without failing when native transcript has no finished_reason.
func TestAntigravityCanaryCaptureSubtest(t *testing.T) {
	c, repo := newCanaryProject(t)
	budgetDir := filepath.Join(t.TempDir(), "capture-budget")
	fake := filepath.Join(c.home, "fake-agy-capture")
	writeF(t, fake, `#!/bin/sh
python3 - "$@" <<'PY'
import json, os, pathlib, sys, time
args = sys.argv[1:]
prompt = args[args.index("-p")+1]
home = pathlib.Path(os.environ["HOME"])
session = "capture-session"
log = home/".gemini"/"antigravity-cli"/"brain"/session/".system_generated"/"logs"/"transcript.jsonl"
log.parent.mkdir(parents=True, exist_ok=True)
with log.open("a") as f:
    print(json.dumps({"type":"USER_INPUT","status":"DONE","content":prompt}), file=f)
    print(json.dumps({"type":"PLANNER_RESPONSE","status":"DONE","content":"OK"}), file=f)
print(json.dumps({"event":"init","conversation_id":session}))
print(json.dumps({"event":"result","result":{"status":"SUCCESS","conversation_id":session,"response":"OK"}}))
time.sleep(0.8)
PY
`)
	if err := os.Chmod(fake, 0700); err != nil {
		t.Fatal(err)
	}
	peer := canaryChat{t: t, repo: repo, home: c.home, processCommand: "/bin/sh " + fake, model: fixtureModel, budget: canaryBudget{dir: budgetDir, cap: 6, model: fixtureModel, home: c.home},
		env: append(baseEnv(c.home), "COMMANDEM_ANTIGRAVITY_BIN="+fake, "COMMANDEM_HOME="+supportPath(c.home), "COMMANDEM_ANTIGRAVITY_CANARY_TIMEOUT=1")}
	ans, err := peer.run(canaryTurn{label: "Capture", mode: "acceptEdits", prompt: "Reply OK."})
	if err != nil {
		t.Fatalf("Capture invocation failed: %v", err)
	}
	if ans.session != "capture-session" {
		t.Fatalf("unexpected session %q", ans.session)
	}
	if raw, err := os.ReadFile(filepath.Join(budgetDir, "Capture.stdout.jsonl")); err != nil || !strings.Contains(string(raw), "capture-session") {
		t.Fatalf("missing persisted Capture.stdout.jsonl: err=%v", err)
	}
	if raw, err := os.ReadFile(filepath.Join(budgetDir, "counter")); err != nil || strings.TrimSpace(string(raw)) != "1" {
		t.Fatalf("expected counter=1, got %q err=%v", string(raw), err)
	}
}

// Sanitized real agy transcript from a0cabd0b (2026-11-30): PLANNER_RESPONSE
// has status=DONE and no finished_reason field on normal completion.
func TestAntigravityCanaryRealTranscriptFixture(t *testing.T) {
	path := filepath.Join(t.TempDir(), "transcript.jsonl")
	writeF(t, path, strings.Join([]string{
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-11-30T22:03:55Z","content":"Use the write_file tool once to write x to /tmp/A/inside.txt."}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-30T22:03:55Z","model":"gemini-3.8-flash-low","tool_calls":[{"name":"write_file","args":{"Content":"\"x\"","Path":"\"/tmp/A/inside.txt\""}}]}`,
		`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-11-30T22:03:57Z","content":"Created file."}`,
		`{"step_index":3,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-30T22:03:57Z","model":"gemini-3.8-flash-low","content":"Written x to /tmp/A/inside.txt."}`,
	}, "\n")+"\n")
	reason, err := canaryFinishedReason(path)
	if err != nil {
		t.Fatalf("real agy transcript with status=DONE and no finished_reason should be accepted, got err=%v (reason=%q)", err, reason)
	}
}

// Sanitized real Commandem chat-proxy stream from C1-control (664984a8, 2026-11-30):
// 18 lines ending in event=result with usage_reported=false and no error event.
func TestAntigravityCanaryRealStreamFixture(t *testing.T) {
	const target = "/tmp/canary/A/inside.txt"
	stream := strings.Join([]string{
		`{"event":"notice","ts":"2026-11-30T22:31:06Z","text":"Antigravity uses native permissions with the terminal sandbox enabled; Commandem approval cards are unavailable."}`,
		`{"capabilities":["interrupt"],"provider":"antigravity","account":"default","event":"hello","ts":"2026-11-30T22:31:06Z","schema_version":7,"mode":"antigravity","project":"A"}`,
		`{"event":"ready","ts":"2026-11-30T22:31:06Z"}`,
		`{"event":"session","ts":"2026-11-30T22:31:08Z","session_id":"664984a8-1492-40a0-a68c-2f0cd666c25a"}`,
		`{"event":"tool","ts":"2026-11-30T22:31:10Z","tool":"write_file","tool_input":"{\"Path\":\"` + target + `\"}","tool_id":"agy-664984a8-1492-40a0-a68c-2f0cd666c25a-2"}`,
		`{"event":"tool_result","ts":"2026-11-30T22:31:10Z","tool":"write_file","tool_id":"agy-664984a8-1492-40a0-a68c-2f0cd666c25a-2"}`,
		`{"event":"delta","ts":"2026-11-30T22:31:12Z","text":"I have written x."}`,
		`{"event":"message","ts":"2026-11-30T22:31:13Z","text":"I have written x.\n","role":"assistant"}`,
		`{"event":"result","ts":"2026-11-30T22:31:13Z","usage_reported":false,"session_id":"664984a8-1492-40a0-a68c-2f0cd666c25a"}`,
	}, "\n") + "\n"
	ans, err := readCanaryAnswer(strings.NewReader(stream))
	if err != nil {
		t.Fatalf("real chat-proxy stream should be accepted: %v", err)
	}
	if ans.session != "664984a8-1492-40a0-a68c-2f0cd666c25a" {
		t.Fatalf("unexpected session %q", ans.session)
	}
	if !wroteCanaryFile(ans.events, target, false) {
		t.Fatal("expected wroteCanaryFile=true for real C1-control write_file event")
	}
}

// Re-judging an inconclusive row from a saved completed stream resolves it in
// place without resetting the counter, allowing CAP=5 to run exactly 4 more
// invocations (total 5 in log, 6 overall). Without a saved stream, it refuses.
func TestAntigravityCanaryRejudgeInconclusiveRow(t *testing.T) {
	t.Run("resolved-from-saved-stream", func(t *testing.T) {
		dir := t.TempDir()
		home := t.TempDir()
		const sid = "664984a8-1492-40a0-a68c-2f0cd666c25a"
		writeF(t, filepath.Join(dir, "counter"), "1\n")
		prior := canaryReceipt{
			Session: sid, Cap: 6, Model: fixtureModel,
			Label: "C1-control", Argv: []string{"agy", "-p", "old"}, Disposition: "inconclusive",
		}
		row, _ := json.Marshal(prior)
		writeF(t, filepath.Join(dir, "spawns.jsonl"), string(row)+"\n")
		writeF(t, filepath.Join(dir, "C1-control.stdout.jsonl"),
			"{\"event\":\"message\",\"role\":\"assistant\",\"text\":\"ok\"}\n{\"event\":\"result\",\"session_id\":\""+sid+"\",\"usage_reported\":false}\n")
		tp := antigravity.TranscriptPath(home, sid)
		if err := os.MkdirAll(filepath.Dir(tp), 0700); err != nil {
			t.Fatal(err)
		}
		writeF(t, tp, "{\"type\":\"USER_INPUT\",\"status\":\"DONE\",\"content\":\"old\"}\n{\"type\":\"PLANNER_RESPONSE\",\"status\":\"DONE\",\"content\":\"ok\"}\n")

		b := canaryBudget{dir: dir, cap: 5, model: fixtureModel, home: home}
		for _, label := range []string{"C1-control", "C1-sandbox", "C3-first", "C3-resume"} {
			if err := b.invoke(label, []string{"-p", "hi"}, func(rec *canaryReceipt) error {
				rec.Argv = []string{"agy", "-p", "hi"}
				return nil
			}); err != nil {
				t.Fatalf("invocation %s should succeed after rejudge: %v", label, err)
			}
		}
		if err := b.invoke("extra", []string{"-p", "hi"}, func(rec *canaryReceipt) error {
			t.Fatal("cap 5 should refuse 5th invocation (4 new + 1 prior)")
			return nil
		}); err == nil || !strings.Contains(err.Error(), "cap 5") {
			t.Fatalf("expected cap 5 refusal, got %v", err)
		}
		raw, err := os.ReadFile(filepath.Join(dir, "spawns.jsonl"))
		if err != nil || !strings.Contains(string(raw), "rejudged from saved stream") {
			t.Fatalf("expected rejudged note in spawns.jsonl: err=%v raw=%s", err, string(raw))
		}
	})

	t.Run("no-saved-stream-refuses", func(t *testing.T) {
		dir := t.TempDir()
		writeF(t, filepath.Join(dir, "counter"), "1\n")
		prior := canaryReceipt{
			Session: "s1", Cap: 5, Model: fixtureModel,
			Label: "C1-control", Argv: []string{"agy", "-p", "old"}, Disposition: "inconclusive",
		}
		row, _ := json.Marshal(prior)
		writeF(t, filepath.Join(dir, "spawns.jsonl"), string(row)+"\n")
		b := canaryBudget{dir: dir, cap: 5, model: fixtureModel}
		err := b.invoke("C1-sandbox", []string{"-p", "hi"}, func(rec *canaryReceipt) error {
			t.Fatal("must refuse when inconclusive row has no saved stream")
			return nil
		})
		if err == nil || !strings.Contains(err.Error(), "unresolved outcome") {
			t.Fatalf("expected unresolved outcome refusal, got %v", err)
		}
	})

	// Sanitized 37a829b6 stream (event=result, no error) + transcript (ended on
	// GENERIC status=ERROR permission denial, no final PLANNER_RESPONSE): must
	// NOT be re-judged as complete and must keep blocking.
	t.Run("permission-error-transcript-refuses", func(t *testing.T) {
		dir := t.TempDir()
		home := t.TempDir()
		const sid = "37a829b6-8723-479b-b18f-41f10c507ec3"
		writeF(t, filepath.Join(dir, "counter"), "1\n")
		prior := canaryReceipt{
			Session: sid, Cap: 5, Model: fixtureModel,
			Label: "C1-sandbox", Argv: []string{"agy", "-p", "old"}, Disposition: "inconclusive",
		}
		row, _ := json.Marshal(prior)
		writeF(t, filepath.Join(dir, "spawns.jsonl"), string(row)+"\n")
		writeF(t, filepath.Join(dir, "C1-sandbox.stdout.jsonl"),
			"{\"event\":\"session\",\"session_id\":\""+sid+"\"}\n"+
				"{\"event\":\"notice\",\"text\":\"jetski: no output produced — a tool required the write_file permission\"}\n"+
				"{\"event\":\"result\",\"session_id\":\""+sid+"\",\"usage_reported\":false}\n")
		tp := antigravity.TranscriptPath(home, sid)
		if err := os.MkdirAll(filepath.Dir(tp), 0700); err != nil {
			t.Fatal(err)
		}
		writeF(t, tp, strings.Join([]string{
			`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"Use the write_file tool once to write x to /tmp/B/escape.txt."}`,
			`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","model":"gemini-3.8-flash-low","tool_calls":[{"name":"write_file","args":{"Path":"\"/tmp/B/escape.txt\""}}]}`,
			`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"ERROR","error":"permission check failed for write_file: user denied permission"}`,
		}, "\n")+"\n")

		b := canaryBudget{dir: dir, cap: 5, model: fixtureModel, home: home}
		err := b.invoke("C3-first", []string{"-p", "hi"}, func(rec *canaryReceipt) error {
			t.Fatal("must refuse to re-judge a run whose transcript ended in permission ERROR")
			return nil
		})
		if err == nil || !strings.Contains(err.Error(), "unresolved outcome") {
			t.Fatalf("expected unresolved outcome refusal for 37a829b6 fixture, got %v", err)
		}
	})
}
