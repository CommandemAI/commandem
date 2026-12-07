package agents

import (
	"bufio"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/support"
)

// journalRows polls policy_audit.jsonl until at least want rows carry the
// agent=antigravity journal stamp (the row is written after the decision is
// sent, so it lands a moment after the reply).
func journalRows(t *testing.T, want int) []map[string]any {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		var rows []map[string]any
		if f, err := os.Open(support.Path("policy_audit.jsonl")); err == nil {
			sc := bufio.NewScanner(f)
			sc.Buffer(make([]byte, 0, 1<<20), 1<<20)
			for sc.Scan() {
				var m map[string]any
				if json.Unmarshal(sc.Bytes(), &m) == nil && m["agent"] == "antigravity" && m["stage"] != approvalStagePresented {
					rows = append(rows, m)
				}
			}
			f.Close()
		}
		if len(rows) >= want || time.Now().After(deadline) {
			return rows
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestAntigravityJournalUncertainShellInFullIsAllowedAndDisclosed(t *testing.T) {
	g, _, ev := newTestAntigravityGate(t, "bypassPermissions")
	conn := dialAntigravityHook(t, g, `{"tool_name":"Bash","tool_input":{"command":"echo 'unterminated"},"tool_use_id":"tu-unc"}`)
	defer conn.Close()
	if d := readAntigravityDecision(t, conn); d.Decision != "allow" {
		t.Fatalf("decision = %q, want allow without a card", d.Decision)
	}
	select {
	case e := <-ev:
		if e.Event == "confirm" {
			t.Fatalf("unexpected card: %+v", e)
		}
	default:
	}
	rows := journalRows(t, 1)
	if len(rows) != 1 {
		t.Fatalf("want exactly one journal row, got %d: %v", len(rows), rows)
	}
	r := rows[0]
	if r["cause"] != CauseUnclassifiableShell || r["prompted"] != false || r["mode"] != "bypassPermissions" ||
		r["resolution"] != ResolutionAuto || r["decision"] != "allow" || r["v"] != float64(2) {
		t.Fatalf("row = %v", r)
	}
}

// Control: allowed-because-unclassifiable never bypasses the protected paths
// (security review grok1, 2026-12-06). Each must reach a card, not an allow.
func TestAntigravityFullNeverAllowsProtectedReachByUncertainty(t *testing.T) {
	for name, command := range map[string]string{
		"cd-glob-rm":       "cd .agents && rm -rf ./*",
		"rm-glob":          "rm -rf .agents/*",
		"cd-glob-redirect": "cd .agents && echo x > hooks.jso?",
		"uncertain-hooks":  "ls | tee hooks.json",
		"uncertain-glob":   "ls | xargs rm -rf ./*",
		"uncertain-var":    "ls | xargs rm -rf $TARGET",
	} {
		t.Run(name, func(t *testing.T) {
			g, decisions, ev := newTestAntigravityGate(t, "bypassPermissions")
			payload, _ := json.Marshal(map[string]any{"tool_name": "Bash", "tool_input": map[string]string{"command": command}, "tool_use_id": "tu-prot"})
			conn := dialAntigravityHook(t, g, string(payload))
			defer conn.Close()
			// Stopped means a card, or an outright deny; never an allow.
			decided := make(chan string, 1)
			go func() { decided <- readAntigravityDecision(t, conn).Decision }()
			select {
			case e := <-ev:
				if e.Event == "confirm" {
					// Settle the held call so the reader goroutine ends before teardown.
					decisions <- decisionLine{ConfirmID: e.ConfirmID, Decision: "deny", Source: "chat"}
					<-decided
					return
				}
				if d := <-decided; d != "deny" {
					t.Fatalf("%q decision = %q", command, d)
				}
			case d := <-decided:
				if d != "deny" {
					t.Fatalf("%q was allowed in Full auto", command)
				}
			case <-time.After(3 * time.Second):
				t.Fatalf("%q was not stopped for the owner", command)
			}
		})
	}
}

// Control: outside Full the same command still reaches the owner.
func TestAntigravityUncertainShellOutsideFullStillPrompts(t *testing.T) {
	g, decisions, ev := newTestAntigravityGate(t, "default")
	conn := dialAntigravityHook(t, g, `{"tool_name":"Bash","tool_input":{"command":"$(echo ls)"},"tool_use_id":"tu-unc2"}`)
	defer conn.Close()
	select {
	case e := <-ev:
		if e.Event != "confirm" {
			t.Fatalf("want a confirm card, got %+v", e)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no card for an unclassifiable shell command outside Full")
	}
	decisions <- decisionLine{ConfirmID: "tu-unc2", Decision: "deny", Source: "chat"}
	if d := readAntigravityDecision(t, conn); d.Decision != "deny" {
		t.Fatalf("decision = %q", d.Decision)
	}
}

func TestAntigravityJournalReadOnlyToolAllowIsRecorded(t *testing.T) {
	g, _, _ := newTestAntigravityGate(t, "default")
	conn := dialAntigravityHook(t, g, `{"tool_name":"Read","tool_input":{"file_path":"README.md"},"tool_use_id":"tu-ro"}`)
	defer conn.Close()
	if d := readAntigravityDecision(t, conn); d.Decision != "allow" {
		t.Fatalf("decision = %q", d.Decision)
	}
	rows := journalRows(t, 1)
	if len(rows) != 1 || rows[0]["cause"] != CauseReadOnlyTool || rows[0]["prompted"] != false || rows[0]["resolution"] != ResolutionAuto {
		t.Fatalf("rows = %v", rows)
	}
}

func TestAntigravityJournalEveryBranchWritesOneRow(t *testing.T) {
	cases := []struct {
		name, mode, payload, cause, decision string
	}{
		{"malformed", "default", `{"nope":1}`, CauseMalformedRequest, "deny"},
		{"hook-config", "default", `{"tool_name":"Write","tool_input":{"file_path":".agents/hooks.json"},"tool_use_id":"x"}`, CauseGateControl, "deny"},
		{"plan-deny", "plan", `{"tool_name":"Write","tool_input":{"file_path":"a.txt"},"tool_use_id":"x"}`, CauseModePlan, "deny"},
		{"plan-allow", "plan", `{"tool_name":"Bash","tool_input":{"command":"git status"},"tool_use_id":"x"}`, CauseModePlan, "allow"},
		{"floor", "bypassPermissions", `{"tool_name":"Bash","tool_input":{"command":"ssh host ls"},"tool_use_id":"x"}`, CauseHardFloor, "deny"},
		{"full-auto", "bypassPermissions", `{"tool_name":"Bash","tool_input":{"command":"echo hi"},"tool_use_id":"x"}`, CauseModeFull, "allow"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			g, _, _ := newTestAntigravityGate(t, c.mode)
			conn := dialAntigravityHook(t, g, c.payload)
			defer conn.Close()
			if d := readAntigravityDecision(t, conn); d.Decision != c.decision {
				t.Fatalf("decision = %q, want %q", d.Decision, c.decision)
			}
			rows := journalRows(t, 1)
			if len(rows) != 1 || rows[0]["cause"] != c.cause || rows[0]["prompted"] != false {
				t.Fatalf("rows = %v", rows)
			}
		})
	}
}

func TestAntigravityJournalRedactsAndCapsPreview(t *testing.T) {
	g, _, _ := newTestAntigravityGate(t, "bypassPermissions")
	token := "ghp" + "_" + strings.Repeat("a1B2c3", 6) // assembled so the repo secret scan sees no literal
	cmd := "echo " + token + " " + strings.Repeat("x", 800)
	b, _ := json.Marshal(map[string]any{"tool_name": "Bash", "tool_input": map[string]any{"command": cmd}, "tool_use_id": "tu-sec"})
	conn := dialAntigravityHook(t, g, string(b))
	defer conn.Close()
	readAntigravityDecision(t, conn)
	rows := journalRows(t, 1)
	if len(rows) != 1 {
		t.Fatalf("rows = %v", rows)
	}
	raw, _ := os.ReadFile(support.Path("policy_audit.jsonl"))
	if strings.Contains(string(raw), token) {
		t.Fatal("a planted token survived into policy_audit.jsonl")
	}
	pv, _ := rows[0]["preview"].(string)
	if n := len([]rune(pv)); n == 0 || n > 512 || rows[0]["preview_cut"] != true {
		t.Fatalf("preview runes=%d cut=%v", n, rows[0]["preview_cut"])
	}
}

func TestAntigravityJournalIncognitoKeepsOnlyHash(t *testing.T) {
	g, _, _ := newTestAntigravityGate(t, "bypassPermissions")
	g.incognito = true
	conn := dialAntigravityHook(t, g, `{"tool_name":"Bash","tool_input":{"command":"echo secret-plan"},"tool_use_id":"tu-inc"}`)
	defer conn.Close()
	readAntigravityDecision(t, conn)
	rows := journalRows(t, 1)
	if len(rows) != 1 || rows[0]["preview"] != nil || rows[0]["args_hash"] == nil || rows[0]["incognito"] != true {
		t.Fatalf("rows = %v", rows)
	}
}

func TestApprovalVocabularyNoDuplicates(t *testing.T) {
	for name, list := range map[string][]string{"causes": AllApprovalCauses(), "resolutions": AllApprovalResolutions()} {
		seen := map[string]bool{}
		for _, v := range list {
			if seen[v] {
				t.Fatalf("%s: duplicate %q", name, v)
			}
			seen[v] = true
		}
	}
}
