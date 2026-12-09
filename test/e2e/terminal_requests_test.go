package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// startDetached runs the binary so its parent is launchd, not this test. The
// verb walks its own ancestry, and a test run from inside a chat or an
// unattended agent lane would otherwise inherit that lane's chat proxy or
// runner and decide differently from CI.
func (c *cli) startDetached(extra []string, args ...string) func() (string, string, int) {
	c.t.Helper()
	dir := c.t.TempDir()
	script := `( "$@" >"$D/out" 2>"$D/err" </dev/null; echo $? >"$D/code.tmp"; mv "$D/code.tmp" "$D/code" ) &`
	cmd := exec.Command("/bin/sh", append([]string{"-c", script, "sh", binPath}, args...)...)
	cmd.Env = append(append(baseEnv(c.home), extra...), "D="+dir)
	if err := cmd.Run(); err != nil {
		c.t.Fatal(err)
	}
	return func() (string, string, int) {
		c.t.Helper()
		deadline := time.Now().Add(60 * time.Second)
		for time.Now().Before(deadline) {
			if raw, err := os.ReadFile(filepath.Join(dir, "code")); err == nil {
				out, _ := os.ReadFile(filepath.Join(dir, "out"))
				errb, _ := os.ReadFile(filepath.Join(dir, "err"))
				code := 0
				for _, ch := range strings.TrimSpace(string(raw)) {
					code = code*10 + int(ch-'0')
				}
				return string(out), string(errb), code
			}
			time.Sleep(50 * time.Millisecond)
		}
		c.t.Fatalf("detached %v never finished", args)
		return "", "", 0
	}
}

func (c *cli) runDetached(extra []string, args ...string) (string, string, int) {
	c.t.Helper()
	return c.startDetached(extra, args...)()
}

func requestFiles(c *cli) []string {
	ents, _ := os.ReadDir(supportPath(c.home, "terminal-requests"))
	var out []string
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), "tr-") && strings.HasSuffix(e.Name(), ".json") && !strings.HasSuffix(e.Name(), ".outcome.json") {
			out = append(out, filepath.Join(supportPath(c.home, "terminal-requests"), e.Name()))
		}
	}
	return out
}

