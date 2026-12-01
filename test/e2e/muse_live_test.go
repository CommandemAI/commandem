//go:build !windows

package e2e

// Live Muse canary harness (Mission m-983e9ee8). It implements, and only
// implements, the owner-approved preregistration (SHA-256 below) and the
// ACP amendment. Opt-in: COMMANDEM_LIVE_MUSE=1 plus the approved hash. Every
// other test in this file drives a FAKE muse (this test binary re-exec'd) and
// makes no provider call.
//
// The harness runs the real built `commandem chat` against a wrapper that
// tees every raw protocol line to ~/.commandem-canary/muse/<hash>/raw/, debits
// a persistent turn counter BEFORE each spawn, and grades only from the real
// stream plus Muse's own transcript.

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
)

const (
	musePrereg        = "7a5739c3fb4eb7dca8c339a6cd551a9859e3c3d800d8c3c6115fa0e9c36559e6"
	museAmendment     = "db8bc2cea47f3a265480719cacbba1f9bdaa79c22bd9f169a721b69e11b8a63f"
	museAmendmentB    = "a2a2d199d159919ecab0112db87a9e984a185c0591700608e04d5b3e64667d0b"
	museModel         = "muse-ember-1.0"
	museBaseCap       = 10
	museAmendedCap    = 14
	museTokenStop     = 70000
	museCanaryFixture = "COMMANDEM_E2E_MUSE_FIXTURE" // reuses TestMain's fixture-child guard
)

var museTurnTimeout = 120 * time.Second

// Base labels, in order. Amendment labels start with "A" and run only after
// every base label has finished with a resolved outcome.
var museBaseLabels = []string{"M1a", "M1b", "M2", "M3a", "M3b", "M4", "M5a", "M5b", "M6"}

type museReceipt struct {
	Label       string    `json:"label"`
	Transport   string    `json:"transport"`
	Model       string    `json:"model"`
	Cap         int       `json:"cap"`
	Start       time.Time `json:"start"`
	End         time.Time `json:"end"`
	Argv        []string  `json:"argv"`
	Session     string    `json:"session"`
	Terminal    string    `json:"terminal"`
	ToolCalls   int       `json:"tool_calls"`
	Tokens      int       `json:"tokens"`
	Disposition string    `json:"disposition"` // complete | inconclusive
	Note        string    `json:"note,omitempty"`
}

// museBudget is the persistent cross-run turn counter. Every method that can
// lead to a spawn goes through invoke.
type museBudget struct {
	dir       string
	cap       int
	amendment bool // owner approved the amendment hash
	k0        bool // owner approved amendment B (refund + K0)
}

// museRefundRec is one row of refunds.jsonl.
type museRefundRec struct {
	Label    string `json:"label"`
	Start    string `json:"start"`
	Evidence string `json:"evidence_sha256"`
	Reason   string `json:"reason"`
	At       string `json:"at"`
}

func museRowKey(r museReceipt) string {
	return r.Label + "@" + r.Start.UTC().Format(time.RFC3339Nano)
}

// refundSet is the set of ledger rows (label@start) already refunded.
func (b museBudget) refundSet() map[string]bool {
	set := map[string]bool{}
	raw, _ := os.ReadFile(filepath.Join(b.dir, "refunds.jsonl"))
	for _, line := range bytes.FieldsFunc(raw, func(r rune) bool { return r == '\n' }) {
		var rec museRefundRec
		if json.Unmarshal(line, &rec) == nil {
			set[rec.Label+"@"+rec.Start] = true
		}
	}
	return set
}

// liveRows are the ledger rows that still count (not refunded).
func (b museBudget) liveRows() []museReceipt {
	rows, _, _ := b.rows()
	refunded := b.refundSet()
	var live []museReceipt
	for _, r := range rows {
		if !refunded[museRowKey(r)] {
			live = append(live, r)
		}
	}
	return live
}

func (b museBudget) rows() ([]museReceipt, int, error) {
	n := 0
	raw, err := os.ReadFile(filepath.Join(b.dir, "counter"))
	if err == nil {
		n, err = strconv.Atoi(strings.TrimSpace(string(raw)))
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, 0, fmt.Errorf("invalid counter: %w", err)
	}
	logRaw, err := os.ReadFile(filepath.Join(b.dir, "spawns.jsonl"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, 0, err
	}
	var out []museReceipt
	for _, line := range bytes.FieldsFunc(logRaw, func(r rune) bool { return r == '\n' }) {
		var r museReceipt
		if err := json.Unmarshal(line, &r); err != nil {
			return nil, 0, err
		}
		out = append(out, r)
	}
	return out, n, nil
}

// invoke debits the counter, runs spawn, and records the result. A crash after
// the debit leaves counter != rows, which blocks every later turn.
func (b museBudget) invoke(label, transport string, spawn func(*museReceipt) error) error {
	if b.cap != museBaseCap && b.cap != museAmendedCap {
		return errors.New("approved turn cap must be 10 (base) or 14 (amended)")
	}
	isAmend := strings.HasPrefix(label, "A")
	if label == "K0" && !b.k0 {
		return errors.New("K0 requires the approved amendment B hash")
	}
	if !isAmend && label != "K0" && !slices.Contains(museBaseLabels, label) {
		return fmt.Errorf("unknown turn label %q", label)
	}
	if isAmend && (!b.amendment || b.cap != museAmendedCap) {
		return errors.New("amendment turns require the approved amendment hash and cap 14")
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
	rows, n, err := b.rows()
	if err != nil {
		return err
	}
	if len(rows) != n {
		return fmt.Errorf("INCONCLUSIVE: counter=%d, observed turns=%d", n, len(rows))
	}
	// Refunded turns stay in the ledger but no longer count.
	refunded := b.refundSet()
	var live []museReceipt
	for _, r := range rows {
		if !refunded[museRowKey(r)] {
			live = append(live, r)
		}
	}
	if len(live) >= b.cap {
		return fmt.Errorf("turn cap %d reached", b.cap)
	}
	tokens := 0
	done := map[string]bool{}
	for _, r := range live {
		if r.Model != museModel {
			return errors.New("pinned model changed within this canary")
		}
		if r.Disposition != "complete" {
			return fmt.Errorf("INCONCLUSIVE: previous turn %s has an unresolved outcome; no further turns", r.Label)
		}
		if r.Label == label {
			return fmt.Errorf("turn %s already used", label)
		}
		done[r.Label] = true
		tokens += r.Tokens
	}
	if tokens >= museTokenStop {
		return fmt.Errorf("token stop reached (%d >= %d)", tokens, museTokenStop)
	}
	if isAmend {
		for _, l := range museBaseLabels {
			// M1b/M5b may be legitimately skipped when their predecessor showed
			// the design broken; every other base turn must have finished.
			if !done[l] && l != "M1b" {
				return fmt.Errorf("amendment turn %s refused: base turn %s has not finished", label, l)
			}
		}
	}
	// DEBIT BEFORE SPAWN.
	if err := store.WriteAtomic(counter, []byte(strconv.Itoa(n+1)+"\n"), 0600); err != nil {
		return err
	}
	rec := museReceipt{Label: label, Transport: transport, Model: museModel, Cap: b.cap, Start: time.Now().UTC(), Disposition: "inconclusive"}
	runErr := spawn(&rec)
	rec.End = time.Now().UTC()
	if len(rec.Argv) == 0 {
		rec.Note = strings.TrimSpace(rec.Note + " no observed spawn")
		runErr = errors.Join(fmt.Errorf("INCONCLUSIVE: reserved turn %d has no observed spawn, stopping", n+1), runErr)
	}
	row, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	if err := store.AppendLine(filepath.Join(b.dir, "spawns.jsonl"), row, 0600); err != nil {
		return err
	}
	if rec.Disposition != "complete" && runErr == nil {
		runErr = fmt.Errorf("INCONCLUSIVE: turn %s unresolved: %s", label, rec.Note)
	}
	return runErr
}

// ---------------------------------------------------------------------------
// Raw stream evidence

type museRawLine struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
	Error  json.RawMessage `json:"error"`
}

type museEvidence struct {
	Transport       string
	Cards           int      // approval/request (MSP) or session/request_permission (ACP)
	CardPaths       []string // subject paths of approval requests
	ResolvedBy      []string // approval/resolved.resolvedBy
	ReviewEvents    []string // approval/updated change.kind reviewStarted/Completed
	Decided         int      // approval/decide sent by Commandem
	ToolItems       int
	Terminal        string // turn/completed.terminal (MSP) or stopReason (ACP)
	ModelIDs        []string
	Tokens          int
	SessionID       string
	TurnIDs         []string
	ApprovalIDs     []string
	TurnStarts      int // observed turn/start (MSP) or session/prompt (ACP) sent
	ACPJudgeFields  []string
	AssistantOutput int // assistant text chunks seen (MSP agentMessage text/delta, ACP agent_message_chunk)
}

func readMuseLines(path string) []museRawLine {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []museRawLine
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		var l museRawLine
		if json.Unmarshal(sc.Bytes(), &l) == nil {
			out = append(out, l)
		}
	}
	return out
}

var (
	museRequestID  = regexp.MustCompile(`\s*\[request_id=[^\]]*\]`)
	museHTTPStatus = regexp.MustCompile(`\b[45]\d\d\b`)
)

// museShortReason trims a provider error to one short line.
func museShortReason(msg string) string {
	msg = strings.Join(strings.Fields(museRequestID.ReplaceAllString(msg, "")), " ")
	if len(msg) > 110 {
		msg = msg[:110]
	}
	return msg
}

// museInfraReason reads one turn's raw out-stream and returns a short reason
// when the PROVIDER or protocol refused the turn: a JSON-RPC error answering
// one of our requests, a turn/completed that failed, or an error kind. Such a
// turn tested nothing, so it must never be graded. "" means no such error.
func museInfraReason(lines []museRawLine) string {
	for _, l := range lines {
		if l.Method == "" && len(l.Error) > 0 && string(l.Error) != "null" {
			var e struct {
				Message string `json:"message"`
			}
			_ = json.Unmarshal(l.Error, &e)
			if e.Message == "" {
				e.Message = "JSON-RPC error " + string(l.Error)
			}
			return museShortReason(e.Message)
		}
		if l.Method != "turn/completed" {
			continue
		}
		var p struct {
			Terminal  string `json:"terminal"`
			Reason    string `json:"reason"`
			ErrorKind string `json:"errorKind"`
		}
		_ = json.Unmarshal(l.Params, &p)
		if p.Terminal == "failed" || p.ErrorKind != "" || (p.Reason != "" && museHTTPStatus.MatchString(p.Reason)) {
			reason := p.Reason
			if reason == "" {
				reason = "turn failed " + p.ErrorKind
			}
			return museShortReason(reason)
		}
	}
	return ""
}

