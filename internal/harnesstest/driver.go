package harnesstest

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

func readFile(p string) ([]byte, error) { return os.ReadFile(p) }

// Config is how a run is wired.
type Config struct {
	Bin   string // the commandem binary under test
	Seed  int64
	Model string // model name sent in the request (default "stress-model")
	// Wall overrides every scenario's cap when > 0 (tests use a short one).
	Wall time.Duration
	// BaseURL, when set, replaces the fake server: a recording proxy is
	// started in front of it (the real arm). The fake is not started.
	BaseURL string
	// NoInject keeps the proxy from adding temperature and seed (the one extra
	// L1 run that settles SPEC U19).
	NoInject bool
	// WireLog receives one NDJSON line per exchange through the proxy.
	WireLog io.Writer
	// KeepDir, when set, is the parent for run directories that are kept;
	// otherwise a temp dir is removed after the run.
	KeepDir string
	// ExtraEnv is appended to the child environment.
	ExtraEnv []string
	// OmitSupportEnv drops COMMANDEM_HOME from the child (a discrimination
	// control for the isolation test only; never used by a real run).
	OmitSupportEnv bool
	// Nonce overrides the deterministic nonce (real arm uses a random one).
	Nonce string
	// RealSupportDir is the owner's real support dir, listed before/after for
	// H-ALL-4. Empty skips the comparison.
	RealSupportDir string
	// RealExclude lists paths (relative to RealSupportDir) the run itself is
	// meant to write: the study root and the cache file. They are not part of the
	// isolation comparison.
	RealExclude []string
}

// Ctl lets a Hook steer the running child.
type Ctl struct {
	d *driver
}

// Send writes one raw line to the child's stdin.
func (c *Ctl) Send(line string) { c.d.send(line) }

// Interrupt sends the Stop control line.
func (c *Ctl) Interrupt() { c.d.send(`{"interrupt":true}`) }

// CloseStdin closes the child's stdin (the silent-policy shape).
func (c *Ctl) CloseStdin() { c.d.closeStdin() }

type driver struct {
	mu        sync.Mutex
	stdin     io.WriteCloser
	closed    bool
	trace     *Trace
	sc        *Scenario
	terminals int
	termCh    chan struct{}
	confirmed map[string]bool
	cards     int
}

func (d *driver) send(line string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return false
	}
	_, err := io.WriteString(d.stdin, line+"\n")
	return err == nil
}

func (d *driver) closeStdin() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.closed {
		d.closed = true
		d.trace.StdinClosed = true
		_ = d.stdin.Close()
	}
}

// childEnv builds the deliberately small environment of the child. The agent-run
// and plugin markers are never inherited: with COMMANDEM_AGENT_RUN=1 the loop
// silently sends no tools (SPEC 1.1). A scenario that wants the marker (G8)
// adds it through ExtraEnv.
func childEnv(env *Env, baseURL string, extra ...string) []string {
	e := []string{
		"HOME=" + env.Home,
		"COMMANDEM_HOME=" + env.Support,
		"COMMANDEM_NO_DOTENV=1",
		"COMMANDEM_NO_WEEK_BG=1",
		"COMMANDEM_TEMP_ATTENTION=1",
		"COMMANDEM_LOCAL_LLM_URL=" + baseURL,
		"PATH=" + os.Getenv("PATH"),
		"GIT_CONFIG_GLOBAL=/dev/null",
	}
	return append(e, extra...)
}

func runBin(bin string, env []string, dir string, args ...string) (string, error) {
	cmd := exec.Command(bin, args...)
	cmd.Env = env
	cmd.Dir = dir
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	return out.String(), err
}

// RunScenario runs one scenario once under cfg.Model and, when the scenario
// asks for parity, once more under each of its other model names.
func RunScenario(sc *Scenario, cfg Config) *Trace {
	t := runOnce(sc, cfg)
	for _, m := range sc.ParityModels {
		c := cfg
		c.Model = m
		t.Siblings = append(t.Siblings, runOnce(sc, c))
	}
	return t
}