func TestTerminalRunDryRunJSONShape(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("app")
	out, errOut, code := c.runDetached(nil, "terminal", "run", "app", "--label", "dev server", "--dry-run", "--json", "--", "npm", "run", "dev")
	if code != 0 {
		t.Fatalf("code=%d err=%q out=%q", code, errOut, out)
	}
	var got struct {
		Request map[string]any `json:"terminal_request"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("not one JSON object: %v\n%s", err, out)
	}
	if got.Request["outcome"] != "pending" || got.Request["dry_run"] != true || got.Request["id"] != "" {
		t.Fatalf("shape: %v", got.Request)
	}
	for _, k := range []string{"id", "outcome", "tab", "reason"} {
		if _, ok := got.Request[k]; !ok {
			t.Fatalf("missing key %q: %v", k, got.Request)
		}
	}
	if n := len(requestFiles(c)); n != 0 {
		t.Fatalf("dry run staged %d request(s)", n)
	}
	if _, err := os.Stat(supportPath(c.home, "terminal-requests")); !os.IsNotExist(err) {
		t.Fatalf("dry run created the request directory: %v", err)
	}
}

func TestTerminalRunRefusedUnderAgentRunAndPlugin(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("app")
	for env, reason := range map[string]string{"COMMANDEM_AGENT_RUN=1": "unattended", "COMMANDEM_PLUGIN=1": "plugin"} {
		for _, action := range []string{"run", "type"} {
			args := []string{"terminal", action, "app", "--json", "--no-wait"}
			if action == "run" {
				args = append(args, "--label", "x")
			} else {
				args = append(args, "--tab", strings.Repeat("a", 24))
			}
			out, errOut, code := c.runDetached([]string{env}, append(args, "--", "echo SECRETWORD")...)
			if code != 1 || out != "" || !strings.Contains(errOut, "commandem: terminal request refused ("+reason+")") {
				t.Fatalf("%s %s: code=%d out=%q err=%q", env, action, code, out, errOut)
			}
		}
	}
	if n := len(requestFiles(c)); n != 0 {
		t.Fatalf("refused runs staged %d request(s)", n)
	}
	// The receipt names the reason and never the command.
	raw, err := os.ReadFile(supportPath(c.home, "terminal-access.jsonl"))
	if err != nil || !strings.Contains(string(raw), `"reason":"unattended"`) || strings.Contains(string(raw), "SECRETWORD") {
		t.Fatalf("receipt err=%v body=%s", err, raw)
	}
}

func TestTerminalRunPolicyDenyAndContentRefusals(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("app")
	for text, reason := range map[string]string{
		"git push origin main": "policy_deny",
		"ls\nrm -rf x":         "multiline",
		"ls \x1b[2J":           "control_chars",
	} {
		out, errOut, code := c.runDetached(nil, "terminal", "run", "app", "--label", "x", "--no-wait", "--", text)
		if code != 1 || out != "" || !strings.Contains(errOut, "("+reason+")") {
			t.Fatalf("%q: code=%d out=%q err=%q", text, code, out, errOut)
		}
	}
}

func TestTerminalRunStagesCheckAndWaitsForOutcome(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("app")
	wait := c.startDetached(nil, "terminal", "run", "app", "--label", "dev server", "--wait", "40s", "--json", "--", "npm run dev")
	var file string
	for i := 0; i < 400 && file == ""; i++ {
		if fs := requestFiles(c); len(fs) == 1 {
			file = fs[0]
		} else {
			time.Sleep(50 * time.Millisecond)
		}
	}
	if file == "" {
		t.Fatal("no request was staged")
	}
	if st, err := os.Stat(file); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("request file: %v %v", st, err)
	}
	rid := strings.TrimSuffix(filepath.Base(file), ".json")
	// The app's re-check of the staged request.
	out, errOut, code := c.runDetached(nil, "terminal", "check", "app", "--request", rid, "--json")
	if code != 0 {
		t.Fatalf("check: code=%d err=%q", code, errOut)
	}
	var chk struct {
		Check struct {
			Action  string   `json:"action"`
			Reasons []string `json:"reasons"`
			Policy  struct {
				Verdict string `json:"verdict"`
			} `json:"policy"`
			Normalized string `json:"normalized"`
			Eligible   bool   `json:"auto_allow_eligible"`
		} `json:"terminal_check"`
	}
	if err := json.Unmarshal([]byte(out), &chk); err != nil {
		t.Fatalf("check json: %v\n%s", err, out)
	}
	if chk.Check.Action != "run" || chk.Check.Policy.Verdict != "allow" || chk.Check.Normalized != "npm run dev" || chk.Check.Eligible || chk.Check.Reasons == nil {
		t.Fatalf("check = %+v", chk.Check)
	}
	// The owner's app answers with an outcome file.
	body := `{"schema_version":1,"id":"` + rid + `","outcome":"allowed","tab":"` + strings.Repeat("a", 24) + `","decided_at":"` + time.Now().UTC().Format(time.RFC3339) + `","source":"macos_app","reason":"owner_click"}`
	if err := os.WriteFile(filepath.Join(filepath.Dir(file), rid+".outcome.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	out, errOut, code = wait()
	if code != 0 {
		t.Fatalf("wait: code=%d err=%q out=%q", code, errOut, out)
	}
	var res struct {
		Req struct{ ID, Outcome, Tab string } `json:"terminal_request"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil || res.Req.Outcome != "allowed" || res.Req.ID != rid || res.Req.Tab != strings.Repeat("a", 24) {
		t.Fatalf("wait result err=%v %+v\n%s", err, res, out)
	}
	// A decided request is no longer actionable.
	out, _, _ = c.runDetached(nil, "terminal", "check", "app", "--request", rid, "--json")
	if !strings.Contains(out, `"action": "blocked"`) {
		t.Fatalf("decided request still actionable: %s", out)
	}
	// The allow reason reaches the receipt; the command text does not.
	raw, _ := os.ReadFile(supportPath(c.home, "terminal-access.jsonl"))
	if !strings.Contains(string(raw), `"reason":"owner_click"`) || strings.Contains(string(raw), "npm run dev") {
		t.Fatalf("receipt: %s", raw)
	}
}

func TestTerminalRunSecondRequestFromSameLaneIsRateLimited(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("app")
	env := []string{"COMMANDEM_CHAT_ADDRESS=lane-a"}
	if _, errOut, code := c.runDetached(env, "terminal", "run", "app", "--label", "a", "--no-wait", "--", "npm run dev"); code != 0 {
		t.Fatalf("first: %d %q", code, errOut)
	}
	_, errOut, code := c.runDetached(env, "terminal", "run", "app", "--label", "b", "--no-wait", "--", "npm run dev")
	if code != 1 || !strings.Contains(errOut, "(rate_limited)") {
		t.Fatalf("second: %d %q", code, errOut)
	}
	if n := len(requestFiles(c)); n != 1 {
		t.Fatalf("%d staged", n)
	}
}

func TestTerminalCheckAgainstForgedRequestIsBlocked(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("app")
	dir := supportPath(c.home, "terminal-requests")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	rid := "tr-" + strings.Repeat("f", 24)
	now := time.Now().UTC()
	forged := `{"schema_version":1,"id":"` + rid + `","kind":"run","project":"app","working_directory":"/tmp","label":"x","text":"git push --force","enter":false,` +
		`"requester":{"agent":"claude","lane":"l","chat_project":"app","proxy_pid":1,"proxy_lstart":"x","verified":true},"access_mode":"full",` +
		`"policy":{"verdict":"allow"},"created_at":"` + now.Format(time.RFC3339) + `","expires_at":"` + now.Add(time.Minute).Format(time.RFC3339) + `"}`
	if err := os.WriteFile(filepath.Join(dir, rid+".json"), []byte(forged), 0o600); err != nil {
		t.Fatal(err)
	}
	out, errOut, code := c.runDetached(nil, "terminal", "check", "app", "--request", rid, "--json")
	if code != 0 || !strings.Contains(out, `"action": "blocked"`) || !strings.Contains(out, "policy_deny") || !strings.Contains(out, `"auto_allow_eligible": false`) {
		t.Fatalf("forged: code=%d err=%q out=%s", code, errOut, out)
	}
}

func TestTerminalCheckTextActionsAndAgentRunAllowed(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("app")
	cases := []struct{ text, action string }{
		{"go test ./...", "paste"}, // no tab: cannot be at a prompt
		{"env ls", "paste"},        // a wrapper is not a simple command
		{"git push", "blocked"},
		{"ls\npwd", "blocked"}, // no tab to bracket-paste into
		{"$ ls", "paste"},
	}
	for _, tc := range cases {
		// check is pure, so it is allowed inside an unattended run.
		// An agent run must carry its project policy pin (marker "v1"); one
		// without it fails closed (a36975b67c), covered by the control below.
		out, errOut, code := c.runDetached([]string{"COMMANDEM_AGENT_RUN=1", "COMMANDEM_PROJECT_POLICY_PINS=v1"}, "terminal", "check", "app", "--json", "--", tc.text)
		if code != 0 || !strings.Contains(out, `"action": "`+tc.action+`"`) || !strings.HasPrefix(strings.TrimSpace(out), `{`) {
			t.Fatalf("%q: code=%d err=%q out=%s", tc.text, code, errOut, out)
		}
	}
	// Control: the same agent run without the pin must stay blocked, so the
	// pin above is what lets the cases through.
	out, errOut, code := c.runDetached([]string{"COMMANDEM_AGENT_RUN=1"}, "terminal", "check", "app", "--json", "--", "go test ./...")
	if code != 0 || !strings.Contains(out, `"action": "blocked"`) || !strings.Contains(out, "did not receive its project policy pin") {
		t.Fatalf("agent run without a pin was not blocked: code=%d err=%q out=%s", code, errOut, out)
	}
	if n := len(requestFiles(c)); n != 0 {
		t.Fatal("check staged a request")
	}
	if _, errOut, code := c.runDetached(nil, "terminal", "check", "app", "--source", "bogus", "--", "ls"); code != 2 || !strings.Contains(errOut, "--source") {
		t.Fatalf("source: %d %q", code, errOut)
	}
}
