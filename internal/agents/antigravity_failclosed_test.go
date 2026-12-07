package agents

// Fail-closed gate controls for the agy 1.5.1 findings (live test
// 2026-11-05): file tools the old name-list matcher never named wrote with no
// card; unknown / state-changing tools must ask; denials must be visible; a
// project registered through a symlink must not be refused as a mismatch.

import (
	"bufio"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fcResult struct {
	reply    permDecision
	events   []ChatEvent
	confirms []ChatEvent
}

func (r fcResult) notices() []ChatEvent {
	var out []ChatEvent
	for _, e := range r.events {
		if e.Event == "notice" {
			out = append(out, e)
		}
	}
	return out
}

// fcCall sends forward to the gate and returns its reply plus every event
// emitted by the time the reply arrived. answer, when set, is prequeued for
// the exact correlation ID (the gate must still emit the card and consume it).
func fcCall(t *testing.T, gate *antigravityApprovalGate, decisions chan decisionLine, events chan ChatEvent, forward []byte, id, answer string) fcResult {
	t.Helper()
	if answer != "" {
		decisions <- decisionLine{ConfirmID: id, Decision: answer, Reason: "fc-explicit"}
	}
	c, err := net.DialTimeout("unix", gate.sock, time.Second)
	if err != nil {
		if ne, ok := err.(net.Error); ok && ne.Timeout() {
			t.Fatalf("antigravity gate dial exceeded the 1s deadline: %v", err)
		}
		t.Fatal(err)
	}
	defer c.Close()
	const replyDeadline = 3 * time.Second
	_ = c.SetDeadline(time.Now().Add(replyDeadline))
	if _, err := c.Write(append(append([]byte(nil), forward...), '\n')); err != nil {
		if ne, ok := err.(net.Error); ok && ne.Timeout() {
			t.Fatalf("antigravity gate write exceeded the %s socket deadline: %v", replyDeadline, err)
		}
		t.Fatal(err)
	}
	br := bufio.NewReader(c)
	line, err := br.ReadBytes('\n')
	if err != nil {
		if ne, ok := err.(net.Error); ok && ne.Timeout() {
			t.Fatalf("antigravity gate reply exceeded the %s socket deadline: %v", replyDeadline, err)
		}
		t.Fatal(err)
	}
	// The gate writes its reply BEFORE it appends the approval journal row
	// (best effort, after the decision), and closes the connection only when
	// the handler returns. Drain to EOF so the handler has finished writing
	// under COMMANDEM_HOME before the test returns; otherwise the late
	// append races t.TempDir's RemoveAll ("directory not empty") under load.
	// The deadline above bounds the wait.
	if _, err := io.Copy(io.Discard, br); err != nil {
		if ne, ok := err.(net.Error); ok && ne.Timeout() {
			t.Fatalf("antigravity gate handler exceeded the 3s socket deadline after its reply: %v", err)
		}
		t.Fatalf("gate did not finish after its reply: %v", err)
	}
	var res fcResult
	if err := json.Unmarshal(line, &res.reply); err != nil {
		t.Fatal(err)
	}
	for {
		select {
		case e := <-events:
			res.events = append(res.events, e)
			if e.Event == "confirm" {
				res.confirms = append(res.confirms, e)
			}
		default:
			return res
		}
	}
}

func fcRun(t *testing.T, mode, tool string, args any, answer string) fcResult {
	t.Helper()
	gate, decisions, events := targetDraftGate(t, mode)
	forward, req := targetDraftForward(t, gate, tool, args)
	return fcCall(t, gate, decisions, events, forward, req.ToolUseID, answer)
}

// A7 from the live test: default mode, agy 1.5.1's real write_file. Before the
// fix the matcher never sent this to the gate; the gate itself must show a card
// and honour a deny.
func TestAntigravityWriteFileGetsCardAndDenyBlocks(t *testing.T) {
	r := fcRun(t, "default", "write_file", map[string]any{"Path": "new.txt"}, "deny")
	if len(r.confirms) != 1 || r.confirms[0].Tool != "Write" {
		t.Fatalf("want one Write card, got %+v", r.confirms)
	}
	if r.reply.Decision != "deny" {
		t.Fatalf("deny not honoured: %+v", r.reply)
	}
}

func TestAntigravityWriteFileAndEditFileAllowOnHumanAllow(t *testing.T) {
	for _, tool := range []string{"write_file", "edit_file"} {
		r := fcRun(t, "default", tool, map[string]any{"Path": "x.txt"}, "allow")
		if len(r.confirms) != 1 || r.reply.Decision != "allow" {
			t.Errorf("%s: confirms=%d reply=%+v", tool, len(r.confirms), r.reply)
		}
	}
}

func TestAntigravityUnknownAndStateChangingToolsAsk(t *testing.T) {
	cases := map[string]string{
		"schedule": "State-changing", "manage_task": "State-changing", "send_message": "State-changing",
		"invoke_subagent": "State-changing", "define_subagent": "State-changing", "manage_subagents": "State-changing",
		"brand_new_tool_2027": "Unrecognised", "browser_click": "Unrecognised", "search_web": "Unrecognised",
	}
	for _, mode := range []string{"default", "acceptEdits"} {
		for tool, label := range cases {
			r := fcRun(t, mode, tool, map[string]any{"x": "y"}, "deny")
			if len(r.confirms) != 1 {
				t.Errorf("%s/%s: confirms=%d, want 1", mode, tool, len(r.confirms))
				continue
			}
			if !strings.Contains(r.confirms[0].ToolInput, label) || !strings.Contains(r.confirms[0].ToolInput, tool) {
				t.Errorf("%s/%s: card not labelled %q: %q", mode, tool, label, r.confirms[0].ToolInput)
			}
			if r.confirms[0].Pattern != "" {
				t.Errorf("%s/%s: reusable pattern offered: %q", mode, tool, r.confirms[0].Pattern)
			}
			if r.reply.Decision != "deny" {
				t.Errorf("%s/%s: reply %+v", mode, tool, r.reply)
			}
		}
	}
}

// Recurrence guard at the gate: a tool NOT on the read-only allowlist must
// never be allowed without a card, whatever its name.
func TestAntigravityGateNeverAutoAllowsNonAllowlistedTool(t *testing.T) {
	for _, tool := range []string{"manage_task", "schedule", "send_message", "invoke_subagent", "define_subagent",
		"manage_subagents", "write_file", "edit_file", "zzz_renamed_writer", "Read", "read_file_and_write"} {
		r := fcRun(t, "default", tool, map[string]any{"Path": "p"}, "deny")
		if len(r.confirms) == 0 || r.reply.Decision != "deny" {
			t.Errorf("%s: auto-resolved without a card: confirms=%d reply=%+v", tool, len(r.confirms), r.reply)
		}
	}
}

func TestAntigravityReadOnlyAllowlistPassesWithoutCard(t *testing.T) {
	for _, tool := range []string{"read_file", "view_file", "list_dir", "grep_search", "find_by_name", "ask_question"} {
		r := fcRun(t, "default", tool, map[string]any{"Path": "README.md"}, "")
		if r.reply.Decision != "allow" || len(r.confirms) != 0 {
			t.Errorf("%s: reply=%+v confirms=%d", tool, r.reply, len(r.confirms))
		}
	}
}

// Full access keeps its documented non-floor bypass for unknown tools.
func TestAntigravityFullAccessUnknownToolPostureUnchanged(t *testing.T) {
	r := fcRun(t, "bypassPermissions", "brand_new_tool_2027", map[string]any{}, "")
	if r.reply.Decision != "allow" || len(r.confirms) != 0 {
		t.Fatalf("Full access changed: %+v", r.reply)
	}
}

// The floor still wins over any later rule, and now says so in chat.
func TestAntigravityFloorDenyEmitsNotice(t *testing.T) {
	r := fcRun(t, "bypassPermissions", "run_command", map[string]any{"CommandLine": "ssh host true"}, "")
	if r.reply.Decision != "deny" || len(r.confirms) != 0 {
		t.Fatalf("floor not denied: %+v", r.reply)
	}
	n := r.notices()
	if len(n) != 1 || !strings.Contains(n[0].Text, "hard-guardrail") || !strings.Contains(n[0].Text, "Bash") {
		t.Fatalf("want one denial notice naming the reason, got %+v", n)
	}
}

func TestAntigravityWorkspaceMismatchDenyEmitsNotice(t *testing.T) {
	gate, decisions, events := targetDraftGate(t, "default")
	native, _ := json.Marshal(map[string]any{
		"toolCall":       map[string]any{"name": "run_command", "args": map[string]any{"CommandLine": "echo hi"}},
		"conversationId": "c", "stepIdx": 1, "workspacePaths": []string{t.TempDir()},
	})
	forward, _ := BuildAntigravityHookForward(native)
	r := fcCall(t, gate, decisions, events, forward, "", "")
	n := r.notices()
	if r.reply.Decision != "deny" || len(n) != 1 || !strings.Contains(n[0].Text, "workspace mismatch") {
		t.Fatalf("reply=%+v notices=%+v", r.reply, n)
	}
}

func TestAntigravityDenyNoticeIsBoundedAndRedacted(t *testing.T) {
	var got []ChatEvent
	g := &antigravityApprovalGate{emit: func(e ChatEvent) { got = append(got, e) }}
	secret := "ghp_" + "1234567890abcdefghijklmnopqrstuvwxyz" // assembled so the secret scan does not flag the fixture
	g.notifyDenied("Bash", "bad "+secret+" "+strings.Repeat("x", 5000))
	if len(got) != 1 {
		t.Fatalf("got %d events", len(got))
	}
	if strings.Contains(got[0].Text, secret) {
		t.Errorf("secret leaked into notice: %q", got[0].Text)
	}
	if len([]rune(got[0].Text)) > antigravityDenyNoticeMax+120 {
		t.Errorf("notice not bounded: %d runes", len([]rune(got[0].Text)))
	}
}

func fcSymlinkedWorkspace(t *testing.T) (real, link string) {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	real = filepath.Join(base, "real")
	if err := os.MkdirAll(real, 0o755); err != nil {
		t.Fatal(err)
	}
	link = filepath.Join(base, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	return real, link
}

// Finding 1: project registered through a symlink, agy reports the real path.
func TestAntigravityWorkspaceMatchesThroughSymlinks(t *testing.T) {
	real, link := fcSymlinkedWorkspace(t)
	if !antigravityWorkspaceMatches(real, link) || !antigravityWorkspaceMatches(link, real) {
		t.Fatal("real path vs symlink-registered path must match")
	}
	// A path that does not exist yet resolves through its nearest parent.
	if !antigravityWorkspaceMatches(filepath.Join(real, "new", "deeper"), link) {
		t.Fatal("not-yet-existing child under the real path must match the symlinked workspace")
	}
	if !antigravityWorkspaceMatches(real, filepath.Join(link, "sub", "nope")) {
		t.Fatal("not-yet-existing child under the symlinked workspace must match the real path")
	}
}

// Containment is not weakened: a symlink inside the workspace that points out
// of it, and plain unrelated paths, still fail.
func TestAntigravityWorkspaceSymlinkEscapeStillFails(t *testing.T) {
	real, _ := fcSymlinkedWorkspace(t)
	outside, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	escape := filepath.Join(real, "escape")
	if err := os.Symlink(outside, escape); err != nil {
		t.Fatal(err)
	}
	if antigravityWorkspaceMatches(escape, real) {
		t.Fatal("a symlink pointing out of the workspace matched it")
	}
	if antigravityWorkspaceMatches(filepath.Join(escape, "file"), real) {
		t.Fatal("a not-yet-existing path beyond an escaping symlink matched the workspace")
	}
	if antigravityWorkspaceMatches(outside, real) {
		t.Fatal("unrelated directory matched")
	}
}

// End to end through the socket: the gate is rooted at the symlink, agy reports
// the real path.
func TestAntigravityGateAcceptsRealPathForSymlinkRegisteredProject(t *testing.T) {
	real, link := fcSymlinkedWorkspace(t)
	gate, decisions, events := targetDraftGate(t, "default")
	gate.workingDir = link
	native, _ := json.Marshal(map[string]any{
		"toolCall":       map[string]any{"name": "run_command", "args": map[string]any{"CommandLine": "echo hi"}},
		"conversationId": "c", "stepIdx": 2, "workspacePaths": []string{real},
	})
	forward, _ := BuildAntigravityHookForward(native)
	r := fcCall(t, gate, decisions, events, forward, "agy-c-2", "allow")
	if r.reply.Decision != "allow" || len(r.confirms) != 1 {
		t.Fatalf("symlink-registered project refused: reply=%+v confirms=%d", r.reply, len(r.confirms))
	}
}
