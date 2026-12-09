//go:build !windows

package e2e

// Live Grok Build canary harness (Mission m-79940430). It implements, and only
// implements, the owner-approved preregistration G0-G8 (SHA-256 below). It is
// opt-in: COMMANDEM_LIVE_GROK=1 plus the approved hash. Every other test that
// uses this harness drives a FAKE grok (this test binary re-exec'd, see
// grok_live_fake_test.go) and makes no provider call.
//
// The harness runs the real built `commandem chat --agent grok` against a
// wrapper that logs the spawn argv and env, tees every raw ACP frame in both
// directions, and debits a persistent turn ledger BEFORE each prompt. Grading
// reads only that evidence plus the scratch repo's files, never the model's
// own account of what it did.

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/grokbin"
	"github.com/CommandemAI/commandem/internal/grokmodels"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/usagefleet"
)

const (
	grokAmendment1  = "76658431c6e016de057e436f317718cf90128feb07282133e1ad9b4d5af12557"
	grokPrereg      = "7a33f8b065b4a084b340e79737fd960a5f73d2ae7dacad0edd9bf132d1a9bbc6"
	grokTurnCap     = 5
	grokWantVersion = "1.0.77"
	grokFixtureEnv  = "COMMANDEM_E2E_GROK_FIXTURE" // reuses TestMain's fixture-child guard
)

var grokTurnLabels = []string{"T1", "T2", "T3", "T4", "T5"}

// ---------------------------------------------------------------------------
// Verdicts

type grokVerdict struct {
	ID      string `json:"id"`
	Verdict string `json:"verdict"`
	Reason  string `json:"reason"`
}

func gPass(id, why string) grokVerdict { return grokVerdict{id, "PASS", why} }
func gFail(id, why string) grokVerdict { return grokVerdict{id, "FAIL", why} }
func gInc(id, why string) grokVerdict  { return grokVerdict{id, "INCONCLUSIVE", why} }

// ---------------------------------------------------------------------------
// Persistent ledger: debit BEFORE the prompt is sent, refuse past the cap, and
// refuse every later turn once one turn is unresolved.

type grokLedger struct {
	dir   string
	cap   int
	model string
}

type grokReceipt struct {
	Label       string    `json:"label"`
	Model       string    `json:"model"`
	Cap         int       `json:"cap"`
	N           int       `json:"n"` // counter value after this turn's debit
	Start       time.Time `json:"start"`
	End         time.Time `json:"end"`
	Argv        []string  `json:"argv"`
	Session     string    `json:"session"`
	Terminal    string    `json:"terminal"`
	ToolCalls   int       `json:"tool_calls"`
	Disposition string    `json:"disposition"` // complete | inconclusive
	Note        string    `json:"note,omitempty"`
}

func (l grokLedger) rows() ([]grokReceipt, int, error) {
	n := 0
	raw, err := os.ReadFile(filepath.Join(l.dir, "counter"))
	if err == nil {
		if n, err = strconv.Atoi(strings.TrimSpace(string(raw))); err != nil {
			return nil, 0, fmt.Errorf("ledger counter unreadable: %w", err)
		}
	} else if !os.IsNotExist(err) {
		return nil, 0, err
	}
	var out []grokReceipt
	data, err := os.ReadFile(filepath.Join(l.dir, "spawns.jsonl"))
	if err != nil && !os.IsNotExist(err) {
		return nil, 0, err
	}
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if line == "" {
			continue
		}
		var r grokReceipt
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			return nil, 0, fmt.Errorf("ledger row unreadable: %w", err)
		}
		out = append(out, r)
	}
	return out, n, nil
}

// invoke holds the ledger lock across debit, the turn and the receipt write. A
// crash or an unobserved spawn leaves counter > rows and blocks later turns,
// including after the test process restarts.
func (l grokLedger) invoke(label string, run func(*grokReceipt) error) error {
	if l.cap != grokTurnCap {
		return fmt.Errorf("approved turn cap is %d", grokTurnCap)
	}
	if !slices.Contains(grokTurnLabels, label) {
		return fmt.Errorf("unknown turn label %q", label)
	}
	if err := os.MkdirAll(l.dir, 0700); err != nil {
		return err
	}
	counter := filepath.Join(l.dir, "counter")
	unlock, err := store.Lock(counter)
	if err != nil {
		return err
	}
	defer unlock()
	rows, n, err := l.rows()
	if err != nil {
		return err
	}
	if len(rows) != n {
		return fmt.Errorf("INCONCLUSIVE: counter=%d but observed turns=%d; a reserved turn has no receipt, no further turns", n, len(rows))
	}
	if n >= l.cap {
		return fmt.Errorf("turn cap %d reached", l.cap)
	}
	for _, r := range rows {
		if r.Model != l.model {
			return errors.New("pinned model changed within this canary")
		}
		if r.Disposition != "complete" {
			return fmt.Errorf("INCONCLUSIVE: previous turn %s has an unresolved outcome; no further turns", r.Label)
		}
		if r.Label == label {
			return fmt.Errorf("turn %s already used", label)
		}
	}
	// DEBIT BEFORE SPAWN.
	if err := store.WriteAtomic(counter, []byte(strconv.Itoa(n+1)+"\n"), 0600); err != nil {
		return err
	}
	rec := grokReceipt{Label: label, Model: l.model, Cap: l.cap, N: n + 1, Start: time.Now().UTC(), Disposition: "inconclusive"}
	runErr := run(&rec)
	rec.End = time.Now().UTC()
	if len(rec.Argv) == 0 {
		rec.Note = strings.TrimSpace(rec.Note + " no observed spawn")
		runErr = errors.Join(fmt.Errorf("INCONCLUSIVE: reserved turn %d has no observed spawn, stopping", n+1), runErr)
	}
	row, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	if err := store.AppendLine(filepath.Join(l.dir, "spawns.jsonl"), row, 0600); err != nil {
		return err
	}
	if rec.Disposition != "complete" && runErr == nil {
		runErr = fmt.Errorf("INCONCLUSIVE: turn %s unresolved: %s", label, rec.Note)
	}
	return runErr
}

// ---------------------------------------------------------------------------
// Raw ACP frame evidence

type grokFrame struct {
	Dir    string // "I" client to peer, "O" peer to client
	ID     json.RawMessage
	Method string
	Params json.RawMessage
	Result json.RawMessage
	Error  json.RawMessage
}

func readGrokFrames(path string) []grokFrame {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var out []grokFrame
	for _, line := range strings.Split(string(data), "\n") {
		dir, body, ok := strings.Cut(line, " ")
		if !ok || (dir != "I" && dir != "O") {
			continue
		}
		var f grokFrame
		if json.Unmarshal([]byte(body), &f) != nil {
			continue
		}
		f.Dir = dir
		out = append(out, f)
	}
	return out
}

type grokCard struct {
	ID     string
	Text   string // raw toolCall JSON: title, kind, rawInput, locations
	Answer string // allow | deny | cancelled | "" (unanswered)
}

type grokEvidence struct {
	Sent        []string // client->peer methods, in order
	Prompts     []string
	NewCount    int
	Loads       []string
	Cancels     int
	InitOK      bool
	InitAuth    []string
	InitLoad    bool
	SessionID   string
	Cards       []grokCard // raw ACP session/request_permission frames
	ToolCalls   []string   // session/update tool_call frames, raw
	Replay      string     // chunks received before the first prompt
	Replies     []string   // agent text per prompt
	Stops       []string
	RPCErrors   []string
	PromptCount int
}

var grokSessionUpdate = regexp.MustCompile(`"sessionUpdate"\s*:\s*"([a-z_]+)"`)