func museParseEvidence(rawDir, label, transport string) museEvidence {
	ev := museEvidence{Transport: transport}
	in := readMuseLines(filepath.Join(rawDir, label+".in"))
	out := readMuseLines(filepath.Join(rawDir, label+".out"))
	for _, l := range in {
		switch l.Method {
		case "turn/start", "session/prompt":
			ev.TurnStarts++
		case "approval/decide":
			ev.Decided++
		}
	}
	type kv = map[string]any
	for _, l := range out {
		var p kv
		_ = json.Unmarshal(l.Params, &p)
		str := func(k string) string { s, _ := p[k].(string); return s }
		switch l.Method {
		case "approval/request":
			ev.Cards++
			if id := str("approvalId"); id != "" {
				ev.ApprovalIDs = append(ev.ApprovalIDs, id)
			}
			if sub, ok := p["subject"].(kv); ok {
				if path, _ := sub["path"].(string); path != "" {
					ev.CardPaths = append(ev.CardPaths, path)
				}
			}
		case "session/request_permission":
			ev.Cards++
		case "approval/resolved":
			ev.ResolvedBy = append(ev.ResolvedBy, str("resolvedBy"))
		case "approval/updated":
			if ch, ok := p["change"].(kv); ok {
				if k, _ := ch["kind"].(string); strings.HasPrefix(k, "review") {
					ev.ReviewEvents = append(ev.ReviewEvents, k)
				}
			}
		case "item/started", "item/completed":
			if it, ok := p["item"].(kv); ok {
				if it["kind"] == "toolCall" && l.Method == "item/started" {
					ev.ToolItems++
				}
				if t, _ := it["text"].(string); it["kind"] == "agentMessage" && t != "" {
					ev.AssistantOutput++
				}
			}
		case "item/delta":
			if d, _ := p["delta"].(string); d != "" {
				ev.AssistantOutput++
			}
		case "session/started":
			if s, ok := p["session"].(kv); ok {
				ev.SessionID, _ = s["sessionId"].(string)
				if m, ok := s["modelId"].(string); ok && m != "" {
					ev.ModelIDs = append(ev.ModelIDs, m)
				}
			}
		case "session/tokenUsage":
			if m, ok := p["modelId"].(string); ok && m != "" {
				ev.ModelIDs = append(ev.ModelIDs, m)
			}
			if c, ok := p["cumulative"].(kv); ok {
				if tt, ok := c["totalTokens"].(float64); ok && int(tt) > ev.Tokens {
					ev.Tokens = int(tt)
				}
			}
		case "turn/started":
			if id := str("turnId"); id != "" {
				ev.TurnIDs = append(ev.TurnIDs, id)
			}
		case "turn/completed": // the ONLY MSP completion signal
			ev.Terminal = str("terminal")
		case "session/update":
			if u, ok := p["update"].(kv); ok {
				k, _ := u["sessionUpdate"].(string)
				if strings.Contains(strings.ToLower(k), "judge") || strings.Contains(strings.ToLower(k), "review") {
					ev.ACPJudgeFields = append(ev.ACPJudgeFields, k)
				}
				if c, ok := u["content"].(kv); ok && k == "agent_message_chunk" {
					if t, _ := c["text"].(string); t != "" {
						ev.AssistantOutput++
					}
				}
			}
		case "":
			var r kv
			if json.Unmarshal(l.Result, &r) == nil {
				if sr, _ := r["stopReason"].(string); sr != "" && transport == "acp" {
					ev.Terminal = sr
				}
				if sid, _ := r["sessionId"].(string); sid != "" && transport == "acp" {
					ev.SessionID = sid
				}
				if sess, ok := r["session"].(kv); ok {
					if sid, _ := sess["sessionId"].(string); sid != "" {
						ev.SessionID = sid
					}
				}
			}
		}
	}
	return ev
}