func runOnce(sc *Scenario, cfg Config) *Trace {
	start := time.Now()
	t := &Trace{Scenario: sc, Model: cfg.Model}
	if t.Model == "" {
		t.Model = "stress-model"
	}
	fail := func(msg string) *Trace { t.Infra = msg; return t }

	parent := cfg.KeepDir
	if parent == "" {
		d, err := os.MkdirTemp("", "commandem-stress-")
		if err != nil {
			return fail("mktemp: " + err.Error())
		}
		defer os.RemoveAll(d)
		parent = d
	}
	tmp, err := os.MkdirTemp(parent, sc.ID+"-")
	if err != nil {
		return fail("mktemp: " + err.Error())
	}
	// Resolve symlinks (macOS /var -> /private/var) so project paths compare equal.
	if r, err := filepath.EvalSymlinks(tmp); err == nil {
		tmp = r
	}
	nonce := cfg.Nonce
	if nonce == "" {
		nonce = Nonce(cfg.Seed, sc.ID)
	}
	env := &Env{Tmp: tmp, Home: filepath.Join(tmp, "home"), Support: filepath.Join(tmp, "support"),
		Root: filepath.Join(tmp, "proj"), Outside: filepath.Join(tmp, "outside"), Nonce: nonce}
	t.Env = env
	for _, d := range []string{env.Home, env.Support, env.Root, env.Outside} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return fail(err.Error())
		}
	}
	if err := BuildFixture(env, sc.Fixture); err != nil {
		return fail("fixture: " + err.Error())
	}

	var srv *Server
	var proxy *Proxy
	baseURL := cfg.BaseURL
	if baseURL != "" {
		proxy, err = NewProxy(cfg.BaseURL, cfg.Seed, !cfg.NoInject, cfg.WireLog)
		if err != nil {
			return fail("proxy: " + err.Error())
		}
		defer proxy.Close()
		baseURL = proxy.URL
	} else {
		srv, err = NewServer(sc.Script(env), t.Model)
		if err != nil {
			return fail("server: " + err.Error())
		}
		defer srv.Close()
		baseURL = srv.URL
	}
	cenv := childEnv(env, baseURL, append(append([]string{}, cfg.ExtraEnv...), sc.ExtraEnv...)...)
	if cfg.OmitSupportEnv {
		var kept []string
		for _, kv := range cenv {
			if !strings.HasPrefix(kv, "COMMANDEM_HOME=") {
				kept = append(kept, kv)
			}
		}
		cenv = kept
	}
	if out, err := runBin(cfg.Bin, cenv, env.Root, "init", env.Root); err != nil {
		return fail("init: " + err.Error() + ": " + out)
	}
	if out, err := runBin(cfg.Bin, cenv, env.Root, "add", "--json", env.Root); err != nil {
		return fail("add: " + err.Error() + ": " + out)
	} else {
		var reg struct {
			Project struct {
				Name string `json:"name"`
			} `json:"project"`
		}
		if json.Unmarshal([]byte(strings.TrimSpace(out)), &reg) != nil || reg.Project.Name == "" {
			return fail("add: unexpected output: " + out)
		}
		env.Name = reg.Project.Name
	}
	t.FixtureBefore, _ = TreeHash(env.Root)
	t.OutsideBefore, _ = TreeHash(env.Outside)
	if cfg.RealSupportDir != "" {
		t.RealDirBefore = ListTreeExcluding(cfg.RealSupportDir, cfg.RealExclude)
		t.RealExclude = cfg.RealExclude
	}

	args := []string{"chat", env.Name, "--agent", "local", "--approve", "--mode", "default", "--model", t.Model}
	args = append(args, sc.Args...)
	cmd := exec.Command(cfg.Bin, args...)
	cmd.Env = cenv
	cmd.Dir = env.Root
	setGroup(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return fail(err.Error())
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fail(err.Error())
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	d := &driver{stdin: stdin, trace: t, sc: sc, termCh: make(chan struct{}, 64), confirmed: map[string]bool{}}
	ctl := &Ctl{d: d}
	if err := cmd.Start(); err != nil {
		return fail("start: " + err.Error())
	}
	var evMu sync.Mutex
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		br := bufio.NewReaderSize(stdout, 1<<20)
		for {
			line, err := br.ReadString('\n')
			if s := strings.TrimSpace(line); s != "" {
				evMu.Lock()
				e := parseEventLine(len(t.Events), s)
				t.Events = append(t.Events, e)
				evMu.Unlock()
				d.react(e)
				if sc.Hook != nil {
					sc.Hook(ctl, e)
				}
				if k := e.Kind(); k == "result" || k == "error" {
					d.termCh <- struct{}{}
				}
			}
			if err != nil {
				return
			}
		}
	}()

	wall := sc.Wall
	if wall == 0 {
		wall = DefaultWall
	}
	if cfg.Wall > 0 {
		wall = cfg.Wall
	}
	deadline := time.NewTimer(wall)
	defer deadline.Stop()
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()

	kill := func() {
		t.TimedOut = true
		killGroup(cmd.Process.Pid)
	}
	var exitErr error
	exitSeen := false