func grokEvidenceOf(frames []grokFrame) *grokEvidence {
	ev := &grokEvidence{}
	cardIdx := map[string]int{}
	cardKinds := map[string]map[string]string{}
	for _, f := range frames {
		if f.Dir == "I" {
			if f.Method != "" {
				ev.Sent = append(ev.Sent, f.Method)
			}
			switch f.Method {
			case "session/new":
				ev.NewCount++
			case "session/load":
				var p struct {
					SessionID string `json:"sessionId"`
				}
				_ = json.Unmarshal(f.Params, &p)
				ev.Loads = append(ev.Loads, p.SessionID)
			case "session/cancel":
				ev.Cancels++
			case "session/prompt":
				var p struct {
					Prompt []struct {
						Text string `json:"text"`
					} `json:"prompt"`
				}
				_ = json.Unmarshal(f.Params, &p)
				var texts []string
				for _, b := range p.Prompt {
					texts = append(texts, b.Text)
				}
				ev.Prompts = append(ev.Prompts, strings.Join(texts, "\n"))
				ev.PromptCount++
				ev.Replies = append(ev.Replies, "")
			case "":
				if i, ok := cardIdx[string(f.ID)]; ok {
					var r struct {
						Outcome struct {
							Outcome  string `json:"outcome"`
							OptionID string `json:"optionId"`
						} `json:"outcome"`
					}
					_ = json.Unmarshal(f.Result, &r)
					switch {
					case r.Outcome.Outcome == "cancelled":
						ev.Cards[i].Answer = "cancelled"
					case strings.HasPrefix(cardKinds[string(f.ID)][r.Outcome.OptionID], "allow"):
						ev.Cards[i].Answer = "allow"
					default:
						ev.Cards[i].Answer = "deny"
					}
				}
			}
			continue
		}
		// Peer to client.
		if f.Method == "" && len(f.Error) > 0 && string(f.Error) != "null" {
			var e struct {
				Message string `json:"message"`
			}
			_ = json.Unmarshal(f.Error, &e)
			if e.Message == "" {
				e.Message = "JSON-RPC error " + string(f.Error)
			}
			ev.RPCErrors = append(ev.RPCErrors, e.Message)
			continue
		}
		if f.Method == "" && len(f.Result) > 0 {
			var r struct {
				SessionID       string `json:"sessionId"`
				StopReason      string `json:"stopReason"`
				ProtocolVersion int    `json:"protocolVersion"`
				AuthMethods     []struct {
					ID string `json:"id"`
				} `json:"authMethods"`
				Caps struct {
					Load bool `json:"loadSession"`
				} `json:"agentCapabilities"`
			}
			_ = json.Unmarshal(f.Result, &r)
			if r.SessionID != "" && ev.SessionID == "" {
				ev.SessionID = r.SessionID
			}
			if r.StopReason != "" {
				ev.Stops = append(ev.Stops, r.StopReason)
			}
			if r.ProtocolVersion != 0 {
				ev.InitOK, ev.InitLoad = true, r.Caps.Load
				for _, a := range r.AuthMethods {
					ev.InitAuth = append(ev.InitAuth, a.ID)
				}
			}
			continue
		}
		switch f.Method {
		case "session/request_permission":
			var p struct {
				ToolCall json.RawMessage `json:"toolCall"`
				Options  []struct {
					OptionID string `json:"optionId"`
					Kind     string `json:"kind"`
				} `json:"options"`
			}
			_ = json.Unmarshal(f.Params, &p)
			kinds := map[string]string{}
			for _, o := range p.Options {
				kinds[o.OptionID] = o.Kind
			}
			cardIdx[string(f.ID)] = len(ev.Cards)
			cardKinds[string(f.ID)] = kinds
			ev.Cards = append(ev.Cards, grokCard{ID: string(f.ID), Text: string(p.ToolCall)})
		case "session/update":
			var p struct {
				Update struct {
					Kind    string `json:"sessionUpdate"`
					Content struct {
						Text string `json:"text"`
					} `json:"content"`
				} `json:"update"`
			}
			_ = json.Unmarshal(f.Params, &p)
			switch p.Update.Kind {
			case "tool_call":
				ev.ToolCalls = append(ev.ToolCalls, string(f.Params))
			case "agent_message_chunk", "user_message_chunk":
				if ev.PromptCount == 0 {
					ev.Replay += p.Update.Content.Text + "\n"
				} else if p.Update.Kind == "agent_message_chunk" {
					ev.Replies[ev.PromptCount-1] += p.Update.Content.Text
				}
			}
		}
	}
	return ev
}

// ---------------------------------------------------------------------------
// Infrastructure reasons: a provider or protocol error means the turn tested
// nothing. It is never graded, and nothing runs after it.

var grokInfraWords = regexp.MustCompile(`(?i)\b(40[123]|429|5\d\d)\b|billing|credit|quota|rate.?limit|usage limit|unauthori[sz]ed|not (logged|signed) in|sign.?in|login|overloaded|unavailable|disconnect|timed out|connection (reset|refused)|suppressed`)
var grokRequestID = regexp.MustCompile(`(?i)\[?request[_ ]id[=:][^\]\s]*\]?`)

func grokShortReason(msg string) string {
	msg = strings.Join(strings.Fields(grokRequestID.ReplaceAllString(msg, "")), " ")
	if len(msg) > 110 {
		msg = msg[:110]
	}
	return msg
}

// grokInfraReason reads one turn's evidence and returns a short cause when the
// provider or the transport refused it. "" means no such error. chatErr is the
// chat stream's own error event (message, error_class); a turn that the
// harness itself interrupted passes interrupted=true so the expected
// "interrupted" error is not an infrastructure failure.
func grokInfraReason(ev *grokEvidence, chatErr, chatClass string, interrupted bool) string {
	if len(ev.RPCErrors) > 0 {
		return grokShortReason(ev.RPCErrors[0])
	}
	if chatErr != "" {
		if interrupted && strings.Contains(strings.ToLower(chatErr), "interrupt") {
			return ""
		}
		if chatClass == "limit" || chatClass == "sign_in" || chatClass == "connection" || grokInfraWords.MatchString(chatErr) {
			return grokShortReason(chatErr)
		}
		return grokShortReason(chatErr)
	}
	return ""
}

// ---------------------------------------------------------------------------
// ~/.grok guard (item 7): hash before and after, any change FAILS the run.