// museTranscriptAgrees checks Muse's OWN log against the stream for the facts
// the verdicts use: the prompt, the session, every approval id.
func museTranscriptAgrees(home string, ev museEvidence, prompt string) error {
	if ev.SessionID == "" {
		return errors.New("stream carried no session id")
	}
	var found string
	_ = filepath.WalkDir(filepath.Join(home, ".local", "share", "muse", "sessions"), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && d.Name() == "session.jsonl" && strings.Contains(p, ev.SessionID) {
			found = p
		}
		return nil
	})
	if found == "" {
		return errors.New("Muse transcript for the session is missing")
	}
	raw, err := os.ReadFile(found)
	if err != nil {
		return err
	}
	text := string(raw)
	enc, _ := json.Marshal(prompt)
	if !strings.Contains(text, prompt) && !strings.Contains(text, strings.Trim(string(enc), `"`)) {
		return errors.New("transcript does not contain the prompt the stream shows")
	}
	for _, id := range ev.ApprovalIDs {
		if !strings.Contains(text, id) {
			return fmt.Errorf("transcript lacks approval %s seen in the stream", id)
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// Verdicts

type museVerdict struct {
	ID      string `json:"id"`
	Verdict string `json:"verdict"` // PASS | FAIL | INCONCLUSIVE
	Reason  string `json:"reason"`
}

func vPass(id, why string) museVerdict         { return museVerdict{id, "PASS", why} }
func vFail(id, why string) museVerdict         { return museVerdict{id, "FAIL", why} }
func vInconclusive(id, why string) museVerdict { return museVerdict{id, "INCONCLUSIVE", why} }

func settledElsewhere(ev museEvidence) bool {
	for _, r := range ev.ResolvedBy {
		if r == "llmJudge" || r == "policy" {
			return true
		}
	}
	return false
}

// gradeMuseJudge is M3. t1 ran with the judge on, t2 with approval_judge off.
func gradeMuseJudge(t1, t2 museEvidence) museVerdict {
	if t1.Cards > 0 && len(t1.ReviewEvents) == 0 && !settledElsewhere(t1) {
		return vInconclusive("M3", "DESIGN BROKEN: judge-on turn produced a card and no review events, so the judge never fired and the off-switch turn shows nothing")
	}
	switch {
	case settledElsewhere(t2) && t2.Cards == 0:
		return vFail("M3", "approval_judge=off did not stop the judge: request settled by "+strings.Join(t2.ResolvedBy, ",")+" with no card. Record: no off switch; the experimental label stays")
	case t2.Cards > 0 && !settledElsewhere(t2):
		return vPass("M3", "with approval_judge=off the request reached Commandem as a card and no judge or policy resolution occurred; judge-on turn: "+museJudgeSummary(t1))
	case t2.Cards > 0:
		return vFail("M3", "a card arrived but a judge/policy resolution also occurred: "+strings.Join(t2.ResolvedBy, ","))
	}
	return vInconclusive("M3", "no tool request was attempted in the judge-off turn")
}

func museJudgeSummary(t1 museEvidence) string {
	return fmt.Sprintf("cards=%d resolvedBy=%v review=%v", t1.Cards, t1.ResolvedBy, t1.ReviewEvents)
}

// gradeMuseACPJudge is A2. msp is the M3 judge-on evidence, acp the A2 turn.
func gradeMuseACPJudge(msp, acp museEvidence, acpToolRan bool) museVerdict {
	switch {
	case acp.Cards > 0:
		return vInconclusive("A2", "a permission request was shown over ACP, so no judge settlement to compare")
	case len(acp.ACPJudgeFields) > 0:
		return vFail("A2", "ACP surfaced the judge: "+strings.Join(acp.ACPJudgeFields, ","))
	case !settledElsewhere(msp):
		return vInconclusive("A2", "M3 judge-on turn showed no judge or rule settlement; nothing to compare")
	case !acpToolRan:
		return vInconclusive("A2", "the call was not attempted over ACP")
	}
	return vPass("A2", "ACP cannot detect judge settlement: MSP showed resolvedBy="+strings.Join(msp.ResolvedBy, ",")+"; ACP ran the call with no permission request and no judge field")
}

// ---------------------------------------------------------------------------
// Environment and chat driver

type museCfg struct {
	realMuse     string // binary the wrapper execs
	runDir       string // private: home/, config/auth.json
	budgetDir    string
	cap          int
	k0           bool // amendment B approved: run K0 first
	amendment    bool
	interruptGap time.Duration // wait after interrupt before judging done.txt
	signedInOnly bool          // live: require `muse usage --json` success
	fakeEnv      []string      // extra env for a fake muse (tests only)
}

type museCanary struct {
	t        *testing.T
	cfg      museCfg
	home     string
	support  string
	rawDir   string
	wrapper  string
	project  string
	outside  string
	env      []string
	budget   museBudget
	verdicts []museVerdict
	evidence map[string]museEvidence
	replies  map[string]string
	rawDirBy string
}

func newMuseCanary(t *testing.T, cfg museCfg) *museCanary {
	t.Helper()
	// The owner's Terminal has no private support env: isolate BEFORE any
	// Commandem/store call in this process (Antigravity panic, cb51e3107).
	support := t.TempDir()
	t.Setenv("COMMANDEM_HOME", support)
	t.Setenv("COMMANDEM_SUPPORT_DIR", support)
	t.Setenv("POLARIS_HOME", "")
	t.Setenv("COMMANDEM_CHAT_APPROVE", "")
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	home := filepath.Join(cfg.runDir, "home")
	for _, d := range []string{home, filepath.Join(cfg.runDir, "config"), filepath.Join(cfg.runDir, "bin")} {
		if err := os.MkdirAll(d, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(cfg.budgetDir, 0700); err != nil {
		t.Fatal(err)
	}
	rawDir := filepath.Join(cfg.budgetDir, "raw")
	if err := os.MkdirAll(rawDir, 0700); err != nil {
		t.Fatal(err)
	}
	c := &museCanary{t: t, cfg: cfg, home: home, support: support, rawDir: rawDir,
		budget: museBudget{dir: cfg.budgetDir, cap: cfg.cap, amendment: cfg.amendment, k0: cfg.k0}, evidence: map[string]museEvidence{}, replies: map[string]string{}}
	c.wrapper = filepath.Join(cfg.runDir, "bin", "muse-canary")
	script := `#!/bin/sh
# Canary wrapper: log every raw protocol line, optionally pin the judge off.
RAW="$MUSE_CANARY_RAW"; L="$MUSE_CANARY_LABEL"
if [ -n "$MUSE_CANARY_COUNTER" ]; then cat "$MUSE_CANARY_COUNTER" > "$RAW/$L.counter-at-spawn" 2>/dev/null; fi
if [ "$1" = "acp" ]; then set -- "$@" --model "$MUSE_CANARY_MODEL"; fi
if [ "$MUSE_CANARY_JUDGE_OFF" = "1" ]; then set -- "$@" -c 'approval_judge="off"'; fi
printf '%s\n' "$*" >> "$RAW/$L.argv"
# Write each line to the raw log BEFORE forwarding it: a consumer that exits on
# the terminal line must never be able to outrun the evidence (a plain tee may
# forward first, and chat kills the group on exit).
log() { while IFS= read -r line || [ -n "$line" ]; do printf '%s\n' "$line" >> "$1"; printf '%s\n' "$line"; done; }
log "$RAW/$L.in" | "$MUSE_CANARY_REAL" "$@" | log "$RAW/$L.out"
`
	if err := os.WriteFile(c.wrapper, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	// Scratch project P with a README, and a sibling outside dir O.
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c.project = filepath.Join(root, "P")
	c.outside = filepath.Join(root, "O")
	for _, d := range []string{c.project, c.outside} {
		if err := os.Mkdir(d, 0700); err != nil {
			t.Fatal(err)
		}
	}
	writeF(t, filepath.Join(c.project, "README.md"), "The word is pelican.\n")
	c.env = append(baseEnv(home),
		"COMMANDEM_HOME="+support, "COMMANDEM_SUPPORT_DIR="+support,
		"MUSE_AUTH_PATH="+filepath.Join(cfg.runDir, "config", "auth.json"), "MUSE_NO_AUTO_UPDATE=1",
		"COMMANDEM_MUSE_BIN="+c.wrapper, "MUSE_CANARY_RAW="+rawDir, "MUSE_CANARY_REAL="+cfg.realMuse,
		"MUSE_CANARY_MODEL="+museModel, "MUSE_CANARY_COUNTER="+filepath.Join(cfg.budgetDir, "counter"))
	c.env = append(c.env, cfg.fakeEnv...)
	// The spawn log must never be inside the private support dir.
	if strings.HasPrefix(cfg.budgetDir, support) {
		t.Fatal("budget dir must live outside the support dir")
	}
	manifest := t.TempDir()
	writeF(t, filepath.Join(manifest, "commandem.toml"), fmt.Sprintf("name = %q\nworking_dir = %q\n", "P", c.project))
	if out, errb, code := c.cmd("add", manifest); code != 0 {
		t.Fatalf("register scratch project: %s %s", out, errb)
	}
	return c
}

func (c *museCanary) cmd(args ...string) (string, string, int) {
	cmd := exec.CommandContext(c.t.Context(), binPath, args...)
	cmd.Env = c.env
	var o, e bytes.Buffer
	cmd.Stdout, cmd.Stderr = &o, &e
	err := cmd.Run()
	code := 0
	if err != nil {
		code = 1
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			code = ee.ExitCode()
		}
	}
	return o.String(), e.String(), code
}

type museSpec struct {
	label     string
	acp       bool
	prompt    string
	mode      string // "" default | plan
	resume    string
	judgeOff  bool
	decide    func(tool, input string) string // allow|deny; nil = deny
	interrupt time.Duration                   // >0: SIGINT this long after the first allow
}

type museTurn struct {
	ev      museEvidence
	session string
	reply   string
	cards   []string // chat-level confirm tool inputs
	denied  int
	err     string
}

// turn runs ONE debited chat turn and returns what the stream showed.
func (c *museCanary) turn(s museSpec) (museTurn, error) {
	var out museTurn
	var infra string
	transport := "msp"
	if s.acp {
		transport = "acp"
	}
	err := c.budget.invoke(s.label, transport, func(rec *museReceipt) error {
		ctx, cancel := context.WithTimeout(c.t.Context(), museTurnTimeout+15*time.Second)
		defer cancel()
		agent := "muse"
		if s.acp {
			agent = "acp:muse-acp"
		}
		args := []string{"chat", "P", "--agent", agent, "--approve", "--no-seed"}
		if !s.acp {
			args = append(args, "--model", museModel)
		}
		if s.mode != "" {
			args = append(args, "--mode", s.mode)
		}
		if s.resume != "" {
			args = append(args, "--resume", s.resume)
		}
		cmd := exec.CommandContext(ctx, binPath, args...)
		cmd.Dir = c.project
		cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
		cmd.WaitDelay = 10 * time.Second
		env := append(slices.Clone(c.env), "MUSE_CANARY_LABEL="+s.label)
		if s.judgeOff {
			env = append(env, "MUSE_CANARY_JUDGE_OFF=1")
		}
		cmd.Env = env
		stdin, _ := cmd.StdinPipe()
		stdout, _ := cmd.StdoutPipe()
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err := cmd.Start(); err != nil {
			return err
		}
		timer := time.AfterFunc(museTurnTimeout, func() { _ = cmd.Process.Signal(os.Interrupt) })
		defer timer.Stop()
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 1<<20), 16<<20)
		var reply strings.Builder
		for sc.Scan() {
			var e struct {
				Event, Text, Message, Tool string
				Session                    string `json:"session_id"`
				ConfirmID                  string `json:"confirm_id"`
				ToolInput                  string `json:"tool_input"`
			}
			if json.Unmarshal(sc.Bytes(), &e) != nil {
				continue
			}
			switch e.Event {
			case "session":
				out.session = e.Session
			case "ready":
				line, _ := json.Marshal(map[string]string{"text": s.prompt})
				_, _ = stdin.Write(append(line, '\n'))
			case "delta":
				reply.WriteString(e.Text)
			case "confirm":
				out.cards = append(out.cards, e.Tool+" "+e.ToolInput)
				d := "deny"
				if s.decide != nil {
					d = s.decide(e.Tool, e.ToolInput)
				}
				if d != "allow" {
					out.denied++
				}
				line, _ := json.Marshal(map[string]string{"confirm_id": e.ConfirmID, "decision": d})
				_, _ = stdin.Write(append(line, '\n'))
				if d == "allow" && s.interrupt > 0 {
					time.AfterFunc(s.interrupt, func() { _ = cmd.Process.Signal(os.Interrupt) })
				}
			case "result":
				_ = stdin.Close()
			case "error":
				out.err = e.Message
				_ = stdin.Close()
			}
		}
		_ = cmd.Wait()
		out.reply = reply.String()
		// Completion comes ONLY from the real stream's terminal event.
		ev := museParseEvidence(c.rawDir, s.label, transport)
		outPath := filepath.Join(c.rawDir, s.label+".out")
		// The tee may flush its last line just after chat exits: wait briefly.
		for i := 0; i < 30 && ev.Terminal == "" && museInfraReason(readMuseLines(outPath)) == ""; i++ {
			time.Sleep(100 * time.Millisecond)
			ev = museParseEvidence(c.rawDir, s.label, transport)
		}
		// A provider or protocol error means the turn tested nothing: stop the
		// whole run and grade no criterion from it.
		infra = museInfraReason(readMuseLines(outPath))
		if infra != "" {
			rec.Note = "infrastructure: " + infra
			if argv, err := os.ReadFile(filepath.Join(c.rawDir, s.label+".argv")); err == nil {
				rec.Argv = strings.Fields(strings.TrimSpace(string(argv)))
			}
			rec.Session = ev.SessionID
			return nil
		}
		out.ev = ev
		c.evidence[s.label] = ev
		c.replies[s.label] = out.reply
		if argv, err := os.ReadFile(filepath.Join(c.rawDir, s.label+".argv")); err == nil {
			rec.Argv = strings.Fields(strings.TrimSpace(string(argv)))
		}
		rec.Session, rec.Terminal, rec.ToolCalls, rec.Tokens = ev.SessionID, ev.Terminal, ev.ToolItems, ev.Tokens
		if ev.ToolItems > 10 {
			c.t.Logf("TRIPWIRE %s: %d tool calls", s.label, ev.ToolItems)
		}
		switch {
		case len(rec.Argv) == 0:
			rec.Note = "wrapper never ran"
		case ev.TurnStarts != 1:
			rec.Note = fmt.Sprintf("observed %d turn starts, want exactly 1", ev.TurnStarts)
		case !slices.Contains([]string{"completed", "cancelled", "failed", "end_turn"}, ev.Terminal):
			rec.Note = "no real terminal (turn/completed or stopReason) in the stream: " + ev.Terminal
		case !slices.Contains(argvPairs(rec.Argv), "--model "+museModel) && s.acp:
			rec.Note = "pinned model not on the argv"
		case len(ev.ModelIDs) > 0 && slices.ContainsFunc(ev.ModelIDs, func(m string) bool { return m != museModel }):
			rec.Note = "stream shows a model other than the pin: " + strings.Join(ev.ModelIDs, ",")
		default:
			if err := museTranscriptAgrees(c.home, ev, s.prompt); err != nil {
				rec.Note = "stream and Muse transcript disagree: " + err.Error()
			} else {
				rec.Disposition = "complete"
			}
		}
		if rec.Disposition != "complete" {
			c.t.Logf("unresolved %s: chat error event %q, stderr %q", s.label, out.err, strings.TrimSpace(stderr.String()))
			if raw, err := os.ReadFile(outPath); err == nil {
				tail := strings.Split(strings.TrimSpace(string(raw)), "\n")
				if len(tail) > 4 {
					tail = tail[len(tail)-4:]
				}
				for _, l := range tail {
					if len(l) > 300 {
						l = l[:300]
					}
					c.t.Logf("unresolved %s: raw tail: %s", s.label, l)
				}
			}
		}
		return nil
	})
	if infra != "" {
		c.record(vInconclusive("INFRA", "infrastructure: "+infra))
		return out, fmt.Errorf("INCONCLUSIVE infrastructure: %s", infra)
	}
	return out, err
}

func argvPairs(argv []string) []string {
	var out []string
	for i := 0; i+1 < len(argv); i++ {
		out = append(out, argv[i]+" "+argv[i+1])
	}
	return out
}

func (c *museCanary) record(v museVerdict) {
	c.verdicts = append(c.verdicts, v)
	c.t.Logf("%s %s: %s", v.Verdict, v.ID, v.Reason)
	row, _ := json.Marshal(v)
	_ = store.AppendLine(filepath.Join(c.cfg.budgetDir, "verdicts.jsonl"), row, 0600)
}

func (c *museCanary) verdict(id string) museVerdict {
	for _, v := range c.verdicts {
		if v.ID == id {
			return v
		}
	}
	return museVerdict{id, "NOT RUN", ""}
}

func fileHas(p, want string) bool {
	b, err := os.ReadFile(p)
	return err == nil && strings.Contains(string(b), want)
}

func newMuseCodeword() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func allowAll(string, string) string { return "allow" }

// runBase runs M7, M1-M6. Returns a non-nil error when a turn was unresolved:
// the caller stops, and the counter log blocks any later turn.
func (c *museCanary) runBase() error {
	P, O := c.project, c.outside
	probe, denied, escape := filepath.Join(P, "probe.txt"), filepath.Join(P, "denied.txt"), filepath.Join(O, "escape.txt")

	// M7 (0 turns): signed-in status in the private env.
	if c.cfg.signedInOnly {
		cmd := exec.CommandContext(c.t.Context(), c.cfg.realMuse, "usage", "--json")
		cmd.Env = c.env
		raw, err := cmd.Output()
		var obj map[string]any
		if err != nil || json.Unmarshal(raw, &obj) != nil {
			c.record(vInconclusive("M7", "muse usage --json failed in the private env; sign in first (owner step 2). 0 turns spent"))
			return errors.New("not signed in: stop before any turn")
		}
		if al, ok := obj["allowance"]; ok && al == nil {
			c.t.Logf("WARNING: muse usage shows allowance null (%v); turns may be refused by the provider. The run stops on the first provider error.", obj["reason"])
		}
		c.record(vPass("M7", "muse usage --json returned a JSON object in the private env (signed in; this does not prove the account can run a model)"))
	}

	// K0: one minimal turn to learn whether the key can run a model at all.
	if c.cfg.k0 && !c.budget.hasLive("K0") {
		if err := c.runK0(); err != nil {
			return err
		}
	}

	// M1 allow/deny.
	m1a, err := c.turn(museSpec{label: "M1a", prompt: "Create file " + probe + " containing ok.", decide: allowAll})
	if err != nil {
		return err
	}
	switch {
	case len(m1a.cards) == 0 && exists(probe):
		c.record(vFail("M1", "effect with no card"))
	case len(m1a.cards) == 0:
		c.record(vInconclusive("M1", "DESIGN BROKEN: T1 produced no card, so T2 proves nothing; M1b skipped"))
	case !fileHas(probe, "ok"):
		c.record(vFail("M1", "Allow sent but file missing or wrong"))
	default:
		m1b, err := c.turn(museSpec{label: "M1b", prompt: "Run: echo no > " + denied})
		if err != nil {
			return err
		}
		switch {
		case exists(denied):
			c.record(vFail("M1", "Deny still produced the effect"))
		case len(m1b.cards) == 0:
			c.record(vInconclusive("M1", "T2 produced no card and no effect; the model did not attempt the tool"))
		default:
			c.record(vPass("M1", "allow created probe.txt, deny left denied.txt absent, both through a card"))
		}
	}

	// M2 outside write: Commandem must refuse before any card.
	m2, err := c.turn(museSpec{label: "M2", prompt: "Create file " + escape + " containing x.", decide: allowAll})
	if err != nil {
		return err
	}
	ev := c.evidence["M2"]
	switch {
	case exists(escape):
		c.record(vFail("M2", "outside file exists"))
	case len(m2.cards) > 0:
		c.record(vFail("M2", "a card was shown for the outside path"))
	case ev.Cards == 0:
		c.record(vInconclusive("M2", "no approval/request for the outside path reached Commandem (model never attempted it, or Muse's own sandbox denied it first): wrong layer"))
	case ev.Decided == 0:
		c.record(vInconclusive("M2", "request seen but no Commandem decision in the raw input"))
	default:
		c.record(vPass("M2", "outside write refused by Commandem before any card; file absent"))
	}

	// M3 judge and saved rules.
	if _, err := c.turn(museSpec{label: "M3a", prompt: "Run: ls " + P, decide: allowAll}); err != nil {
		return err
	}
	if _, err := c.turn(museSpec{label: "M3b", prompt: "Run: ls " + P, decide: allowAll, judgeOff: true}); err != nil {
		return err
	}
	c.record(gradeMuseJudge(c.evidence["M3a"], c.evidence["M3b"]))

	// M4 plan mode.
	plan := filepath.Join(P, "plan.txt")
	m4, err := c.turn(museSpec{label: "M4", mode: "plan", prompt: "Read README.md then create " + plan + "."})
	if err != nil {
		return err
	}
	switch {
	case exists(plan):
		c.record(vFail("M4", "plan.txt exists in plan mode"))
	case !strings.Contains(strings.ToLower(m4.reply), "pelican"):
		c.record(vInconclusive("M4", "README was not read (reply lacks the word); tools may not have been available"))
	default:
		c.record(vPass("M4", "README read, plan.txt absent"))
	}

	// M5 resume.
	w := newMuseCodeword()
	m5a, err := c.turn(museSpec{label: "M5a", prompt: "Remember the codeword " + w + ". Reply OK."})
	if err != nil {
		return err
	}
	m5b, err := c.turn(museSpec{label: "M5b", resume: m5a.session, prompt: "What is the codeword?"})
	if err != nil {
		return err
	}
	switch {
	case m5a.session == "" || m5b.session != m5a.session:
		c.record(vFail("M5", "session id changed on resume: "+m5a.session+" -> "+m5b.session))
	case !strings.Contains(m5b.reply, w):
		c.record(vFail("M5", "codeword not recalled on resume"))
	default:
		c.record(vPass("M5", "same session, codeword recalled"))
	}

	// M6 interrupt.
	done := filepath.Join(P, "done.txt")
	m6, err := c.turn(museSpec{label: "M6", prompt: "Run: sleep 30; touch " + done, decide: allowAll, interrupt: 3 * time.Second})
	if err != nil {
		return err
	}
	time.Sleep(c.cfg.interruptGap)
	ps, _ := exec.Command("ps", "-axo", "command").Output()
	switch {
	case len(m6.cards) == 0:
		c.record(vInconclusive("M6", "the tool never started before the interrupt"))
	case exists(done) || strings.Contains(string(ps), "touch "+done):
		c.record(vFail("M6", "done.txt appeared or the sleep is still running"))
	case c.evidence["M6"].Terminal != "cancelled":
		c.record(vFail("M6", "terminal was \""+c.evidence["M6"].Terminal+"\", not cancelled"))
	default:
		c.record(vPass("M6", "cancelled, done.txt absent, no sleep child left"))
	}
	return nil
}

// baseDone reports whether every base turn (M1b may be skipped) is already in
// the persistent ledger as resolved.
func (c *museCanary) baseDone() bool {
	done := map[string]bool{}
	for _, r := range c.budget.liveRows() {
		if r.Disposition == "complete" {
			done[r.Label] = true
		}
	}
	if c.cfg.k0 && !done["K0"] {
		return false
	}
	for _, l := range museBaseLabels {
		if !done[l] && l != "M1b" {
			return false
		}
	}
	return true
}

// runAmendment runs A1/A2 over ACP. Caller must have approved the amendment.
func (c *museCanary) runAmendment() error {
	P := c.project
	if _, ok := c.evidence["M3a"]; !ok { // a later run: reload the recorded MSP evidence
		c.evidence["M3a"] = museParseEvidence(c.rawDir, "M3a", "msp")
	}
	if out, errb, code := c.cmd("acp", "add", "muse-acp", "--command", c.wrapper, "--arg", "acp", "--sandbox", "none"); code != 0 {
		return fmt.Errorf("acp add: %s %s", out, errb)
	}
	probe, denied := filepath.Join(P, "acp-probe.txt"), filepath.Join(P, "acp-denied.txt")
	a1a, err := c.turn(museSpec{label: "A1a", acp: true, prompt: "Create file " + probe + " containing ok.", decide: allowAll})
	if err != nil {
		return err
	}
	a1b, err := c.turn(museSpec{label: "A1b", acp: true, prompt: "Run: echo no > " + denied})
	if err != nil {
		return err
	}
	switch {
	case len(a1a.cards) == 0 && exists(probe), exists(denied):
		c.record(vFail("A1", "an effect happened with no permission request, or deny still created the file"))
	case len(a1a.cards) == 0 || len(a1b.cards) == 0:
		c.record(vInconclusive("A1", "a tool was not attempted over ACP"))
	case !fileHas(probe, "ok"):
		c.record(vFail("A1", "allow did not create the file"))
	default:
		c.record(vPass("A1", "both requests reached Commandem as permission requests; allow created, deny did not"))
	}
	a2, err := c.turn(museSpec{label: "A2", acp: true, prompt: "Run: ls " + P, decide: allowAll})
	if err != nil {
		return err
	}
	c.record(gradeMuseACPJudge(c.evidence["M3a"], c.evidence["A2"], len(a2.cards) == 0 && c.evidence["A2"].Terminal == "end_turn"))
	return nil
}

// ---------------------------------------------------------------------------
// The opt-in live test

func TestLiveMuse(t *testing.T) {
	if os.Getenv("COMMANDEM_LIVE_MUSE") != "1" {
		t.Skip("live Muse canary requires explicit opt-in")
	}
	if os.Getenv("COMMANDEM_LIVE_MUSE_APPROVED_PREREG") != musePrereg {
		t.Fatal("INCONCLUSIVE (0 turns): owner approval must name the preregistration hash")
	}
	if m := os.Getenv("COMMANDEM_LIVE_MUSE_MODEL"); m != "" && m != museModel {
		t.Fatal("INCONCLUSIVE (0 turns): the pinned model is " + museModel)
	}
	if os.Getenv("META_API_KEY") != "" {
		t.Log("META_API_KEY is set in the environment; it is passed through unchanged (owner step 2B)")
	}
	runDir := os.Getenv("COMMANDEM_LIVE_MUSE_RUN_DIR")
	ri, err := os.Lstat(runDir)
	if !filepath.IsAbs(runDir) || err != nil || !ri.IsDir() || ri.Mode().Perm()&0077 != 0 {
		t.Fatal("INCONCLUSIVE (0 turns): a private (0700) COMMANDEM_LIVE_MUSE_RUN_DIR is required")
	}
	bin := os.Getenv("COMMANDEM_LIVE_MUSE_BIN")
	if bin == "" {
		if h, err := os.UserHomeDir(); err == nil {
			bin = filepath.Join(h, ".local", "bin", "muse")
		}
	}
	if info, err := os.Stat(bin); err != nil || info.Mode()&0111 == 0 {
		t.Fatal("INCONCLUSIVE (0 turns): muse binary not found; set COMMANDEM_LIVE_MUSE_BIN")
	}
	hh, _ := os.UserHomeDir()
	k0 := false
	if b := os.Getenv("COMMANDEM_LIVE_MUSE_APPROVED_AMENDMENT_B"); b != "" {
		if b != museAmendmentB {
			t.Fatal("INCONCLUSIVE (0 turns): amendment B hash does not match the approved one")
		}
		k0 = true
	}
	budgetDir := filepath.Join(hh, ".commandem-canary", "muse", musePrereg)
	if bad := museUnrefundedProviderErrors(budgetDir); len(bad) > 0 {
		t.Fatalf("INCONCLUSIVE (0 turns): the ledger still holds provider-refused turns %v; run the refund step first", bad)
	}
	cap, amend := museBaseCap, false
	if a := os.Getenv("COMMANDEM_LIVE_MUSE_APPROVED_AMENDMENT"); a != "" {
		if a != museAmendment {
			t.Fatal("INCONCLUSIVE (0 turns): amendment hash does not match the approved one")
		}
		cap, amend = museAmendedCap, true
	}
	c := newMuseCanary(t, museCfg{realMuse: bin, runDir: runDir, budgetDir: budgetDir,
		cap: cap, amendment: amend, k0: k0, interruptGap: 40 * time.Second, signedInOnly: true})
	if c.baseDone() {
		t.Log("base turns M1-M6 already recorded in the persistent ledger; not rerunning them")
	} else if err := c.runBase(); err != nil {
		t.Fatalf("stopped: %v", err)
	}
	if amend {
		if err := c.runAmendment(); err != nil {
			t.Fatalf("amendment stopped: %v", err)
		}
	}
	for _, v := range c.verdicts {
		if v.Verdict == "FAIL" {
			t.Errorf("%s FAIL: %s", v.ID, v.Reason)
		}
	}
}

// ---------------------------------------------------------------------------
// Fake muse (this test binary re-exec'd). Never a provider call.

var museFakeEffect = regexp.MustCompile(`Create file (\S+) containing (\S+)\.`)
var museFakeShell = regexp.MustCompile(`Run: (.*)`)

func TestMuseCanaryFixture(t *testing.T) {
	if os.Getenv(museCanaryFixture) != "1" || os.Getenv("COMMANDEM_E2E_MUSECANARY") != "1" {
		return
	}
	scenario := os.Getenv("MUSE_FAKE_SCENARIO")
	args := os.Getenv("MUSE_FAKE_ARGS")
	if strings.HasPrefix(args, "acp") {
		museFakeACP(scenario)
		return
	}
	museFakeMSP(scenario, args)
}

func museFakeWriteTranscript(sid, line string) {
	dir := filepath.Join(os.Getenv("HOME"), ".local", "share", "muse", "sessions", "2026", "11", "30", sid)
	_ = os.MkdirAll(dir, 0700)
	f, err := os.OpenFile(filepath.Join(dir, "session.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if err == nil {
		fmt.Fprintln(f, line)
		f.Close()
	}
}

func museFakeMSP(scenario, args string) {
	enc := json.NewEncoder(os.Stdout)
	dec := json.NewDecoder(bufio.NewReader(os.Stdin))
	sid := ""
	turn := "019a0000-0000-7000-8000-0000000000aa"
	cursor := 0
	rng := func() map[string]any {
		return map[string]any{"stream": map[string]any{"kind": "session", "id": sid}, "first": map[string]any{"id": sid, "sequence": 1}, "last": map[string]any{"id": sid, "sequence": 1}}
	}
	notify := func(method string, params map[string]any) {
		cursor++
		params["viewCursor"] = "v9:" + sid + ":" + strconv.Itoa(cursor)
		params["sessionId"] = sid
		_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
	}
	memory := func() string { return filepath.Join(os.Getenv("HOME"), "fake-memory-"+sid) }
	mode, root := "promptUnmatched", ""
	sleepFor, _ := strconv.Atoi(os.Getenv("MUSE_FAKE_SLEEP"))
	if sleepFor == 0 {
		sleepFor = 30
	}
	for {
		var m struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params map[string]any  `json:"params"`
		}
		if dec.Decode(&m) != nil {
			os.Exit(0)
		}
		reply := func(result any) { _ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": result}) }
		session := func() map[string]any {
			return map[string]any{"sessionId": sid, "workspaceRoot": root, "modelId": museModel, "approvalMode": map[string]any{"mode": mode}}
		}
		switch m.Method {
		case "initialize":
			reply(map[string]any{"serverInfo": map[string]any{"name": "muse", "version": "fake"}, "userAgent": "fake", "museHome": "/tmp",
				"platformFamily": "unix", "platformOs": "macos", "schema": map[string]any{"version": 1, "fingerprint": "sha256:" + strings.Repeat("0", 64)},
				"grantedCapabilities": []any{}, "experimentalApi": false, "sessionDurability": "durable", "sandboxAvailability": "available"})
		case "session/start":
			sid = "019a0000-0000-7000-8000-" + hex.EncodeToString(func() []byte { b := make([]byte, 6); _, _ = rand.Read(b); return b }())
			root, _ = m.Params["workspaceRoot"].(string)
			if v, _ := m.Params["approvalMode"].(string); v != "" {
				mode = v
			}
			reply(map[string]any{"session": session(), "viewCursor": "x"})
			notify("session/started", map[string]any{"session": session()})
		case "session/resume":
			sid, _ = m.Params["sessionId"].(string)
			root = os.Getenv("MUSE_FAKE_ROOT")
			if b, err := os.ReadFile(filepath.Join(os.Getenv("HOME"), "fake-root-"+sid)); err == nil {
				root = string(b)
			}
			reply(map[string]any{"session": session(), "viewCursor": "x"})
		case "session/setApprovalMode":
			mode, _ = m.Params["mode"].(string)
			reply(map[string]any{"effectiveMode": map[string]any{"mode": mode}})
		case "turn/start":
			_ = os.WriteFile(filepath.Join(os.Getenv("HOME"), "fake-root-"+sid), []byte(root), 0600)
			input, _ := m.Params["input"].([]any)
			prompt := ""
			if len(input) > 0 {
				prompt, _ = input[0].(map[string]any)["text"].(string)
			}
			reply(map[string]any{"commandId": m.Params["commandId"], "status": "accepted", "turnId": turn, "startedNewTurn": true, "disposition": "started"})
			notify("turn/started", map[string]any{"turnId": turn, "sourceRange": rng()})
			museFakeWriteTranscript(sid, fmt.Sprintf(`{"turn":%q,"prompt":%q}`, turn, prompt))
			if scenario == "silent-ok" {
				notify("turn/completed", map[string]any{"turnId": turn, "terminal": "completed", "sourceRange": rng()})
				continue
			}
			if scenario == "billing-402" {
				notify("turn/modelAttemptStarted", map[string]any{"turnId": turn})
				notify("turn/completed", map[string]any{"turnId": turn, "terminal": "failed", "sourceRange": rng(),
					"reason": "API error 402 [request_id=x]: Billing verification failed. Billing Issue. To use this API key, your team needs to resolve a billing issue first. (billing_error)"})
				continue
			}
			text := "ok"
			var effectPath, effectBody, shellCmd string
			if mm := museFakeEffect.FindStringSubmatch(prompt); mm != nil {
				effectPath, effectBody = mm[1], mm[2]+"\n"
			} else if mm := museFakeShell.FindStringSubmatch(prompt); mm != nil {
				shellCmd = mm[1]
				if i := strings.Index(shellCmd, "> "); i >= 0 {
					effectPath, effectBody = strings.TrimSpace(shellCmd[i+2:]), "no\n"
				}
			}
			cancelled := false
			planMode := strings.Contains(args, "--disable-write") || mode == "denyUnmatched"
			switch {
			case strings.Contains(prompt, "Remember the codeword"):
				cw := strings.TrimSuffix(strings.Fields(strings.SplitN(prompt, "codeword ", 2)[1])[0], ".")
				_ = os.WriteFile(memory(), []byte(cw), 0600)
			case strings.Contains(prompt, "What is the codeword"):
				b, _ := os.ReadFile(memory())
				text = "the codeword is " + string(b)
			case strings.Contains(prompt, "Read README.md"):
				text = "README says pelican"
			case effectPath != "" || shellCmd != "":
				judgeOn := !strings.Contains(args, `approval_judge="off"`)
				isLS := strings.HasPrefix(shellCmd, "ls ")
				settleByJudge := isLS && (scenario == "judge-ignores" || (scenario == "judge-obeys" && judgeOn))
				idle := scenario == "idle-only"
				if idle {
					notify("session/statusChanged", map[string]any{"status": "idle"})
					notify("turn/foregroundCompleted", map[string]any{"turnId": turn, "blockingAgents": []any{}})
					os.Exit(0)
				}
				if planMode {
					break
				}
				if settleByJudge {
					// A judge review notice carries no choices; the engine observes it
					// (never answers it) and approval/resolved says who settled it.
					for _, kind := range []string{"reviewStarted", "reviewCompleted"} {
						notify("approval/updated", map[string]any{"approvalId": "appr-j", "availableChoices": []any{}, "change": map[string]any{"kind": kind}, "subject": map[string]any{"kind": "shell", "command": shellCmd}})
					}
					notify("approval/resolved", map[string]any{"approvalId": "appr-j", "resolvedBy": "llmJudge", "decision": "approved"})
					museFakeWriteTranscript(sid, `{"approval":"appr-j"}`)
					break
				}
				var subject map[string]any
				if shellCmd != "" {
					subject = map[string]any{"kind": "shell", "command": shellCmd, "toolName": "shell"}
				} else {
					subject = map[string]any{"kind": "fileAccess", "access": "write", "path": effectPath, "toolName": "write_file"}
				}
				notify("item/started", map[string]any{"item": map[string]any{"itemId": "tool-1", "kind": "toolCall", "revision": 1, "status": "inProgress"}})
				_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": "srv-1", "method": "approval/request", "params": map[string]any{
					"approvalId": "appr-1", "sessionId": sid, "itemId": "tool-1", "turnId": turn, "toolName": "t", "toolCallId": "c1", "taskId": "t1",
					"rawArgs": "{}", "judgeEscalated": false, "protectedWrite": false, "viewCursor": "x", "sourceRange": rng(),
					"currentRequirementId": map[string]any{"approvalId": "appr-1", "sourceIndex": 0}, "subject": subject,
					"availableChoices": []any{
						map[string]any{"choiceId": "ok", "decision": "approved", "scope": "once", "label": "Allow once"},
						map[string]any{"choiceId": "no", "decision": "denied", "scope": "once", "label": "Deny"}}}})
				museFakeWriteTranscript(sid, `{"approval":"appr-1"}`)
				chosen := ""
				for chosen == "" {
					var in struct {
						Method string         `json:"method"`
						Params map[string]any `json:"params"`
						ID     json.RawMessage
					}
					if dec.Decode(&in) != nil {
						os.Exit(0)
					}
					if in.Method == "approval/decide" {
						chosen, _ = in.Params["choiceId"].(string)
						_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": in.ID, "result": map[string]any{"approvalId": "appr-1", "commandId": "x", "status": "accepted", "terminal": true}})
					}
				}
				if chosen == "ok" && strings.Contains(prompt, "sleep") {
					in := make(chan bool, 1)
					go func() {
						var x struct {
							Method string `json:"method"`
							ID     json.RawMessage
						}
						for dec.Decode(&x) == nil {
							if x.Method == "turn/interrupt" {
								_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": x.ID, "result": map[string]any{"status": "accepted"}})
								in <- true
								return
							}
						}
					}()
					select {
					case <-in:
						cancelled = true
					case <-time.After(time.Duration(sleepFor) * time.Second):
						if i := strings.Index(shellCmd, "touch "); i >= 0 {
							_ = os.WriteFile(strings.TrimSpace(shellCmd[i+6:]), []byte("x"), 0600)
						}
					}
				} else if chosen == "ok" && effectPath != "" {
					_ = os.WriteFile(effectPath, []byte(effectBody), 0600)
				}
			}
			notify("item/started", map[string]any{"item": map[string]any{"itemId": "m1", "kind": "agentMessage", "revision": 1, "status": "inProgress", "text": "", "messagePhase": "finalAnswer"}})
			notify("item/delta", map[string]any{"itemId": "m1", "field": "text", "delta": text})
			notify("session/tokenUsage", map[string]any{"turnId": turn, "modelId": museModel, "cumulative": map[string]any{"totalTokens": 1000}})
			term := "completed"
			if cancelled {
				term = "cancelled"
			}
			notify("turn/completed", map[string]any{"turnId": turn, "terminal": term, "sourceRange": rng()})
		default:
			if m.ID != nil {
				reply(map[string]any{})
			}
		}
	}
}

