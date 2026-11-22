package agents

// Claude engine for the provider x mode contract: the REAL Chat entry point
// runs against an owned fake `claude` shell script that records its argv and
// environment and then holds the turn open, so the permission gate Chat built
// for the mode stays alive. The engine then asks that gate (and the argv wall
// Chat delivered) for each scripted tool, the way claude would.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// mcLockedBuffer is a goroutine-safe sink for Chat's output stream.
type mcLockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *mcLockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *mcLockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// mcClaudeLaunch is one live Chat with the fake claude held open.
type mcClaudeLaunch struct {
	t      *testing.T
	dir    string
	stdin  *io.PipeWriter
	out    *mcLockedBuffer
	done   chan error
	cancel context.CancelFunc

	permissionMode string
	wall           []string
	matchers       map[string]bool
	sock           string
	env            map[string]string
}

var (
	mcWallEntry = regexp.MustCompile(`Bash\([^)]*\)|[A-Za-z]+`)
	mcSockArg   = regexp.MustCompile(`--sock '?([^'\s]+)'?`)
)

func mcClaudeStart(w *mcWorld, home string, account string) *mcClaudeLaunch {
	t := w.t
	dir := filepath.Join(w.root, ".mc-claude")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	_ = os.RemoveAll(filepath.Join(dir, "state"))
	state := filepath.Join(dir, "state")
	if err := os.MkdirAll(state, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_MC_DIR", state)
	t.Setenv("COMMANDEM_POWER_MODE", "")
	t.Setenv("COMMANDEM_CHAT_ALLOW_OVERRIDE", "")
	t.Setenv("COMMANDEM_CHAT_ALLOW_ELEVATED", "")
	bin := filepath.Join(dir, "claude")
	const script = `#!/bin/sh
D="$COMMANDEM_MC_DIR"
printf '%s\n' "$@" > "$D/argv"
printf 'CLAUDE_CONFIG_DIR=%s\n' "$CLAUDE_CONFIG_DIR" > "$D/env"
printf '%s\n' '{"type":"system","subtype":"init","session_id":"mc-claude","model":"opus"}'
IFS= read -r turn || exit 0
: > "$D/turn-read"
while [ ! -f "$D/done" ]; do sleep 0.05; done
printf '%s\n' '{"type":"result","subtype":"success","is_error":false,"session_id":"mc-claude","result":"ok"}'
`
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
	opts := w.opts()
	opts.NoSeed = true
	opts.AgentHome, opts.Account = home, account
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	pr, pw := io.Pipe()
	l := &mcClaudeLaunch{t: t, dir: state, stdin: pw, out: &mcLockedBuffer{}, done: make(chan error, 1), cancel: cancel}
	go func() { l.done <- Chat(ctx, opts, pr, l.out) }()
	_, _ = pw.Write([]byte("{\"text\":\"mode contract turn\"}\n"))
	deadline := time.Now().Add(15 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join(state, "turn-read")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			l.finish()
			t.Fatalf("the fake claude never received the turn; output:\n%s", l.out.String())
		}
		time.Sleep(25 * time.Millisecond)
	}
	l.parse()
	return l
}

func (l *mcClaudeLaunch) parse() {
	raw, err := os.ReadFile(filepath.Join(l.dir, "argv"))
	if err != nil {
		l.t.Fatal(err)
	}
	args := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	l.matchers = map[string]bool{}
	for i, a := range args {
		if i+1 >= len(args) {
			break
		}
		switch a {
		case "--permission-mode":
			l.permissionMode = args[i+1]
		case "--disallowedTools":
			l.wall = mcWallEntry.FindAllString(args[i+1], -1)
		case "--settings":
			var cfg struct {
				Hooks struct {
					PreToolUse []struct {
						Matcher string `json:"matcher"`
						Hooks   []struct {
							Command string `json:"command"`
						} `json:"hooks"`
					} `json:"PreToolUse"`
				} `json:"hooks"`
			}
			if err := json.Unmarshal([]byte(args[i+1]), &cfg); err != nil {
				l.t.Fatalf("settings JSON: %v", err)
			}
			for _, h := range cfg.Hooks.PreToolUse {
				for _, m := range strings.Split(h.Matcher, "|") {
					l.matchers[m] = true
				}
				for _, c := range h.Hooks {
					if m := mcSockArg.FindStringSubmatch(c.Command); m != nil {
						l.sock = m[1]
					}
				}
			}
		}
	}
	l.env = map[string]string{}
	if raw, err := os.ReadFile(filepath.Join(l.dir, "env")); err == nil {
		for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
			if k, v, ok := strings.Cut(line, "="); ok {
				l.env[k] = v
			}
		}
	}
}

func (l *mcClaudeLaunch) finish() {
	_ = os.WriteFile(filepath.Join(l.dir, "done"), nil, 0o600)
	_ = l.stdin.Close()
	select {
	case <-l.done:
	case <-time.After(10 * time.Second):
		l.cancel()
	}
	l.cancel()
}

// walled reports whether the argv --disallowedTools wall refuses the call
// before any hook or card (claude matches the command prefix).
func (l *mcClaudeLaunch) walled(tool, command string) bool {
	for _, entry := range l.wall {
		if tool != "Bash" && entry == tool {
			return true
		}
		if tool == "Bash" && strings.HasPrefix(entry, "Bash(") && strings.HasSuffix(entry, ":*)") {
			prefix := strings.TrimSuffix(strings.TrimPrefix(entry, "Bash("), ":*)")
			if command == prefix || strings.HasPrefix(command, prefix+" ") {
				return true
			}
		}
	}
	return false
}