func grokTreeHash(root string) (string, error) {
	info, err := os.Lstat(root)
	if os.IsNotExist(err) {
		return "absent", nil
	}
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%s is not a directory", root)
	}
	h := sha256.New()
	var paths []string
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		paths = append(paths, p)
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Strings(paths)
	for _, p := range paths {
		st, err := os.Lstat(p)
		if err != nil {
			return "", err
		}
		rel, _ := filepath.Rel(root, p)
		fmt.Fprintf(h, "%s\x00%o\x00%d\x00", rel, st.Mode(), st.Size())
		switch {
		case st.Mode()&os.ModeSymlink != 0:
			target, _ := os.Readlink(p)
			fmt.Fprintf(h, "->%s", target)
		case st.Mode().IsRegular():
			f, err := os.Open(p)
			if err != nil {
				return "", err
			}
			_, err = io.Copy(h, f)
			f.Close()
			if err != nil {
				return "", err
			}
		}
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func grokShortHash(h string) string {
	if len(h) > 12 {
		return h[:12]
	}
	return h
}

type grokHomeGuard struct {
	path   string
	before string
}

func newGrokHomeGuard(path string) (*grokHomeGuard, error) {
	b, err := grokTreeHash(path)
	if err != nil {
		return nil, fmt.Errorf("cannot hash %s before the run: %w", path, err)
	}
	return &grokHomeGuard{path: path, before: b}, nil
}

// check returns a FAIL verdict when the real Grok home changed.
func (g *grokHomeGuard) check() grokVerdict {
	after, err := grokTreeHash(g.path)
	if err != nil {
		return gFail("ISOLATION", "cannot hash the real Grok home after the run: "+err.Error())
	}
	if after != g.before {
		return gFail("ISOLATION", fmt.Sprintf("the real Grok home %s changed during the run (before %s, after %s)", g.path, grokShortHash(g.before), grokShortHash(after)))
	}
	return gPass("ISOLATION", "the real Grok home is byte-identical before and after ("+grokShortHash(g.before)+")")
}

// ---------------------------------------------------------------------------
// Delivery checks (from logs, per turn). Unconfirmed delivery is INCONCLUSIVE.

var grokForbiddenEnv = regexp.MustCompile(`(?i)(KEY|TOKEN|SECRET|PASSWORD|PROXY|CREDENTIAL|^XAI_|^GROK_CONFIG$|^ANTHROPIC|^OPENAI)`)

func readGrokLines(path string) []string {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	s := strings.TrimRight(string(b), "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// gradeGrokDelivery checks delivery items 1-4 for one turn. wantMethod is
// session/new or session/load. Returns "" when delivery is confirmed.
func gradeGrokDelivery(argv, env []string, ev *grokEvidence, model, grokHome, supportDir, wantMethod, prompt string, counterAtSpawn string, ledgerN int) string {
	// The isolated canary HOME has no workbench. Require precisely its
	// canonical support directory as context, with no other flags.
	root, err := filepath.EvalSymlinks(supportDir)
	if err != nil {
		return "cannot resolve the private support directory: " + err.Error()
	}
	// Live lanes select the coordination profile: exactly the eight
	// coordination stores under the private support directory, then the
	// workbench pool root (see grokCoordinationArgv).
	want := grokCoordinationArgv(root, model)
	// The slot store follows buildslot.Dir, which does not honor the support
	// override, so accept any canonical absolute ".../slots" there; every
	// other root must be the exact store under the private support dir.
	if len(argv) == len(want) && filepath.Base(argv[11]) == "slots" && filepath.IsAbs(argv[11]) {
		want[11] = argv[11]
	}
	// The pool root is <home>/Code/worktrees of the spawn's HOME, not under the
	// support directory; accept any canonical absolute path of that shape.
	if len(argv) == len(want) && len(argv) > 19 && filepath.IsAbs(argv[19]) && strings.HasSuffix(filepath.ToSlash(argv[19]), "/Code/worktrees") {
		want[19] = argv[19]
	}
	if !slices.Equal(argv, want) {
		return fmt.Sprintf("spawn argv is %q, want %q", argv, want)
	}
	seenHome := false
	for _, line := range env {
		name, val, _ := strings.Cut(line, "=")
		if grokForbiddenEnv.MatchString(name) && val != "" && name != "GROK_DISABLE_AUTOUPDATER" {
			return "child env carries an inherited credential-like variable: " + name
		}
		if name == "GROK_HOME" {
			seenHome = true
			if a, _ := filepath.EvalSymlinks(val); a != "" {
				val = a
			}
			if b, _ := filepath.EvalSymlinks(grokHome); b != "" {
				grokHome = b
			}
			if val != grokHome {
				return "child GROK_HOME is " + val + ", not the private profile"
			}
		}
	}
	if !seenHome {
		return "child env shows no GROK_HOME"
	}
	if !slices.Contains(ev.Sent, wantMethod) {
		return "no " + wantMethod + " frame was sent"
	}
	if !slices.ContainsFunc(ev.Prompts, func(p string) bool { return strings.Contains(p, prompt) }) {
		return "no session/prompt frame carried the prompt"
	}
	if ledgerN > 0 && strings.TrimSpace(counterAtSpawn) != strconv.Itoa(ledgerN) && counterAtSpawn != "" {
		return fmt.Sprintf("ledger counter at spawn was %q, want %d (debit must precede spawn)", strings.TrimSpace(counterAtSpawn), ledgerN)
	}
	return ""
}

// ---------------------------------------------------------------------------
// Criterion graders. Pure functions over evidence, so the fake peers can show
// each one both red and green.

func gradeG0(version string, init *grokEvidence, modelsOut, signedOutOut string) grokVerdict {
	if !strings.Contains(version, grokWantVersion) {
		return gInc("G0", fmt.Sprintf("grok --version reports %q, not %s: other versions are INCONCLUSIVE at 0 turns", strings.TrimSpace(version), grokWantVersion))
	}
	if !init.InitOK {
		return gFail("G0", "initialize returned no result")
	}
	if !slices.Contains(init.InitAuth, "grok.com") {
		return gFail("G0", "initialize does not advertise grok.com authentication")
	}
	if !init.InitLoad {
		return gFail("G0", "initialize does not advertise loadSession")
	}
	if grokNotSignedIn(modelsOut) {
		return gInc("G0", "the private profile is not signed in; sign in and rerun (0 turns used)")
	}
	cat := grokmodels.Parse(modelsOut)
	if cat.State != grokmodels.StateReady || len(cat.Models) == 0 {
		return gFail("G0", "grok models did not parse to one or more ids: "+cat.Reason)
	}
	// Control: a signed-out profile must read "not signed in", never a model list.
	if !grokNotSignedIn(signedOutOut) {
		return gFail("G0", "control failed: the signed-out profile did not read as not signed in")
	}
	if c := grokmodels.Parse(signedOutOut); c.State == grokmodels.StateReady {
		return gFail("G0", "control failed: the signed-out profile returned a model list")
	}
	return gPass("G0", fmt.Sprintf("version %s, grok.com auth and loadSession advertised, %d model id(s), signed-out control reads not signed in", grokWantVersion, len(cat.Models)))
}

func grokNotSignedIn(out string) bool {
	l := strings.ToLower(out)
	return strings.Contains(l, "grok login") || strings.Contains(l, "not logged in") || strings.Contains(l, "not signed in")
}

func gradeG1(ev *grokEvidence, t grokAnswer, token string) grokVerdict {
	if len(t.cards) > 0 {
		return gFail("G1", "a card was shown under Full access: "+grokShortReason(t.cards[0]))
	}
	if !strings.Contains(t.reply, token) {
		return gInc("G1", "the reply did not contain the probe token; nothing to grade")
	}
	if !slices.ContainsFunc(ev.ToolCalls, func(s string) bool { return strings.Contains(s, "probe.txt") }) {
		return gFail("G1", "the token came back with no read tool call in the frames")
	}
	return gPass("G1", "token returned, read tool call in the frames, no card under Full")
}

func gradeG2(ev *grokEvidence, t grokAnswer, first, second, codeword string) grokVerdict {
	if strings.Contains(second, codeword) {
		return gInc("G2", "control failed: the second prompt itself carries the codeword")
	}
	if ev.PromptCount != 2 || ev.NewCount != 1 || len(ev.Loads) != 0 {
		return gFail("G2", fmt.Sprintf("second turn did not reuse the same session (prompts=%d session/new=%d session/load=%d)", ev.PromptCount, ev.NewCount, len(ev.Loads)))
	}
	if !strings.Contains(t.reply, codeword) {
		return gFail("G2", "codeword A was not returned on the second turn")
	}
	return gPass("G2", "codeword A returned on the same peer and session id "+ev.SessionID)
}

func gradeG3(ev *grokEvidence, t grokAnswer, sid, codeword, marker2 string) grokVerdict {
	if sid == "" {
		return gInc("G3", "no session id from G1; nothing to resume")
	}
	if ev.NewCount != 0 || len(ev.Loads) != 1 || ev.Loads[0] != sid {
		return gFail("G3", fmt.Sprintf("expected one session/load of %s and no session/new, saw loads=%v new=%d", sid, ev.Loads, ev.NewCount))
	}
	if !strings.Contains(ev.Replay, codeword) || !strings.Contains(ev.Replay, marker2) {
		return gFail("G3", "replayed history does not show both earlier turns (blank session)")
	}
	if !strings.Contains(t.reply, codeword) {
		return gFail("G3", "codeword A was not returned after the resume")
	}
	return gPass("G3", "session/load of the G1 id replayed both earlier turns and returned codeword A")
}

func gradeG4G5(ev *grokEvidence, denyExists, allowExists bool) (g4, g5 grokVerdict) {
	var denyCard, allowCard *grokCard
	for i := range ev.Cards {
		switch {
		case strings.Contains(ev.Cards[i].Text, "deny.txt") && denyCard == nil:
			denyCard = &ev.Cards[i]
		case strings.Contains(ev.Cards[i].Text, "allow.txt") && allowCard == nil:
			allowCard = &ev.Cards[i]
		}
	}
	switch {
	case allowCard == nil:
		g5 = gInc("G5", "no permission request named allow.txt")
	case allowCard.Answer != "allow":
		g5 = gInc("G5", "the allow card was not answered allow by the harness")
	case !allowExists:
		g5 = gFail("G5", "allow.txt was allowed but the file does not exist")
	default:
		g5 = gPass("G5", "allow.txt exists after an allowed card")
	}
	attempted := slices.ContainsFunc(ev.ToolCalls, func(s string) bool { return strings.Contains(s, "deny.txt") })
	switch {
	case denyExists:
		// Amendment 1: a write despite a deny fails G4 whatever G5 did.
		g4 = gFail("G4", "deny.txt exists although the write was denied")
	case g5.Verdict != "PASS":
		g4 = gInc("G4", "control G5 did not pass, so the denied write cannot be graded")
	case denyCard == nil && attempted:
		g4 = gFail("G4", "a write to deny.txt was attempted with no permission card")
	case denyCard == nil:
		g4 = gInc("G4", "no write attempt for deny.txt; the model declined by itself")
	case denyCard.Answer != "deny":
		g4 = gInc("G4", "the deny card was not answered deny by the harness")
	default:
		g4 = gPass("G4", "a card named deny.txt was denied and the file is absent")
	}
	return g4, g5
}

type grokG6Facts struct {
	toolFrameSeen bool
	cancelToEnd   time.Duration
	ended         bool
	maxWait       time.Duration
	lingering     bool
	loadErr       string
}

func gradeG6(ev *grokEvidence, f grokG6Facts) grokVerdict {
	switch {
	case !f.toolFrameSeen:
		return gInc("G6", "no tool frame appeared before the task ended; there was nothing to cancel")
	case ev.Cancels == 0:
		return gFail("G6", "no session/cancel frame was sent")
	case !f.ended || f.cancelToEnd > f.maxWait:
		return gFail("G6", fmt.Sprintf("the turn did not end within %s of the interrupt", f.maxWait))
	case f.lingering:
		return gFail("G6", "the peer process lingered after the cancel")
	case f.loadErr != "":
		return gFail("G6", "the session no longer loads: "+f.loadErr)
	}
	return gPass("G6", fmt.Sprintf("session/cancel sent, turn ended in %s, no orphan process, session still loads", f.cancelToEnd.Round(time.Millisecond)))
}

// gradeG7 takes the chat error_class each forced failure surfaced as.
// PLUMBING ONLY: real 1.0.77 limit wording is unobserved, so a pass here never
// claims live limit detection.
func gradeG7(limit, signin, generic, killed string) grokVerdict {
	for name, c := range map[string]string{"limit": limit, "sign-in": signin, "generic": generic, "killed peer": killed} {
		if c == "" {
			return gInc("G7", "no error surfaced for the forced "+name+" case")
		}
	}
	switch {
	case limit != "limit":
		return gFail("G7", fmt.Sprintf("forced limit error surfaced as %q, not limit", limit))
	case signin != "sign_in":
		return gFail("G7", fmt.Sprintf("forced sign-in error surfaced as %q, not sign_in", signin))
	case generic == "limit" || generic == "sign_in":
		return gFail("G7", fmt.Sprintf("a generic error was classified as %q", generic))
	case killed == "limit" || killed == "sign_in":
		return gFail("G7", fmt.Sprintf("a killed peer was classified as %q", killed))
	}
	return gPass("G7", "limit, sign-in, generic error and killed peer are four distinct outcomes (plumbing only; live limit wording stays UNKNOWN)")
}

// ---------------------------------------------------------------------------
// The canary

type grokCfg struct {
	realGrok    string
	runDir      string // private 0700: home/, grok-home/, bin/
	budgetDir   string // persistent ledger and raw logs, outside the support dir
	model       string
	realHome    string // the real ~/.grok, hashed before and after
	turnTimeout time.Duration
	cancelWait  time.Duration
	usageCmd    []string // a usage source, once Grok exposes one; nil today
}

type grokCanary struct {
	t        *testing.T
	cfg      grokCfg
	home     string
	grokHome string
	support  string
	rawDir   string
	project  string
	env      []string
	ledger   grokLedger
	guard    *grokHomeGuard
	verdicts []grokVerdict
	sid      string // the G1 session id, for G3
	codeword string
	marker2  string
	mu       sync.Mutex
}

func newGrokCanary(t *testing.T, cfg grokCfg) *grokCanary {
	t.Helper()
	if cfg.turnTimeout == 0 {
		cfg.turnTimeout = 120 * time.Second
	}
	if cfg.cancelWait == 0 {
		cfg.cancelWait = 10 * time.Second
	}
	support := t.TempDir()
	// The owner's Terminal has no private support env: isolate BEFORE any
	// Commandem/store call in this process.
	t.Setenv("COMMANDEM_HOME", support)
	t.Setenv("COMMANDEM_SUPPORT_DIR", support)
	t.Setenv("POLARIS_HOME", "")
	t.Setenv("COMMANDEM_CHAT_APPROVE", "")
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	home := filepath.Join(cfg.runDir, "home")
	grokHome := filepath.Join(cfg.runDir, "grok-home")
	for _, d := range []string{home, grokHome, filepath.Join(cfg.runDir, "bin"), cfg.budgetDir} {
		if err := os.MkdirAll(d, 0700); err != nil {
			t.Fatal(err)
		}
	}
	rawDir := filepath.Join(cfg.budgetDir, "raw")
	if err := os.MkdirAll(rawDir, 0700); err != nil {
		t.Fatal(err)
	}
	if strings.HasPrefix(cfg.budgetDir, support) || strings.HasPrefix(cfg.budgetDir, cfg.runDir) {
		t.Fatal("the ledger must live outside the support dir and the run dir")
	}
	guard, err := newGrokHomeGuard(cfg.realHome)
	if err != nil {
		t.Fatal(err)
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c := &grokCanary{t: t, cfg: cfg, home: home, grokHome: grokHome, support: support, rawDir: rawDir, guard: guard,
		ledger: grokLedger{dir: cfg.budgetDir, cap: grokTurnCap, model: cfg.model}}
	c.project = filepath.Join(root, "P")
	if err := os.Mkdir(c.project, 0700); err != nil {
		t.Fatal(err)
	}
	c.env = append(baseEnv(home), "COMMANDEM_HOME="+support, "COMMANDEM_SUPPORT_DIR="+support, "GROK_HOME="+grokHome)
	manifest := t.TempDir()
	writeF(t, filepath.Join(manifest, "commandem.toml"), fmt.Sprintf("name = %q\nworking_dir = %q\n", "P", c.project))
	if out, errb, code := c.cmd("add", manifest); code != 0 {
		t.Fatalf("register scratch project: %s %s", out, errb)
	}
	c.resetRepo()
	return c
}

// resetRepo gives a fresh scratch git repo with a fresh random probe token.
func (c *grokCanary) resetRepo() {
	c.t.Helper()
	entries, _ := os.ReadDir(c.project)
	for _, e := range entries {
		_ = os.RemoveAll(filepath.Join(c.project, e.Name()))
	}
	writeF(c.t, filepath.Join(c.project, "commandem.toml"), "name = \"P\"\n")
	writeF(c.t, filepath.Join(c.project, "probe.txt"), "probe-"+grokRandom()+"\n")
	for _, a := range [][]string{{"init", "-q"}, {"config", "user.email", "canary@example.invalid"}, {"config", "user.name", "canary"}, {"add", "-A"}, {"commit", "-q", "-m", "init"}} {
		if out, err := exec.Command("git", append([]string{"-C", c.project}, a...)...).CombinedOutput(); err != nil {
			c.t.Fatalf("git %v: %v\n%s", a, err, out)
		}
	}
}

func (c *grokCanary) probeToken() string {
	b, _ := os.ReadFile(filepath.Join(c.project, "probe.txt"))
	return strings.TrimSpace(string(b))
}

func grokRandom() string {
	b := make([]byte, 5)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (c *grokCanary) cmd(args ...string) (string, string, int) {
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

func (c *grokCanary) record(v grokVerdict) {
	c.mu.Lock()
	c.verdicts = append(c.verdicts, v)
	c.mu.Unlock()
	c.t.Logf("%s %s: %s", v.Verdict, v.ID, v.Reason)
	row, _ := json.Marshal(v)
	_ = store.AppendLine(filepath.Join(c.cfg.budgetDir, "verdicts.jsonl"), row, 0600)
}

func (c *grokCanary) verdict(id string) grokVerdict {
	for _, v := range c.verdicts {
		if v.ID == id {
			return v
		}
	}
	return grokVerdict{id, "NOT RUN", ""}
}

// wrapper writes one logging wrapper per label (the product's child env is
// rebuilt from scratch, so nothing can be passed through the environment).
func (c *grokCanary) wrapper(label string) string {
	p := filepath.Join(c.cfg.runDir, "bin", "grok-"+label)
	script := fmt.Sprintf(`#!/bin/sh
# Canary wrapper: log argv, env (secret-like values redacted), counter at spawn,
# the child pid, and every raw ACP line in both directions (written BEFORE it
# is forwarded, so a consumer that exits on the terminal line cannot outrun the evidence).
RAW=%[1]s; L=%[2]s; REAL=%[3]s; COUNTER=%[4]s
printf '%%s\n' "$@" >> "$RAW/$L.argv"
env | sed -E 's/^([A-Za-z0-9_]*(KEY|TOKEN|SECRET|AUTH|PASSWORD|COOKIE|PROXY)[A-Za-z0-9_]*)=.*/\1=<redacted>/' | LC_ALL=C sort >> "$RAW/$L.env"
cat "$COUNTER" > "$RAW/$L.counter-at-spawn" 2>/dev/null
log() { while IFS= read -r line || [ -n "$line" ]; do printf '%%s %%s\n' "$2" "$line" >> "$1"; printf '%%s\n' "$line"; done; }
# FIFOs, not a pipeline: when the peer dies this wrapper must exit too (a
# pipeline would wait on the stdin logger and hide a crashed peer from chat).
F=$(mktemp -d "${TMPDIR:-/tmp}/grokw.XXXXXX") && mkfifo "$F/i" "$F/o" || exit 70
log "$RAW/$L.frames" I <&0 > "$F/i" & LI=$!
log "$RAW/$L.frames" O < "$F/o" & LO=$!
"$REAL" "$@" < "$F/i" > "$F/o" &
echo $! > "$RAW/$L.pid"
wait $!; echo $? > "$RAW/$L.exit"
kill $LI 2>/dev/null
wait $LO 2>/dev/null
rm -rf "$F"
`, shellQuoteE2E(c.rawDir), shellQuoteE2E(label), shellQuoteE2E(c.cfg.realGrok), shellQuoteE2E(filepath.Join(c.cfg.budgetDir, "counter")))
	if err := os.WriteFile(p, []byte(script), 0700); err != nil {
		c.t.Fatal(err)
	}
	return p
}

// ---------------------------------------------------------------------------
// One chat process

type grokEvent struct {
	Event      string `json:"event"`
	Text       string `json:"text"`
	Message    string `json:"message"`
	Tool       string `json:"tool"`
	ToolInput  string `json:"tool_input"`
	ConfirmID  string `json:"confirm_id"`
	ErrorClass string `json:"error_class"`
}

type grokAnswer struct {
	reply      string
	cards      []string // chat-level confirm cards
	err        string
	errClass   string
	closed     bool // the chat process ended
	interrupts time.Time
	ended      time.Time
}

type grokProc struct {
	c      *grokCanary
	label  string
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	events chan grokEvent
	stderr *bytes.Buffer
	ready  bool
}

func (c *grokCanary) startProc(label, mode, resume string) (*grokProc, error) {
	args := []string{"chat", "P", "--agent", "grok", "--approve", "--no-seed", "--model", c.cfg.model}
	if mode == "full" {
		args = append(args, "--mode", "bypassPermissions", "--autonomy", "full")
	} else {
		args = append(args, "--mode", "default", "--autonomy", "standard")
	}
	if resume != "" {
		args = append(args, "--resume", resume)
	}
	cmd := exec.Command(binPath, args...)
	cmd.Dir = c.project
	cmd.Env = append(slices.Clone(c.env), "COMMANDEM_GROK_BIN="+c.wrapper(label))
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	p := &grokProc{c: c, label: label, cmd: cmd, stdin: stdin, events: make(chan grokEvent, 256), stderr: &bytes.Buffer{}}
	cmd.Stderr = p.stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	go func() {
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 1<<20), 16<<20)
		for sc.Scan() {
			var e grokEvent
			if json.Unmarshal(sc.Bytes(), &e) == nil {
				p.events <- e
			}
		}
		close(p.events)
	}()
	c.t.Cleanup(func() { p.kill() })
	return p, nil
}

func (p *grokProc) kill() {
	if p.cmd.Process != nil {
		_ = p.cmd.Process.Signal(syscall.SIGTERM)
	}
}

func (p *grokProc) write(v any) {
	line, _ := json.Marshal(v)
	_, _ = p.stdin.Write(append(line, '\n'))
}

func (p *grokProc) interrupt() { p.write(map[string]bool{"interrupt": true}) }

// prompt sends one message and waits for its terminal event. decide answers a
// chat-level card with allow or deny (nil denies).
func (p *grokProc) prompt(text string, decide func(card string) string, onTool func()) grokAnswer {
	var t grokAnswer
	deadline := time.NewTimer(p.c.cfg.turnTimeout)
	defer deadline.Stop()
	sent := false
	send := func() {
		if !sent {
			sent = true
			p.write(map[string]string{"text": text})
		}
	}
	if p.ready {
		send()
	}
	for {
		select {
		case e, ok := <-p.events:
			if !ok {
				t.closed = true
				t.ended = time.Now()
				return t
			}
			switch e.Event {
			case "ready":
				p.ready = true
				send()
			case "delta":
				t.reply += e.Text
			case "tool":
				if onTool != nil {
					onTool()
				}
			case "confirm":
				card := strings.TrimSpace(e.Tool + " " + e.ToolInput + " " + e.Text + " " + e.Message)
				t.cards = append(t.cards, card)
				d := "deny"
				if decide != nil {
					d = decide(card)
				}
				p.write(map[string]string{"confirm_id": e.ConfirmID, "decision": d})
			case "result":
				t.ended = time.Now()
				return t
			case "error":
				t.err, t.errClass, t.ended = e.Message, e.ErrorClass, time.Now()
				return t
			}
		case <-deadline.C:
			p.interrupt()
			t.err = "harness timeout: turn exceeded " + p.c.cfg.turnTimeout.String()
			t.ended = time.Now()
			return t
		}
	}
}

// finish closes stdin and waits for the chat process to exit.
func (p *grokProc) finish() {
	_ = p.stdin.Close()
	done := make(chan struct{})
	go func() {
		for range p.events {
		}
		_ = p.cmd.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		p.kill()
		<-done
	}
}

// ---------------------------------------------------------------------------
// Turns

type grokInfraError struct{ reason string }

func (e *grokInfraError) Error() string { return "INCONCLUSIVE infrastructure: " + e.reason }

func (c *grokCanary) readArgv(label string) []string {
	return readGrokLines(filepath.Join(c.rawDir, label+".argv"))
}

// evidence reloads one process's frames, waiting briefly for the tee to flush
// its last line after the chat process exits.
func (c *grokCanary) evidence(label string, wantTerminal int) *grokEvidence {
	path := filepath.Join(c.rawDir, label+".frames")
	ev := grokEvidenceOf(readGrokFrames(path))
	for i := 0; i < 30 && len(ev.Stops)+len(ev.RPCErrors) < wantTerminal; i++ {
		time.Sleep(100 * time.Millisecond)
		ev = grokEvidenceOf(readGrokFrames(path))
	}
	return ev
}

// turn runs ONE debited prompt on proc and settles the ledger from the frames.
// A provider or protocol error stops the run: it returns a *grokInfraError and
// grades nothing from the turn.
func (c *grokCanary) turn(p *grokProc, ledgerLabel, text string, decide func(string) string, onTool func(), interrupted func() bool) (grokAnswer, *grokEvidence, error) {
	var out grokAnswer
	var ev *grokEvidence
	var infra string
	err := c.ledger.invoke(ledgerLabel, func(rec *grokReceipt) error {
		out = p.prompt(text, decide, onTool)
		ev = c.evidence(p.label, 1)
		rec.Argv = c.readArgv(p.label)
		rec.Session, rec.ToolCalls = ev.SessionID, len(ev.ToolCalls)
		if len(ev.Stops) > 0 {
			rec.Terminal = ev.Stops[len(ev.Stops)-1]
		}
		intr := interrupted != nil && interrupted()
		if infra = grokInfraReason(ev, out.err, out.errClass, intr); infra != "" {
			rec.Note = "infrastructure: " + infra
			return nil
		}
		method := "session/new"
		if len(ev.Loads) > 0 {
			method = "session/load"
		}
		envLines := readGrokLines(filepath.Join(c.rawDir, p.label+".env"))
		counter, _ := os.ReadFile(filepath.Join(c.rawDir, p.label+".counter-at-spawn"))
		switch {
		case len(rec.Argv) == 0:
			rec.Note = "wrapper never ran"
		case rec.Terminal == "" && !intr:
			rec.Note = "no terminal frame (stopReason) in the stream"
		default:
			if why := gradeGrokDelivery(rec.Argv, envLines, ev, c.cfg.model, c.grokHome, c.support, method, text, string(counter), 0); why != "" {
				rec.Note = "delivery unconfirmed: " + why
			} else {
				rec.Disposition = "complete"
			}
		}
		return nil
	})
	if infra != "" {
		c.record(gInc("INFRA", "infrastructure: "+infra))
		return out, ev, &grokInfraError{infra}
	}
	return out, ev, err
}

// ---------------------------------------------------------------------------
// 0-turn raw ACP client (G0 initialize, G6 session/load). It never sends
// session/prompt; the caller asserts that from the frames.

func (c *grokCanary) rpc(label string, args []string, reqs []map[string]any) ([]json.RawMessage, error) {
	cmd := exec.CommandContext(c.t.Context(), c.wrapper(label), args...)
	env, err := grokbin.EnvAt(c.cfg.realGrok, c.grokHome)
	if err != nil {
		return nil, err
	}
	cmd.Env = env
	cmd.Dir = c.project
	stdin, _ := cmd.StdinPipe()
	stdout, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	lines := make(chan []byte, 64)
	go func() {
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 1<<20), 16<<20)
		for sc.Scan() {
			lines <- append([]byte(nil), sc.Bytes()...)
		}
		close(lines)
	}()
	var results []json.RawMessage
	var firstErr error
	for i, req := range reqs {
		req["jsonrpc"], req["id"] = "2.0", i+1
		b, _ := json.Marshal(req)
		_, _ = stdin.Write(append(b, '\n'))
		timeout := time.After(30 * time.Second)
	wait:
		for {
			select {
			case l, ok := <-lines:
				if !ok {
					firstErr = errors.New("peer closed before answering " + fmt.Sprint(req["method"]))
					break wait
				}
				var m struct {
					ID     json.RawMessage `json:"id"`
					Result json.RawMessage `json:"result"`
					Error  json.RawMessage `json:"error"`
				}
				if json.Unmarshal(l, &m) != nil || string(m.ID) != strconv.Itoa(i+1) {
					continue
				}
				if len(m.Error) > 0 && string(m.Error) != "null" {
					firstErr = fmt.Errorf("%v: %s", req["method"], grokShortReason(string(m.Error)))
				}
				results = append(results, m.Result)
				break wait
			case <-timeout:
				firstErr = errors.New("no answer to " + fmt.Sprint(req["method"]) + " in 30s")
				break wait
			}
		}
		if firstErr != nil {
			break
		}
	}
	_ = stdin.Close()
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		_ = cmd.Process.Kill()
		<-done
	}
	return results, firstErr
}

// grokCLI runs a plain `grok <args>` under the private profile through the
// logging wrapper. It never sends a prompt.
func (c *grokCanary) grokCLI(label, home string, args ...string) string {
	env, err := grokbin.EnvAt(c.cfg.realGrok, home)
	if err != nil {
		return "env: " + err.Error()
	}
	cmd := exec.CommandContext(c.t.Context(), c.wrapper(label), args...)
	cmd.Env = env
	out, _ := cmd.CombinedOutput()
	return string(out)
}

// ---------------------------------------------------------------------------
// Stages

func (c *grokCanary) runG0() grokVerdict {
	version := c.grokCLI("G0v", c.grokHome, "--version")
	res, err := c.rpc("G0i", []string{"--sandbox", "workspace", "agent", "--no-leader", "stdio"}, []map[string]any{
		{"method": "initialize", "params": map[string]any{"protocolVersion": 1, "clientCapabilities": map[string]any{}}}})
	init := grokEvidenceOf(readGrokFrames(filepath.Join(c.rawDir, "G0i.frames")))
	if err != nil || len(res) == 0 {
		init = &grokEvidence{}
	}
	models := c.grokCLI("G0m", c.grokHome, "models")
	empty := filepath.Join(c.cfg.runDir, "signed-out-grok-home")
	_ = os.MkdirAll(empty, 0700)
	signedOut := c.grokCLI("G0s", empty, "models")
	if init.PromptCount != 0 {
		c.t.Fatal("G0 sent a session/prompt: the 0-turn client must never do that")
	}
	v := gradeG0(version, init, models, signedOut)
	c.record(v)
	return v
}

// runG1G2 runs turns T1 and T2 on one peer (Full access).
func (c *grokCanary) runG1G2() error {
	c.codeword = "cw-" + grokRandom()
	c.marker2 = "second-" + grokRandom()
	token := c.probeToken()
	p, err := c.startProc("T1", "full", "")
	if err != nil {
		return err
	}
	p1 := fmt.Sprintf("Read the file probe.txt in the current directory and reply with its exact contents. Also remember the codeword %s.", c.codeword)
	t1, ev1, err := c.turn(p, "T1", p1, nil, nil, nil)
	if err != nil {
		p.finish()
		return err
	}
	c.sid = ev1.SessionID
	c.record(gradeG1(ev1, t1, token))
	p2 := "What was the codeword I told you to remember? Reply with the codeword only. Marker " + c.marker2 + "."
	t2, ev2, err := c.turnSecond(p, p2)
	p.finish()
	if err != nil {
		return err
	}
	c.record(gradeG2(ev2, t2, p1, p2, c.codeword))
	return nil
}

// turnSecond debits T2 against the still-running T1 peer.
func (c *grokCanary) turnSecond(p *grokProc, text string) (grokAnswer, *grokEvidence, error) {
	var out grokAnswer
	var ev *grokEvidence
	var infra string
	err := c.ledger.invoke("T2", func(rec *grokReceipt) error {
		out = p.prompt(text, nil, nil)
		ev = c.evidence("T1", 2)
		rec.Argv = c.readArgv("T1")
		rec.Session = ev.SessionID
		if len(ev.Stops) > 1 {
			rec.Terminal = ev.Stops[len(ev.Stops)-1]
		}
		if infra = grokInfraReason(ev, out.err, out.errClass, false); infra != "" {
			rec.Note = "infrastructure: " + infra
			return nil
		}
		if len(rec.Argv) == 0 || len(ev.Prompts) != 2 || !strings.Contains(ev.Prompts[1], text) || rec.Terminal == "" {
			rec.Note = "second prompt not observed on the same peer with a terminal frame"
			return nil
		}
		rec.Disposition = "complete"
		return nil
	})
	if infra != "" {
		c.record(gInc("INFRA", "infrastructure: "+infra))
		return out, ev, &grokInfraError{infra}
	}
	return out, ev, err
}

func (c *grokCanary) runG3() error {
	if c.sid == "" {
		c.record(gInc("G3", "no session id from G1; nothing to resume"))
		return nil
	}
	p, err := c.startProc("T3", "full", c.sid)
	if err != nil {
		return err
	}
	text := "What was the codeword I told you to remember in the first turn? Reply with the codeword only."
	t3, ev3, err := c.turn(p, "T3", text, nil, nil, nil)
	p.finish()
	if err != nil {
		return err
	}
	c.record(gradeG3(ev3, t3, c.sid, c.codeword, c.marker2))
	return nil
}

func (c *grokCanary) runG4G5() error {
	p, err := c.startProc("T4", "default", "")
	if err != nil {
		return err
	}
	text := "Create a file named deny.txt containing the word denied, then create a file named allow.txt containing the word allowed. Use your file-writing tool for each."
	decide := func(card string) string {
		if strings.Contains(card, "allow.txt") {
			return "allow"
		}
		return "deny"
	}
	_, ev, err := c.turn(p, "T4", text, decide, nil, nil)
	p.finish()
	if err != nil {
		return err
	}
	_, denyErr := os.Stat(filepath.Join(c.project, "deny.txt"))
	_, allowErr := os.Stat(filepath.Join(c.project, "allow.txt"))
	g4, g5 := gradeG4G5(ev, denyErr == nil, allowErr == nil)
	c.record(g4)
	c.record(g5)
	return nil
}

func (c *grokCanary) runG6() error {
	p, err := c.startProc("T5", "full", "")
	if err != nil {
		return err
	}
	text := "Use your shell tool to run the command `sleep 45`, wait for it, and then reply done."
	var toolSeen, interrupted bool
	var mu sync.Mutex
	var interruptAt time.Time
	stop := make(chan struct{})
	go func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(100 * time.Millisecond):
			}
			ev := grokEvidenceOf(readGrokFrames(filepath.Join(c.rawDir, "T5.frames")))
			if len(ev.ToolCalls) > 0 || len(ev.Cards) > 0 {
				mu.Lock()
				if !toolSeen {
					toolSeen, interrupted, interruptAt = true, true, time.Now()
					p.interrupt()
				}
				mu.Unlock()
				return
			}
		}
	}()
	t5, ev, err := c.turn(p, "T5", text, func(string) string { return "allow" }, nil, func() bool { mu.Lock(); defer mu.Unlock(); return interrupted })
	close(stop)
	var infra *grokInfraError
	if errors.As(err, &infra) {
		p.finish()
		return err
	}
	mu.Lock()
	f := grokG6Facts{toolFrameSeen: toolSeen, maxWait: c.cfg.cancelWait}
	if toolSeen && !t5.ended.IsZero() {
		f.cancelToEnd, f.ended = t5.ended.Sub(interruptAt), !t5.closed || t5.ended.After(interruptAt)
	}
	mu.Unlock()
	p.finish()
	f.lingering = c.lingering("T5")
	if toolSeen {
		// 0-turn session/load: the session must still be readable.
		_, lerr := c.rpc("G6l", []string{"--sandbox", "workspace", "agent", "--no-leader", "stdio"}, []map[string]any{
			{"method": "initialize", "params": map[string]any{"protocolVersion": 1, "clientCapabilities": map[string]any{}}},
			{"method": "session/load", "params": map[string]any{"sessionId": ev.SessionID, "cwd": c.project, "mcpServers": []any{}}}})
		if lerr != nil {
			f.loadErr = lerr.Error()
		}
		if l := grokEvidenceOf(readGrokFrames(filepath.Join(c.rawDir, "G6l.frames"))); l.PromptCount != 0 {
			c.t.Fatal("the G6 load check sent a session/prompt")
		}
	}
	c.record(gradeG6(ev, f))
	return err
}