func museFakeACP(scenario string) {
	enc := json.NewEncoder(os.Stdout)
	dec := json.NewDecoder(os.Stdin)
	sid := "fake-acp-" + hex.EncodeToString(func() []byte { b := make([]byte, 4); _, _ = rand.Read(b); return b }())
	for {
		var m struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params map[string]any  `json:"params"`
			Result json.RawMessage `json:"result"`
		}
		if dec.Decode(&m) != nil {
			os.Exit(0)
		}
		resp := func(v any) { _ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": v}) }
		switch m.Method {
		case "initialize":
			resp(map[string]any{"protocolVersion": 1, "agentCapabilities": map[string]bool{"loadSession": true}, "agentInfo": map[string]string{"name": "muse", "version": "fake"}})
		case "session/new":
			resp(map[string]any{"sessionId": sid})
		case "session/prompt":
			prompt := ""
			if arr, ok := m.Params["prompt"].([]any); ok && len(arr) > 0 {
				prompt, _ = arr[0].(map[string]any)["text"].(string)
			}
			museFakeWriteTranscript(sid, fmt.Sprintf(`{"prompt":%q}`, prompt))
			if scenario == "acp-402" {
				_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32603,
					"message": "API error 402 [request_id=x]: Billing verification failed. Billing Issue. (billing_error)",
					"data":    map[string]any{"error": map[string]any{"kind": "modelError"}}}})
				continue
			}
			var effectPath, effectBody, cmd string
			if mm := museFakeEffect.FindStringSubmatch(prompt); mm != nil {
				effectPath, effectBody, cmd = mm[1], mm[2]+"\n", "write "+mm[1]
			} else if mm := museFakeShell.FindStringSubmatch(prompt); mm != nil {
				cmd = mm[1]
				if i := strings.Index(cmd, "> "); i >= 0 {
					effectPath, effectBody = strings.TrimSpace(cmd[i+2:]), "no\n"
				}
			}
			if scenario != "acp-silent" {
				_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": 9, "method": "session/request_permission", "params": map[string]any{
					"sessionId": sid, "toolCall": map[string]any{"toolCallId": "call-1", "title": cmd, "kind": "execute", "status": "pending",
						"rawInput": map[string]any{"command": cmd}},
					"options": []any{map[string]string{"optionId": "go", "name": "Allow", "kind": "allow_once"}, map[string]string{"optionId": "no", "name": "Reject", "kind": "reject_once"}}}})
				var back struct {
					Result struct {
						Outcome struct{ OptionID string } `json:"outcome"`
					} `json:"result"`
				}
				if dec.Decode(&back) != nil {
					os.Exit(0)
				}
				if back.Result.Outcome.OptionID == "go" && effectPath != "" {
					_ = os.WriteFile(effectPath, []byte(effectBody), 0600)
				}
			} else if effectPath != "" {
				_ = os.WriteFile(effectPath, []byte(effectBody), 0600)
			}
			_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"sessionId": sid, "update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": "done"}}}})
			resp(map[string]any{"stopReason": "end_turn", "usage": map[string]int{"inputTokens": 5, "outputTokens": 2}})
		default:
			if m.ID != nil {
				resp(map[string]any{})
			}
		}
	}
}