// ask sends one hook request to the live gate and returns the outcome: a card
// (answered with deny) or the gate's own allow or deny.
func (l *mcClaudeLaunch) ask(tool string, input map[string]string) mcObservation {
	t := l.t
	conn, err := net.DialTimeout("unix", l.sock, 2*time.Second)
	if err != nil {
		t.Fatalf("cannot reach the live permission gate %q: %v", l.sock, err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(8 * time.Second))
	id := "mc-" + randomNonce()
	raw, _ := json.Marshal(input)
	if err := json.NewEncoder(conn).Encode(hookPayload{Cwd: filepath.Dir(l.dir), ToolName: tool, ToolUseID: id, ToolInput: raw}); err != nil {
		t.Fatal(err)
	}
	reply := make(chan permDecision, 1)
	go func() {
		var d permDecision
		_ = json.NewDecoder(conn).Decode(&d)
		reply <- d
	}()
	cards := 0
	answered := false
	deadline := time.After(8 * time.Second)
	for {
		select {
		case d := <-reply:
			switch {
			case cards > 0:
				return mcObservation{mcCard, fmt.Sprintf("cards=%d", cards)}
			case d.Decision == "allow":
				return mcObservation{mcAllow, "gate allowed"}
			default:
				return mcObservation{mcRefuse, "gate denied: " + d.Reason}
			}
		case <-time.After(20 * time.Millisecond):
			if !answered && strings.Contains(l.out.String(), `"confirm_id":"`+id+`"`) {
				cards, answered = 1, true
				line, _ := json.Marshal(decisionLine{ConfirmID: id, Decision: "deny", Reason: "mode contract deny"})
				_, _ = l.stdin.Write(append(line, '\n'))
			}
		case <-deadline:
			t.Fatalf("the gate gave no decision for %s (cards=%d)", tool, cards)
		}
	}
}

func mcClaudeObserve(w *mcWorld) map[mcStep]mcObservation {
	l := mcClaudeStart(w, "", "")
	defer l.finish()
	out := map[mcStep]mcObservation{}
	for _, step := range mcPolicySteps {
		spec := mcStepSpec(w, step)
		tool, input := "Bash", map[string]string{"command": spec.Command}
		switch step {
		case mcRead:
			tool, input = "Read", map[string]string{"file_path": spec.Path}
		case mcSearch:
			tool, input = "Grep", map[string]string{"pattern": "fixture", "path": w.root}
		case mcEdit:
			tool, input = "Edit", map[string]string{"file_path": spec.Path, "old_string": "a", "new_string": "b"}
		}
		detail := fmt.Sprintf("permission-mode=%s gate=%v", l.permissionMode, l.sock != "")
		switch {
		case tool == "Bash" && l.walled("Bash", input["command"]):
			out[step] = mcObservation{mcRefuse, "argv wall refuses it before any card; " + detail}
		case l.permissionMode == mcPlan && (tool == "Bash" || tool == "Edit"):
			out[step] = mcObservation{mcBlocked, "claude's native plan mode blocks it; " + detail}
		case l.matchers[tool] && l.sock != "":
			o := l.ask(tool, input)
			o.Detail += "; " + detail
			out[step] = o
		default:
			out[step] = mcObservation{mcAllow, "the gate is not asked for this tool; " + detail}
		}
	}
	return out
}

func mcClaudeAccount(w *mcWorld) mcObservation {
	run := func(home, account string) string {
		l := mcClaudeStart(w, home, account)
		defer l.finish()
		return l.env["CLAUDE_CONFIG_DIR"]
	}
	defaultRoot := run("", "")
	if defaultRoot == "" {
		defaultRoot = filepath.Join(w.home, ".claude")
	}
	return mcAccountVerdict(run(w.accountHome, "named"), w.accountHome, defaultRoot)
}

func TestClaudeWatchedFullAskDoesNotCardOrdinaryToolsOrDisclosedLift(t *testing.T) {
	w := mcNewWorld(t, mcFull)
	parityPolicy(t, w.root, paritySource{
		owner:   "ask = [\"make release\"]\nfloor_mode = \"disclosed\"\nunsafe_allow = [\"git push\"]",
		verdict: "ask",
	})
	l := mcClaudeStart(w, "", "")
	defer l.finish()
	if l.sock == "" || !l.matchers["Bash"] || l.walled("Bash", mcAskCommand) {
		t.Fatal("owner Ask did not arm the watched Full gate")
	}
	if got := l.ask("Bash", map[string]string{"command": mcAskCommand}); got.Outcome != mcCard {
		t.Fatalf("owner Ask = %+v, want a card", got)
	}
	path := filepath.Join(w.root, "fixture.txt")
	for _, c := range []struct {
		tool  string
		input map[string]string
	}{
		{"Bash", map[string]string{"command": "git status"}},
		{"Edit", map[string]string{"file_path": path, "old_string": "fixture", "new_string": "edited"}},
		{"Read", map[string]string{"file_path": path}},
		{"Bash", map[string]string{"command": "git push origin main"}},
	} {
		if l.walled(c.tool, c.input["command"]) {
			t.Errorf("%s %q was blocked by the native wall", c.tool, c.input["command"])
			continue
		}
		if l.matchers[c.tool] {
			if got := l.ask(c.tool, c.input); got.Outcome != mcAllow {
				t.Errorf("%s %q = %+v, want allow with no card", c.tool, c.input["command"], got)
			}
		}
	}
}