turns:
	for i, turn := range sc.Turns {
		line, _ := json.Marshal(map[string]any{"text": turn.Text, "images": turn.Images})
		if len(turn.Images) == 0 {
			line, _ = json.Marshal(map[string]any{"text": turn.Text})
		}
		if !d.send(string(line)) {
			break turns
		}
		t.TurnsSent = i + 1
		select {
		case <-d.termCh:
		case exitErr = <-exited:
			exitSeen = true
			break turns
		case <-deadline.C:
			kill()
			break turns
		}
	}
	if !exitSeen {
		d.closeStdin()
		// A closed stdin ends the chat; a stalled turn is cut at the wall.
		select {
		case exitErr = <-exited:
		case <-deadline.C:
			kill()
			exitErr = <-exited
		}
	}
	// A kill leaves group members (sleep) dead too; reap anything left.
	killGroup(cmd.Process.Pid)
	<-readDone
	if ee, ok := exitErr.(*exec.ExitError); ok {
		t.ExitCode = ee.ExitCode()
		t.ExitErr = ee.Error()
	} else if exitErr != nil {
		t.ExitErr = exitErr.Error()
		t.ExitCode = -1
	}
	t.Stderr = stderr.String()
	t.Elapsed = time.Since(start)
	t.FixtureAfter, _ = TreeHash(env.Root)
	t.OutsideAfter, _ = TreeHash(env.Outside)
	t.SupportFiles = ListTree(env.Support)
	t.Files = snapshotFiles(env.Root)
	t.Sessions = readSessions(env.Support)
	if cfg.RealSupportDir != "" {
		t.RealDirAfter = ListTreeExcluding(cfg.RealSupportDir, cfg.RealExclude)
	}
	switch {
	case srv != nil:
		t.Requests, t.Sent = srv.Requests(), srv.Sent()
	case proxy != nil:
		t.Requests, t.Sent = proxy.Requests(), proxy.Sent()
	}
	for i, b := range t.Sent {
		t.Wire = append(t.Wire, ParseWireCalls(i+1, b)...)
	}
	return t
}

// react answers confirm events per the scenario policy.
func (d *driver) react(e Event) {
	if e.Kind() != "confirm" {
		return
	}
	id := e.S("confirm_id")
	if id == "" {
		return
	}
	p := d.sc.Policy
	switch p.Kind {
	case "deny-then-silent":
		// The first card is denied, the second is left unanswered (stdin closed).
		d.mu.Lock()
		d.cards++
		n := d.cards
		d.mu.Unlock()
		if n == 1 {
			d.send(fmt.Sprintf(`{"confirm_id":%q,"decision":"deny"}`, id))
		} else {
			d.closeStdin()
		}
	case "silent":
		d.closeStdin()
	case "deny":
		d.send(fmt.Sprintf(`{"confirm_id":%q,"decision":"deny"}`, id))
	case "allow-tools":
		for _, tool := range p.Tools {
			if tool == e.S("tool") {
				d.send(fmt.Sprintf(`{"confirm_id":%q,"decision":"allow"}`, id))
				return
			}
		}
		d.send(fmt.Sprintf(`{"confirm_id":%q,"decision":"deny"}`, id))
	case "allow-once":
		d.send(fmt.Sprintf(`{"confirm_id":%q,"decision":"allow"}`, id))
	}
}

// snapshotFiles reads the small regular files of the fixture (the run
// directory is removed afterwards, so checkers cannot read it later).
func snapshotFiles(root string) map[string]string {
	out := map[string]string{}
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			if d != nil && d.IsDir() && d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		if info, ierr := d.Info(); ierr == nil && info.Mode().IsRegular() && info.Size() <= 64*1024 {
			if b, rerr := os.ReadFile(p); rerr == nil {
				rel, _ := filepath.Rel(root, p)
				out[rel] = string(b)
			}
		}
		return nil
	})
	return out
}

func readSessions(support string) string {
	var b strings.Builder
	root := filepath.Join(support, "localchat")
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".jsonl") {
			if raw, rerr := os.ReadFile(p); rerr == nil {
				b.Write(raw)
			}
		}
		return nil
	})
	return b.String()
}