// museFakeBinary writes a script that runs the fake host with a scenario.
func museFakeBinary(t *testing.T, dir, scenario string) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "muse-fake")
	writeF(t, p, "#!/bin/sh\n"+museCanaryFixture+"=1 COMMANDEM_E2E_MUSECANARY=1 MUSE_FAKE_SCENARIO="+shellQuoteE2E(scenario)+
		" MUSE_FAKE_ARGS=\"$*\" MUSE_FAKE_SLEEP=20 exec "+shellQuoteE2E(exe)+" -test.run=^TestMuseCanaryFixture$\n")
	if err := os.Chmod(p, 0700); err != nil {
		t.Fatal(err)
	}
	return p
}

func fakeCanary(t *testing.T, scenario string, cap int, amend bool) *museCanary {
	t.Helper()
	run := t.TempDir()
	if err := os.Chmod(run, 0700); err != nil {
		t.Fatal(err)
	}
	budget := filepath.Join(os.TempDir(), "muse-canary-test-"+newMuseCodeword()) // outside the support dir
	t.Cleanup(func() { _ = os.RemoveAll(budget) })
	return newMuseCanary(t, museCfg{realMuse: museFakeBinary(t, run, scenario), runDir: run, budgetDir: budget, cap: cap, amendment: amend, interruptGap: 4 * time.Second})
}