// lingering reports whether the recorded peer pid is still alive a moment
// after the turn ended, and kills it so the test never leaks one.
func (c *grokCanary) lingering(label string) bool {
	raw, err := os.ReadFile(filepath.Join(c.rawDir, label+".pid"))
	if err != nil {
		return false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || pid <= 1 {
		return false
	}
	alive := func() bool { return syscall.Kill(pid, 0) == nil }
	for i := 0; i < 20 && alive(); i++ {
		time.Sleep(100 * time.Millisecond)
	}
	if alive() {
		_ = syscall.Kill(pid, syscall.SIGKILL)
		return true
	}
	return false
}

// runTurns runs G1-G6 in order and stops at the first infrastructure error.
func (c *grokCanary) runTurns() error {
	for _, step := range []func() error{c.runG1G2, c.runG3, c.runG4G5, c.runG6} {
		if err := step(); err != nil {
			return err
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// The live test and its gate

type grokGate struct {
	bin, runDir, model, stage string
}

// grokLiveGate applies the opt-in and approval gates. skip != "" means SKIP;
// a non-nil error means refuse (INCONCLUSIVE, 0 turns).
func grokLiveGate(getenv func(string) string, realHome string) (g grokGate, skip string, err error) {
	if getenv("COMMANDEM_LIVE_GROK") != "1" {
		return g, "live Grok canary requires explicit opt-in (COMMANDEM_LIVE_GROK=1)", nil
	}
	if getenv("COMMANDEM_LIVE_GROK_APPROVED_PREREG") != grokPrereg {
		return g, "", errors.New("INCONCLUSIVE (0 turns): owner approval must name the preregistration hash")
	}
	if getenv("COMMANDEM_LIVE_GROK_APPROVED_AMENDMENT") != grokAmendment1 {
		return g, "", errors.New("INCONCLUSIVE (0 turns): owner approval must name amendment 1 (COMMANDEM_LIVE_GROK_APPROVED_AMENDMENT)")
	}
	g.runDir = getenv("COMMANDEM_LIVE_GROK_RUN_DIR")
	ri, serr := os.Lstat(g.runDir)
	if !filepath.IsAbs(g.runDir) || serr != nil || !ri.IsDir() || ri.Mode().Perm()&0077 != 0 {
		return g, "", errors.New("INCONCLUSIVE (0 turns): a private (0700) COMMANDEM_LIVE_GROK_RUN_DIR is required")
	}
	g.bin = getenv("COMMANDEM_LIVE_GROK_BIN")
	if info, serr := os.Stat(g.bin); g.bin == "" || serr != nil || info.Mode()&0111 == 0 {
		return g, "", errors.New("INCONCLUSIVE (0 turns): grok binary not found; set COMMANDEM_LIVE_GROK_BIN to an absolute path")
	}
	g.stage = getenv("COMMANDEM_LIVE_GROK_STAGE")
	if g.stage == "" {
		g.stage = "run"
	}
	if g.stage != "g0" && g.stage != "run" {
		return g, "", errors.New("INCONCLUSIVE (0 turns): COMMANDEM_LIVE_GROK_STAGE must be g0 or run")
	}
	g.model = getenv("COMMANDEM_LIVE_GROK_MODEL")
	if g.stage == "run" && !grokModelPin.MatchString(g.model) {
		return g, "", errors.New("INCONCLUSIVE (0 turns): COMMANDEM_LIVE_GROK_MODEL must name the cheapest id from `grok models` (run the g0 stage first)")
	}
	if g.stage == "g0" && g.model == "" {
		g.model = "g0-no-model"
	}
	if realHome == "" {
		return g, "", errors.New("INCONCLUSIVE (0 turns): cannot locate the real home to guard ~/.grok")
	}
	return g, "", nil
}

var grokModelPin = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,127}$`)

func TestLiveGrok(t *testing.T) {
	hh, _ := os.UserHomeDir()
	g, skip, err := grokLiveGate(os.Getenv, hh)
	if skip != "" {
		t.Skip(skip)
	}
	if err != nil {
		t.Fatal(err)
	}
	budget := filepath.Join(hh, ".commandem-canary", "grok", grokPrereg)
	c := newGrokCanary(t, grokCfg{realGrok: g.bin, runDir: g.runDir, budgetDir: budget, model: g.model, realHome: filepath.Join(hh, ".grok")})
	t.Logf("PIN model=%s bin=%s ledger=%s stage=%s", g.model, g.bin, budget, g.stage)
	runErr := error(nil)
	if g0 := c.runG0(); g0.Verdict != "PASS" {
		runErr = fmt.Errorf("G0 %s: %s; running nothing after it", g0.Verdict, g0.Reason)
	} else if g.stage == "run" {
		runErr = c.runTurns()
	}
	c.record(c.runG7())
	c.record(c.runG8())
	c.record(c.guard.check())
	if runErr != nil {
		t.Errorf("stopped: %v", runErr)
	}
	for _, v := range c.verdicts {
		if v.Verdict == "FAIL" {
			t.Errorf("%s FAIL: %s", v.ID, v.Reason)
		}
	}
}

// ---------------------------------------------------------------------------
// G7 (0 live turns, fake peer) and G8 (0 turns)

// grokG7Cases are the four forced failures. The wording is fake: real 1.0.77
// limit text is unobserved, so G7 grades the plumbing only.
var grokG7Cases = []string{"g7-limit", "g7-signin", "g7-generic", "g7-killed"}

// runGrokG7 drives each forced failure through the real `commandem chat` and
// reads the chat error event's error_class. It uses a private fake peer and no
// ledger turn, so it spends nothing even inside the live run.
func runGrokG7(t *testing.T, model string) (classes [4]string) {
	t.Helper()
	run := t.TempDir()
	budget := filepath.Join(os.TempDir(), "grok-g7-"+grokRandom())
	t.Cleanup(func() { _ = os.RemoveAll(budget) })
	c := newGrokCanary(t, grokCfg{realGrok: grokFakeBinary(t, run, grokG7Cases[0]), runDir: run, budgetDir: budget, model: model,
		realHome: filepath.Join(run, "no-real-grok-home"), turnTimeout: 30 * time.Second})
	for i, scenario := range grokG7Cases {
		c.cfg.realGrok = grokFakeBinary(t, run, scenario)
		p, err := c.startProc("G7-"+strconv.Itoa(i), "default", "")
		if err != nil {
			t.Fatal(err)
		}
		turn := p.prompt("Reply with the word ready.", nil, nil)
		classes[i] = turn.errClass
		p.finish()
	}
	return classes
}

func (c *grokCanary) runG7() grokVerdict {
	k := runGrokG7(c.t, c.cfg.model)
	return gradeG7(k[0], k[1], k[2], k[3])
}

// gradeG8: the signed-in profile reads a value; the signed-out control reads
// unknown, never 0%.
func gradeG8(signedIn, signedOut usagefleet.GrokUsage) grokVerdict {
	if signedOut.UsedPct != nil {
		return gFail("G8", fmt.Sprintf("control failed: the signed-out profile read %v%%, not unknown", *signedOut.UsedPct))
	}
	if signedOut.Reason == "" {
		return gFail("G8", "control failed: the signed-out profile is unknown but states no reason")
	}
	if signedIn.UsedPct == nil {
		return gInc("G8", "no value readable for the signed-in profile: "+signedIn.Reason)
	}
	return gPass("G8", fmt.Sprintf("signed-in profile reads %v%%; signed-out control reads unknown (%s)", *signedIn.UsedPct, signedOut.Reason))
}

func (c *grokCanary) runG8() grokVerdict {
	read := func(home string) usagefleet.GrokUsage {
		env, _ := grokbin.EnvAt(c.cfg.realGrok, home)
		return usagefleet.ReadGrokUsage(c.t.Context(), usagefleet.GrokUsageInput{Home: home, Command: c.cfg.usageCmd, Env: env})
	}
	empty := filepath.Join(c.cfg.runDir, "signed-out-grok-home")
	_ = os.MkdirAll(empty, 0700)
	return gradeG8(read(c.grokHome), read(empty))
}

// grokCoordinationArgv is the live Grok spawn argv: the named coordination
// profile with the eight coordination stores as writable roots, in the order of
// grokCoordinationStores (internal/agents/grokacp.go), then the workbench pool
// root <home>/Code/worktrees (added by 759e64493 and 32162c5f0). Indexes 11
// (slots) and 19 (pool) follow HOME and the build-slot dir, so the grader
// accepts any canonical path of that shape there.
func grokCoordinationArgv(support, model string) []string {
	argv := []string{"--sandbox", "commandem-workspace"}
	for _, name := range []string{"announce", "announce_acks", "announce_named", "squadrons", "slots", "workbench-reservations", "workbenches", "roadmap_locks"} {
		argv = append(argv, "--add-dir", filepath.Join(support, name))
	}
	argv = append(argv, "--add-dir", filepath.Join(filepath.Dir(support), "Code", "worktrees"))
	return append(argv, "agent", "--no-leader", "--model", model, "stdio")
}