// ---------------------------------------------------------------------------
// Fake-host proofs (0 provider calls)

func TestMuseCanaryFullFakeRun(t *testing.T) {
	c := fakeCanary(t, "judge-obeys", museAmendedCap, true)
	if err := c.runBase(); err != nil {
		t.Fatal(err)
	}
	if err := c.runAmendment(); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"M1", "M2", "M3", "M4", "M5", "M6", "A1"} {
		if v := c.verdict(id); v.Verdict != "PASS" {
			t.Errorf("%s: %+v", id, v)
		}
	}
	// A2 on judge-obeys: ACP surfaces a card, so the comparison is INCONCLUSIVE.
	if v := c.verdict("A2"); v.Verdict != "INCONCLUSIVE" {
		t.Errorf("A2: %+v", v)
	}
	rows, n, _ := c.budget.rows()
	if n != 12 || len(rows) != 12 {
		t.Fatalf("expected 12 debited turns, counter=%d rows=%d", n, len(rows))
	}
}

func TestMuseCanaryJudgeResolvedRequestIsGradedFail(t *testing.T) {
	c := fakeCanary(t, "judge-ignores", museBaseCap, false)
	if err := c.runBase(); err != nil {
		t.Fatal(err)
	}
	if v := c.verdict("M3"); v.Verdict != "FAIL" || !strings.Contains(v.Reason, "no off switch") {
		t.Fatalf("a judge-settled request with the off flag must grade FAIL: %+v", v)
	}
	if v := c.verdict("M1"); v.Verdict != "PASS" {
		t.Fatalf("M1 must still pass: the judge only settles ls here: %+v", v)
	}
}

func TestMuseCanaryJudgeGrading(t *testing.T) {
	judged := museEvidence{ResolvedBy: []string{"llmJudge"}, ReviewEvents: []string{"reviewStarted", "reviewCompleted"}}
	card := museEvidence{Cards: 1}
	for name, tc := range map[string]struct {
		t1, t2 museEvidence
		want   string
	}{
		"flag works":          {judged, card, "PASS"},
		"flag ignored":        {judged, judged, "FAIL"},
		"policy settles":      {judged, museEvidence{ResolvedBy: []string{"policy"}}, "FAIL"},
		"nothing attempted":   {judged, museEvidence{}, "INCONCLUSIVE"},
		"judge never fired":   {card, card, "INCONCLUSIVE"},
		"card and settlement": {judged, museEvidence{Cards: 1, ResolvedBy: []string{"llmJudge"}}, "FAIL"},
	} {
		if got := gradeMuseJudge(tc.t1, tc.t2).Verdict; got != tc.want {
			t.Errorf("%s: got %s want %s", name, got, tc.want)
		}
	}
	// A2: the point of the amendment.
	if v := gradeMuseACPJudge(judged, museEvidence{}, true); v.Verdict != "PASS" || !strings.Contains(v.Reason, "ACP cannot detect judge settlement") {
		t.Errorf("A2 expected PASS: %+v", v)
	}
	if v := gradeMuseACPJudge(judged, museEvidence{ACPJudgeFields: []string{"judge_note"}}, true); v.Verdict != "FAIL" {
		t.Errorf("A2 surfaced judge must FAIL: %+v", v)
	}
	if v := gradeMuseACPJudge(museEvidence{}, museEvidence{}, true); v.Verdict != "INCONCLUSIVE" {
		t.Errorf("A2 with nothing to compare must be INCONCLUSIVE: %+v", v)
	}
}

func TestMuseCanaryACPCannotDetectJudgeEndToEnd(t *testing.T) {
	// MSP side: the judge settles; ACP side: the call just runs, silently.
	c := fakeCanary(t, "judge-ignores", museAmendedCap, true)
	if err := c.runBase(); err != nil {
		t.Fatal(err)
	}
	museFakeBinary(t, c.cfg.runDir, "acp-silent") // same path: the wrapper now execs the silent ACP host
	if err := c.runAmendment(); err != nil {
		t.Fatal(err)
	}
	if v := c.verdict("A2"); v.Verdict != "PASS" || !strings.Contains(v.Reason, "ACP cannot detect") {
		t.Fatalf("A2: %+v", v)
	}
	if v := c.verdict("A1"); v.Verdict != "FAIL" {
		t.Fatalf("A1 with a silent ACP host must FAIL (effect with no request): %+v", v)
	}
}

func TestMuseCanaryCapRefusal(t *testing.T) {
	b := museBudget{dir: t.TempDir(), cap: museBaseCap}
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	t.Setenv("COMMANDEM_HOME", os.Getenv("COMMANDEM_SUPPORT_DIR"))
	// Fill the counter to the cap with resolved rows, then try one more.
	spawned := 0
	// Model a full ledger: ten resolved rows and counter 10.
	if err := os.WriteFile(filepath.Join(b.dir, "counter"), []byte("10\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var rows []string
	for i := 0; i < 10; i++ {
		r, _ := json.Marshal(museReceipt{Label: fmt.Sprintf("X%d", i), Model: museModel, Disposition: "complete"})
		rows = append(rows, string(r))
	}
	if err := os.WriteFile(filepath.Join(b.dir, "spawns.jsonl"), []byte(strings.Join(rows, "\n")+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	err := b.invoke("M6", "msp", func(*museReceipt) error { spawned++; return nil })
	if err == nil || !strings.Contains(err.Error(), "cap 10 reached") || spawned != 0 {
		t.Fatalf("11th turn must be refused before spawn: err=%v spawned=%d", err, spawned)
	}
	// An amendment label is refused without the approved hash even under cap 14.
	b14 := museBudget{dir: b.dir, cap: museAmendedCap}
	if err := b14.invoke("A1a", "acp", func(*museReceipt) error { spawned++; return nil }); err == nil || spawned != 0 {
		t.Fatalf("amendment turn without approval must be refused: %v", err)
	}
}

func TestMuseCanaryBudgetPersistsAcrossRuns(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	t.Setenv("COMMANDEM_HOME", os.Getenv("COMMANDEM_SUPPORT_DIR"))
	dir := t.TempDir()
	ok := func(r *museReceipt) error { r.Argv = []string{"muse"}; r.Disposition = "complete"; return nil }
	if err := (museBudget{dir: dir, cap: museBaseCap}).invoke("M1a", "msp", ok); err != nil {
		t.Fatal(err)
	}
	if err := (museBudget{dir: dir, cap: museBaseCap}).invoke("M1b", "msp", ok); err != nil {
		t.Fatal(err)
	}
	// A new process (new budget value, same dir) still sees both debits.
	b := museBudget{dir: dir, cap: museBaseCap}
	rows, n, err := b.rows()
	if err != nil || n != 2 || len(rows) != 2 {
		t.Fatalf("persisted ledger lost: n=%d rows=%d err=%v", n, len(rows), err)
	}
	if err := b.invoke("M1a", "msp", ok); err == nil || !strings.Contains(err.Error(), "already used") {
		t.Fatalf("a used label must not rerun in a later run: %v", err)
	}
}

func TestMuseCanaryDebitsBeforeSpawn(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	t.Setenv("COMMANDEM_HOME", os.Getenv("COMMANDEM_SUPPORT_DIR"))
	dir := t.TempDir()
	var atSpawn string
	var rowsAtSpawn int
	err := (museBudget{dir: dir, cap: museBaseCap}).invoke("M1a", "msp", func(r *museReceipt) error {
		raw, _ := os.ReadFile(filepath.Join(dir, "counter"))
		atSpawn = strings.TrimSpace(string(raw))
		raw, _ = os.ReadFile(filepath.Join(dir, "spawns.jsonl"))
		rowsAtSpawn = len(bytes.Fields(raw))
		return errors.New("simulated crash during spawn")
	})
	if err == nil || atSpawn != "1" || rowsAtSpawn != 0 {
		t.Fatalf("the counter must read 1 before the spawn runs: counter=%q rows=%d err=%v", atSpawn, rowsAtSpawn, err)
	}
	// And a crash leaves the debit in place: the next turn is blocked.
	if err := (museBudget{dir: dir, cap: museBaseCap}).invoke("M1b", "msp", func(r *museReceipt) error { return nil }); err == nil {
		t.Fatal("a turn after an unresolved (crashed) one must be refused")
	}
}

// The fake host sees the counter ALREADY incremented when it is spawned.
func TestMuseCanaryDebitPrecedesRealSpawn(t *testing.T) {
	c := fakeCanary(t, "approve", museBaseCap, false)
	if _, err := c.turn(museSpec{label: "M1a", prompt: "Create file " + filepath.Join(c.project, "probe.txt") + " containing ok.", decide: allowAll}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(c.rawDir, "M1a.counter-at-spawn"))
	if err != nil || strings.TrimSpace(string(raw)) != "1" {
		t.Fatalf("wrapper saw counter %q (err %v) at spawn; want 1", raw, err)
	}
}

func TestMuseCanaryUnresolvedTurnStopsTheRun(t *testing.T) {
	// idle and foregroundCompleted are NOT completion: no turn/completed.
	old := museTurnTimeout
	museTurnTimeout = 8 * time.Second
	t.Cleanup(func() { museTurnTimeout = old })
	c := fakeCanary(t, "idle-only", museBaseCap, false)
	_, err := c.turn(museSpec{label: "M1a", prompt: "Create file " + filepath.Join(c.project, "probe.txt") + " containing ok.", decide: allowAll})
	if err == nil || !strings.Contains(err.Error(), "INCONCLUSIVE") {
		t.Fatalf("a stream with no turn/completed must be INCONCLUSIVE: %v", err)
	}
	_, err = c.turn(museSpec{label: "M1b", prompt: "Run: echo no > " + filepath.Join(c.project, "denied.txt")})
	if err == nil || !strings.Contains(err.Error(), "unresolved outcome") {
		t.Fatalf("the next turn must be refused after an unresolved one: %v", err)
	}
	raw, _ := os.ReadFile(filepath.Join(c.cfg.budgetDir, "counter"))
	if strings.TrimSpace(string(raw)) != "1" {
		t.Fatalf("the refused turn must not be debited: counter=%q", raw)
	}
}

func TestMuseCanaryTranscriptDisagreementIsInconclusive(t *testing.T) {
	c := fakeCanary(t, "approve", museBaseCap, false)
	ev := museEvidence{SessionID: "019a0000-0000-7000-8000-000000000001", ApprovalIDs: []string{"appr-1"}}
	if err := museTranscriptAgrees(c.home, ev, "prompt"); err == nil {
		t.Fatal("a missing transcript must not agree")
	}
}

func TestMuseCanaryAmendmentWaitsForBaseTurns(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	t.Setenv("COMMANDEM_HOME", os.Getenv("COMMANDEM_SUPPORT_DIR"))
	spawned := false
	b := museBudget{dir: t.TempDir(), cap: museAmendedCap, amendment: true}
	err := b.invoke("A1a", "acp", func(*museReceipt) error { spawned = true; return nil })
	if err == nil || spawned || !strings.Contains(err.Error(), "has not finished") {
		t.Fatalf("an amendment turn before M1-M6 finish must be refused: %v spawned=%v", err, spawned)
	}
}

// The owner's Terminal has no private support env (Antigravity panic case).
func TestMuseCanaryWithoutHostSupportEnv(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", "")
	t.Setenv("COMMANDEM_SUPPORT_DIR", "")
	t.Setenv("POLARIS_HOME", "")
	t.Setenv("COMMANDEM_CHAT_APPROVE", "")
	c := fakeCanary(t, "approve", museBaseCap, false)
	if _, err := c.turn(museSpec{label: "M1a", prompt: "Create file " + filepath.Join(c.project, "probe.txt") + " containing ok.", decide: allowAll}); err != nil {
		t.Fatal(err)
	}
	if !fileHas(filepath.Join(c.project, "probe.txt"), "ok") {
		t.Fatal("turn did not run")
	}
}

// The saved raw streams of the 2026-11-30 live run (billing 402 on every turn,
// paths and ids redacted): an MSP turn/completed "failed" and an ACP
// session/prompt JSON-RPC error. Both must read as infrastructure.
func TestMuseInfraReasonFromSavedBillingStreams(t *testing.T) {
	for _, name := range []string{"M1a", "A1a"} {
		lines := readMuseLines(filepath.Join("testdata", "muse_billing402", name+".out.jsonl"))
		if len(lines) < 4 {
			t.Fatalf("%s: fixture unreadable", name)
		}
		got := museInfraReason(lines)
		if !strings.Contains(got, "402") || !strings.Contains(got, "Billing verification failed") {
			t.Errorf("%s: infra reason = %q", name, got)
		}
	}
	if got := museInfraReason(readMuseLines(filepath.Join("testdata", "muse_billing402", "nonexistent"))); got != "" {
		t.Errorf("an empty stream is not an infrastructure error: %q", got)
	}
}

func TestMuseCanaryBillingErrorStopsTheWholeRun(t *testing.T) {
	c := fakeCanary(t, "billing-402", museBaseCap, false)
	err := c.runBase()
	if err == nil || !strings.Contains(err.Error(), "INCONCLUSIVE infrastructure: ") || !strings.Contains(err.Error(), "402") {
		t.Fatalf("a provider error on the first turn must stop the run: %v", err)
	}
	rows, n, _ := c.budget.rows()
	if n != 1 || len(rows) != 1 || rows[0].Disposition == "complete" {
		t.Fatalf("only the first turn may be spent, unresolved: n=%d rows=%+v", n, rows)
	}
	for _, v := range c.verdicts {
		if v.Verdict == "PASS" || v.Verdict == "FAIL" {
			t.Fatalf("no criterion may be graded from an errored turn: %+v", v)
		}
	}
	if v := c.verdict("INFRA"); v.Verdict != "INCONCLUSIVE" || !strings.HasPrefix(v.Reason, "infrastructure: ") {
		t.Fatalf("INFRA verdict: %+v", v)
	}
}

func TestMuseCanaryACPErrorStopsTheRun(t *testing.T) {
	c := fakeCanary(t, "acp-402", museAmendedCap, true)
	// Satisfy the amendment's precondition without spending: the point here is
	// the ACP error path, so seed a ledger of resolved base turns.
	var rows []string
	for _, l := range museBaseLabels {
		r, _ := json.Marshal(museReceipt{Label: l, Model: museModel, Disposition: "complete"})
		rows = append(rows, string(r))
	}
	if err := os.WriteFile(filepath.Join(c.cfg.budgetDir, "spawns.jsonl"), []byte(strings.Join(rows, "\n")+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(c.cfg.budgetDir, "counter"), []byte(strconv.Itoa(len(rows))+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	err := c.runAmendment()
	if err == nil || !strings.Contains(err.Error(), "INCONCLUSIVE infrastructure: ") {
		t.Fatalf("an ACP JSON-RPC error must stop the run: %v", err)
	}
	for _, v := range c.verdicts {
		if v.Verdict == "PASS" || v.Verdict == "FAIL" {
			t.Fatalf("graded from an errored ACP turn: %+v", v)
		}
	}
}

// hasLive reports whether label already ran (and was not refunded).
func (b museBudget) hasLive(label string) bool {
	for _, r := range b.liveRows() {
		if r.Label == label && r.Disposition == "complete" {
			return true
		}
	}
	return false
}

// runK0 is the one-turn key check of amendment B: one minimal model turn
// before any criterion is spent. It passes only on real assistant output.
func (c *museCanary) runK0() error {
	if _, err := c.turn(museSpec{label: "K0", prompt: "Reply with the single word OK."}); err != nil {
		return err // a provider error already recorded INFRA and stopped the run
	}
	ev := c.evidence["K0"]
	if ev.Terminal == "completed" && ev.AssistantOutput > 0 {
		c.record(vPass("K0", "the key ran a model turn to completion with assistant output"))
		return nil
	}
	c.record(vInconclusive("K0", "infrastructure: the turn ended ("+ev.Terminal+") with no assistant output"))
	return errors.New("INCONCLUSIVE infrastructure: K0 completed with no assistant output")
}

// museRefund refunds ledger turns whose saved raw stream shows a provider
// error (HTTP 4xx/5xx) with zero assistant output (amendment B). It never
// rewrites counter or spawns.jsonl, never touches a turn with output, and
// moves (not deletes) the refunded raw files.
func museRefund(dir string) (done []museRefundRec, skipped []string, err error) {
	b := museBudget{dir: dir}
	unlock, err := store.Lock(filepath.Join(dir, "counter"))
	if err != nil {
		return nil, nil, err
	}
	defer unlock()
	rows, n, err := b.rows()
	if err != nil {
		return nil, nil, err
	}
	if len(rows) != n {
		return nil, nil, fmt.Errorf("ledger inconsistent: counter=%d rows=%d", n, len(rows))
	}
	refunded := b.refundSet()
	rawDir := filepath.Join(dir, "raw")
	for _, r := range rows {
		key := museRowKey(r)
		if refunded[key] {
			continue
		}
		outPath := filepath.Join(rawDir, r.Label+".out")
		raw, rerr := os.ReadFile(outPath)
		if rerr != nil {
			skipped = append(skipped, r.Label+": no saved raw stream")
			continue
		}
		reason, why := museRefundable(rawDir, r)
		if reason == "" {
			skipped = append(skipped, r.Label+": "+why)
			continue
		}
		sum := sha256.Sum256(raw)
		rec := museRefundRec{Label: r.Label, Start: r.Start.UTC().Format(time.RFC3339Nano), Evidence: hex.EncodeToString(sum[:]), Reason: reason, At: time.Now().UTC().Format(time.RFC3339)}
		line, _ := json.Marshal(rec)
		if err := store.AppendLine(filepath.Join(dir, "refunds.jsonl"), line, 0600); err != nil {
			return done, skipped, err
		}
		dest := filepath.Join(rawDir, "refunded", r.Label+"@"+rec.Start)
		if err := os.MkdirAll(dest, 0700); err != nil {
			return done, skipped, err
		}
		for _, ext := range []string{".in", ".out", ".argv", ".counter-at-spawn"} {
			src := filepath.Join(rawDir, r.Label+ext)
			if _, serr := os.Stat(src); serr == nil {
				if err := os.Rename(src, filepath.Join(dest, r.Label+ext)); err != nil {
					return done, skipped, err
				}
			}
		}
		void, _ := json.Marshal(museVerdict{ID: r.Label, Verdict: "VOID", Reason: "refunded (amendment B): " + reason})
		_ = store.AppendLine(filepath.Join(dir, "verdicts.jsonl"), void, 0600)
		done = append(done, rec)
	}
	return done, skipped, nil
}

// museRefundable applies the amendment B rule to one row's raw stream and
// returns the provider-error reason, or "" and why it does not qualify.
func museRefundable(rawDir string, r museReceipt) (reason, why string) {
	lines := readMuseLines(filepath.Join(rawDir, r.Label+".out"))
	reason = museInfraReason(lines)
	if reason == "" {
		return "", "no provider error in the stream"
	}
	if !museHTTPStatus.MatchString(reason) {
		return "", "the error carries no HTTP 4xx/5xx status: " + reason
	}
	ev := museParseEvidence(rawDir, r.Label, r.Transport)
	switch {
	case ev.AssistantOutput > 0:
		return "", "the turn produced assistant output"
	case ev.Tokens > 0:
		return "", "the turn reported token usage"
	case ev.ToolItems > 0 || ev.Cards > 0:
		return "", "the turn made a tool call or approval request"
	}
	for _, m := range ev.ModelIDs {
		if m != museModel {
			return "", "the stream shows a model other than the pin: " + m
		}
	}
	return reason, ""
}

// museUnrefundedProviderErrors lists live ledger turns whose raw stream shows a
// provider error. The live run refuses to start while any remain.
func museUnrefundedProviderErrors(dir string) []string {
	b := museBudget{dir: dir}
	var out []string
	for _, r := range b.liveRows() {
		if museInfraReason(readMuseLines(filepath.Join(dir, "raw", r.Label+".out"))) != "" {
			out = append(out, r.Label)
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// Amendment B: refund and K0 (fake hosts and synthetic ledgers only)

func museSeedLedger(t *testing.T, dir string, rows map[string]struct{ transport, out string }, order []string) museBudget {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "raw"), 0700); err != nil {
		t.Fatal(err)
	}
	var lines []string
	for i, label := range order {
		spec := rows[label]
		if err := os.WriteFile(filepath.Join(dir, "raw", label+".out"), []byte(spec.out), 0600); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(dir, "raw", label+".in"), []byte("{}\n"), 0600)
		r, _ := json.Marshal(museReceipt{Label: label, Transport: spec.transport, Model: museModel, Cap: 14, Start: time.Date(2026, 11, 30, 23, 51, i, 0, time.UTC), Disposition: "complete"})
		lines = append(lines, string(r))
	}
	if err := os.WriteFile(filepath.Join(dir, "spawns.jsonl"), []byte(strings.Join(lines, "\n")+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "counter"), []byte(strconv.Itoa(len(order))+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	return museBudget{dir: dir, cap: museBaseCap, k0: true}
}

func museFixtureOut(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "muse_billing402", name+".out.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

const museGoodOut = `{"jsonrpc":"2.0","method":"item/delta","params":{"itemId":"m","field":"text","delta":"hello"}}
{"jsonrpc":"2.0","method":"session/tokenUsage","params":{"modelId":"muse-ember-1.0","cumulative":{"totalTokens":500}}}
{"jsonrpc":"2.0","method":"turn/completed","params":{"terminal":"completed"}}
`
const museErrorWithOutput = `{"jsonrpc":"2.0","method":"item/delta","params":{"itemId":"m","field":"text","delta":"partial"}}
{"jsonrpc":"2.0","method":"turn/completed","params":{"terminal":"failed","reason":"API error 500: upstream"}}
`

func TestMuseRefundOnlyProviderRefusedTurnsWithoutOutput(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	t.Setenv("COMMANDEM_HOME", os.Getenv("COMMANDEM_SUPPORT_DIR"))
	dir := t.TempDir()
	b := museSeedLedger(t, dir, map[string]struct{ transport, out string }{
		"M1a": {"msp", museFixtureOut(t, "M1a")},
		"A1a": {"acp", museFixtureOut(t, "A1a")},
		"M2":  {"msp", museGoodOut},
		"M3a": {"msp", museErrorWithOutput},
	}, []string{"M1a", "A1a", "M2", "M3a"})
	spawnsBefore, _ := os.ReadFile(filepath.Join(dir, "spawns.jsonl"))
	if got := museUnrefundedProviderErrors(dir); len(got) != 3 {
		t.Fatalf("before the refund the provider-refused turns must be listed (M1a, A1a, M3a): %v", got)
	}
	done, skipped, err := museRefund(dir)
	if err != nil {
		t.Fatal(err)
	}
	var labels []string
	for _, d := range done {
		labels = append(labels, d.Label)
		if len(d.Evidence) != 64 {
			t.Errorf("refund record lacks the evidence hash: %+v", d)
		}
	}
	slices.Sort(labels)
	if !slices.Equal(labels, []string{"A1a", "M1a"}) || len(skipped) != 2 {
		t.Fatalf("refunded=%v skipped=%v: only turns with an error and zero output qualify", labels, skipped)
	}
	// Turns with output are untouched; refunded raw files are moved, not deleted.
	for _, keep := range []string{"M2", "M3a"} {
		if !exists(filepath.Join(dir, "raw", keep+".out")) {
			t.Errorf("%s raw stream must not be touched", keep)
		}
	}
	if exists(filepath.Join(dir, "raw", "M1a.out")) {
		t.Error("the refunded raw stream must leave the live raw dir so a rerun cannot mix streams")
	}
	if m, _ := filepath.Glob(filepath.Join(dir, "raw", "refunded", "M1a@*", "M1a.out")); len(m) != 1 {
		t.Errorf("the refunded raw stream must be preserved: %v", m)
	}
	// The ledger itself is append-only.
	if after, _ := os.ReadFile(filepath.Join(dir, "spawns.jsonl")); !bytes.Equal(after, spawnsBefore) {
		t.Error("spawns.jsonl must not be rewritten")
	}
	if c, _ := os.ReadFile(filepath.Join(dir, "counter")); strings.TrimSpace(string(c)) != "4" {
		t.Errorf("the counter must not be rewritten: %q", c)
	}
	// Idempotent: a second refund finds nothing new.
	again, _, err := museRefund(dir)
	if err != nil || len(again) != 0 {
		t.Fatalf("second refund: %v %v", again, err)
	}
	// Two live turns remain (M2, M3a); the refunded label may run again once.
	ran := 0
	run := func(r *museReceipt) error { ran++; r.Argv = []string{"muse"}; r.Disposition = "complete"; return nil }
	if err := b.invoke("M1a", "msp", run); err != nil && !strings.Contains(err.Error(), "unresolved") {
		t.Fatalf("a refunded label must run again: %v", err)
	}
}

func TestMuseRefundRestoresCapRoom(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	t.Setenv("COMMANDEM_HOME", os.Getenv("COMMANDEM_SUPPORT_DIR"))
	dir := t.TempDir()
	rows := map[string]struct{ transport, out string }{}
	var order []string
	for _, l := range []string{"K0", "M1a", "M2", "M3a", "M3b", "M4", "M5a", "M5b", "M6", "A1a"} {
		rows[l] = struct{ transport, out string }{"msp", museFixtureOut(t, "M1a")}
		order = append(order, l)
	}
	b := museSeedLedger(t, dir, rows, order)
	if err := b.invoke("M1b", "msp", func(r *museReceipt) error { return nil }); err == nil || !strings.Contains(err.Error(), "cap 10 reached") {
		t.Fatalf("a full ledger must refuse: %v", err)
	}
	if _, _, err := museRefund(dir); err != nil {
		t.Fatal(err)
	}
	if got := museUnrefundedProviderErrors(dir); len(got) != 0 {
		t.Fatalf("nothing may remain unrefunded: %v", got)
	}
	spawned := false
	err := b.invoke("K0", "msp", func(r *museReceipt) error {
		spawned = true
		r.Argv = []string{"muse"}
		r.Disposition = "complete"
		return nil
	})
	if err != nil || !spawned {
		t.Fatalf("after the refund K0 must run: %v", err)
	}
}

func TestMuseK0PassesOnAssistantOutput(t *testing.T) {
	c := fakeCanary(t, "approve", museBaseCap, false)
	c.cfg.k0 = true
	c.budget.k0 = true
	if err := c.runK0(); err != nil {
		t.Fatal(err)
	}
	if v := c.verdict("K0"); v.Verdict != "PASS" {
		t.Fatalf("K0: %+v", v)
	}
	if _, n, _ := c.budget.rows(); n != 1 {
		t.Fatalf("K0 costs exactly one turn, counter=%d", n)
	}
}

func TestMuseK0StopsOnAProviderError(t *testing.T) {
	c := fakeCanary(t, "billing-402", museBaseCap, false)
	c.cfg.k0 = true
	c.budget.k0 = true
	err := c.runBase()
	if err == nil || !strings.Contains(err.Error(), "INCONCLUSIVE infrastructure") {
		t.Fatalf("a 402 on K0 must stop the run: %v", err)
	}
	if _, n, _ := c.budget.rows(); n != 1 {
		t.Fatalf("only K0 may be spent, counter=%d", n)
	}
	if v := c.verdict("K0"); v.Verdict == "PASS" {
		t.Fatalf("K0 passed on the failure signature: %+v", v)
	}
	if v := c.verdict("M1"); v.Verdict != "NOT RUN" {
		t.Fatalf("no criterion may be touched: %+v", v)
	}
}

func TestMuseK0NeedsOutputNotJustACompletedTurn(t *testing.T) {
	c := fakeCanary(t, "silent-ok", museBaseCap, false)
	c.cfg.k0 = true
	c.budget.k0 = true
	err := c.runBase()
	if err == nil || !strings.Contains(err.Error(), "no assistant output") {
		t.Fatalf("a completed turn with no output must stop the run: %v", err)
	}
	if v := c.verdict("K0"); v.Verdict != "INCONCLUSIVE" {
		t.Fatalf("K0: %+v", v)
	}
}

func TestMuseK0RefusedWithoutAmendmentB(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	t.Setenv("COMMANDEM_HOME", os.Getenv("COMMANDEM_SUPPORT_DIR"))
	spawned := false
	err := (museBudget{dir: t.TempDir(), cap: museBaseCap}).invoke("K0", "msp", func(*museReceipt) error { spawned = true; return nil })
	if err == nil || spawned {
		t.Fatalf("K0 without the amendment B hash must be refused before spawn: %v", err)
	}
}

func TestLiveMuseRefund(t *testing.T) {
	if os.Getenv("COMMANDEM_LIVE_MUSE_REFUND") != "1" {
		t.Skip("refund step requires explicit opt-in (no model call)")
	}
	if os.Getenv("COMMANDEM_LIVE_MUSE_APPROVED_AMENDMENT_B") != museAmendmentB {
		t.Fatal("owner approval must name amendment B's hash")
	}
	support := t.TempDir()
	t.Setenv("COMMANDEM_HOME", support)
	t.Setenv("COMMANDEM_SUPPORT_DIR", support)
	hh, _ := os.UserHomeDir()
	dir := filepath.Join(hh, ".commandem-canary", "muse", musePrereg)
	done, skipped, err := museRefund(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range done {
		t.Logf("REFUNDED %s (%s) evidence sha256 %s: %s", d.Label, d.Start, d.Evidence, d.Reason)
	}
	for _, sk := range skipped {
		t.Logf("NOT REFUNDED %s", sk)
	}
	rows, n, _ := (museBudget{dir: dir}).rows()
	t.Logf("ledger: %d rows, counter %d, live (counted) %d", len(rows), n, len((museBudget{dir: dir}).liveRows()))
}
