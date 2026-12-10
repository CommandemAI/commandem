//go:build darwin || linux

package e2e

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Hermetic harness for `setup agents`: a private tools dir on PATH holding a
// FAKE npm (which only creates a fake binary, never touches the network or any
// real package), a fake registry/installer server on loopback, and a fake
// claude so the status path never reaches a real vendor. No real software is
// installed and nothing here spends anything.
type setupAgentsFixture struct {
	c     *cli
	tools string
	env   []string
	srv   *httptest.Server
	body  string
}

func newSetupAgentsFixture(t *testing.T) *setupAgentsFixture {
	t.Helper()
	c := newCLI(t)
	tools := filepath.Join(c.home, "tools", "bin")
	if err := os.MkdirAll(tools, 0o755); err != nil {
		t.Fatal(err)
	}
	f := &setupAgentsFixture{c: c, tools: tools}
	// Fake npm: records argv, then plays the part of `npm install --global
	// --prefix P pkg@v` by creating P/bin/copilot.
	writeF(t, filepath.Join(tools, "npm"), `#!/bin/sh
printf '%s\n' "$*" >> "$HOME/npm-argv"
prefix=""
while [ $# -gt 0 ]; do
  if [ "$1" = "--prefix" ]; then prefix="$2"; fi
  shift
done
mkdir -p "$prefix/bin"
printf '#!/bin/sh\necho "copilot 9.9.9"\n' > "$prefix/bin/copilot"
chmod 755 "$prefix/bin/copilot"
`)
	// Fake claude: logs every invocation; answers --version only.
	claude := filepath.Join(c.home, "fake-claude")
	writeF(t, claude, `#!/bin/sh
printf '%s\n' "$*" >> "$HOME/claude-argv"
case "$1" in --version) echo "2.0.0 (Claude Code)"; exit 0;; esac
exit 1
`)
	for _, p := range []string{filepath.Join(tools, "npm"), claude} {
		if err := os.Chmod(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	f.body = "#!/bin/sh\nmkdir -p \"$HOME/.local/bin\"\nprintf '#!/bin/sh\\necho muse\\n' > \"$HOME/.local/bin/muse\"\nchmod 755 \"$HOME/.local/bin/muse\"\nprintf '%s\\n' \"MUSE_NO_MODIFY_PATH=$MUSE_NO_MODIFY_PATH\" >> \"$HOME/script-env\"\n"
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest":
			_, _ = w.Write([]byte(`{"version":"9.9.9","_npmUser":{"name":"github"}}`))
		case "/install.sh":
			_, _ = w.Write([]byte(f.body))
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(f.srv.Close)
	// A private TMPDIR: the installer downloads into a temp folder, and the
	// shared /tmp is not writable inside a lane sandbox.
	private := filepath.Join(c.home, "tmp")
	if err := os.MkdirAll(private, 0o755); err != nil {
		t.Fatal(err)
	}
	f.env = []string{
		"TMPDIR=" + private,
		"PATH=" + tools + ":/usr/bin:/bin",
		"COMMANDEM_HOME=" + filepath.Join(c.home, "support"),
		"COMMANDEM_CLAUDE_BIN=" + claude,
		// Host installs in /opt/homebrew/bin etc. must be invisible to the ACP probe.
		"COMMANDEM_STANDARD_BIN_DIRS=" + filepath.Join(c.home, ".local", "bin"),
		"COMMANDEM_CODEX_BIN=/nonexistent/codex",
		"COMMANDEM_GEMINI_BIN=/nonexistent/gemini",
		"COMMANDEM_GROK_BIN=/nonexistent/grok",
		"COMMANDEM_ANTIGRAVITY_BIN=/nonexistent/agy",
		"COMMANDEM_MUSE_BIN=" + filepath.Join(c.home, ".local", "bin", "muse"),
		"COMMANDEM_AGENT_INSTALL_REGISTRY_URL=" + f.srv.URL + "/latest",
		"COMMANDEM_AGENT_INSTALL_SCRIPT_URL_MUSE=" + f.srv.URL + "/install.sh",
	}
	return f
}

func (f *setupAgentsFixture) run(stdin string, extra []string, args ...string) (string, string, int) {
	f.c.t.Helper()
	env := append(append([]string{}, f.env...), extra...)
	if stdin == "" {
		return f.c.runEnv(env, args...)
	}
	return f.c.runEnvStdin(stdin, env, args...)
}

type setupAgentsJSON struct {
	SchemaVersion int `json:"schema_version"`
	Agents        []struct {
		ID           string `json:"id"`
		Support      string `json:"support"`
		Installed    bool   `json:"installed"`
		Version      string `json:"version"`
		Method       string `json:"install_method"`
		SignIn       string `json:"sign_in_command"`
		VersionState string `json:"version_state"`
	} `json:"agents"`
	Install *struct {
		Agent         string   `json:"agent"`
		Method        string   `json:"method"`
		Version       string   `json:"version"`
		SHA256        string   `json:"sha256"`
		Size          int64    `json:"size_bytes"`
		Command       []string `json:"command"`
		Rollback      []string `json:"rollback"`
		Result        string   `json:"result"`
		FailureDetail string   `json:"failure_detail"`
		Receipt       string   `json:"receipt"`
		PathNote      string   `json:"path_note"`
		SignIn        string   `json:"sign_in_command"`
		Smoke         *struct {
			Installed bool   `json:"installed"`
			Version   string `json:"version"`
		} `json:"smoke_check"`
	} `json:"install"`
}

func parseSetupAgents(t *testing.T, out string) setupAgentsJSON {
	t.Helper()
	var r setupAgentsJSON
	if err := json.Unmarshal([]byte(out), &r); err != nil || r.SchemaVersion != 1 {
		t.Fatalf("bad setup agents JSON: %v\n%s", err, out)
	}
	return r
}

// Proves: status lists every catalog agent with the right support level, a
// fake claude is read for its version through the free probe only, missing
// agents are reported missing, and a status run writes nothing.
func TestSetupAgentsStatus(t *testing.T) {
	f := newSetupAgentsFixture(t)
	out, errOut, code := f.run("", nil, "setup", "agents", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	r := parseSetupAgents(t, out)
	by := map[string]int{}
	for i, a := range r.Agents {
		by[a.ID] = i
	}
	want := map[string]string{"claude": "full", "codex": "full", "gemini": "full", "antigravity": "full", "grok": "full",
		"copilot": "experimental", "opencode": "experimental", "cursor": "experimental", "goose": "open-only", "aider": "open-only", "muse": "experimental"}
	if len(r.Agents) != len(want) {
		t.Fatalf("agent count %d", len(r.Agents))
	}
	for id, level := range want {
		i, ok := by[id]
		if !ok || r.Agents[i].Support != level {
			t.Fatalf("%s support = %v", id, r.Agents)
		}
	}
	if cl := r.Agents[by["claude"]]; !cl.Installed || cl.Version != "2.0.0" || cl.SignIn != "commandem model --agent claude --sign-in" {
		t.Fatalf("claude row: %+v", cl)
	}
	if cp := r.Agents[by["copilot"]]; cp.Installed || cp.VersionState != "missing" {
		t.Fatalf("copilot should be missing: %+v", cp)
	}
	if r.Agents[by["muse"]].Installed {
		t.Fatal("muse should be missing in the hermetic HOME")
	}
	argv, _ := os.ReadFile(filepath.Join(f.c.home, "claude-argv"))
	for _, bad := range []string{" -p", "--print", "login", "chat"} {
		if strings.Contains(" "+string(argv), bad) {
			t.Fatalf("status invoked claude with a non-free command: %q", argv)
		}
	}
	if _, err := os.Stat(filepath.Join(f.c.home, "support", "cli-installs.jsonl")); err == nil {
		t.Fatal("status wrote an install receipt")
	}
	one, _, code := f.run("", nil, "setup", "agents", "--agent", "grok")
	if code != 0 || !strings.Contains(one, "full") || strings.Contains(one, "experimental") || strings.Contains(one, "claude") {
		t.Fatalf("single-agent text status: %q", one)
	}
	if _, _, code := f.run("", nil, "setup", "agents", "--agent", "nope"); code != 2 {
		t.Fatalf("unknown agent exit %d", code)
	}
}

// Proves: without --yes and without an affirmative answer, nothing is
// installed (fake npm never invoked); --json without --yes refuses before any
// lookup; the plan shown names the exact pinned command and source.
func TestSetupAgentsInstallRefusedWithoutConfirm(t *testing.T) {
	f := newSetupAgentsFixture(t)
	npmLog := filepath.Join(f.c.home, "npm-argv")
	_, errOut, code := f.run("", nil, "setup", "agents", "--agent", "copilot", "--install", "--json")
	if code != 2 || !strings.Contains(errOut, "needs --yes") {
		t.Fatalf("json without yes: exit %d %q", code, errOut)
	}
	out, errOut, code := f.run("n\n", nil, "setup", "agents", "--agent", "copilot", "--install")
	if code == 0 || !strings.Contains(errOut, "Cancelled") {
		t.Fatalf("declined install: exit %d %q", code, errOut)
	}
	for _, want := range []string{"@github/copilot@9.9.9", "--global", "--prefix", f.tools[:len(f.tools)-len("/bin")], "publisher"} {
		if !strings.Contains(out, want) && !strings.Contains(strings.ToLower(out), want) {
			t.Fatalf("plan missing %q:\n%s", want, out)
		}
	}
	if _, err := os.Stat(npmLog); err == nil {
		t.Fatal("npm ran without confirmation")
	}
	// EOF on stdin is not consent either.
	if _, _, code := f.run("", nil, "setup", "agents", "--agent", "copilot", "--install"); code == 0 {
		t.Fatal("empty stdin installed")
	}
	if _, err := os.Stat(npmLog); err == nil {
		t.Fatal("npm ran on EOF")
	}
	if _, _, code := f.run("", nil, "setup", "agents", "--install", "--yes"); code != 2 {
		t.Fatalf("install without --agent exit %d", code)
	}
}

// Proves: an npm install runs the exact pinned argv under the prefix of the
// npm on PATH (fake), writes a receipt with the registry version, resolves the
// new binary, and reports sign-in/smoke information.
func TestSetupAgentsUsesPrivatePrefixAndReportsNPMFailure(t *testing.T) {
	f := newSetupAgentsFixture(t)
	out, stderr, code := f.run("", nil, "setup", "agents", "--agent", "copilot", "--install", "--plan", "--json")
	if code != 0 {
		t.Fatalf("plan: exit %d: %s", code, stderr)
	}
	plan := parseSetupAgents(t, out).Install
	if plan == nil {
		t.Fatal("missing install plan")
	}
	want := filepath.Join(f.c.home, ".local")
	for name, argv := range map[string][]string{"install": plan.Command, "rollback": plan.Rollback} {
		if len(argv) < 5 || argv[0] != filepath.Join(f.tools, "npm") || argv[3] != "--prefix" || argv[4] != want {
			t.Errorf("%s must use the existing npm and a user-owned prefix: %v", name, argv)
		}
	}

	token := "ghp_" + strings.Repeat("z", 36)
	npm := filepath.Join(f.tools, "npm")
	if err := os.WriteFile(npm, []byte("#!/bin/sh\nprintf 'npm error EACCES: failed in %s, Authorization: Bearer %s\\n' \"$HOME\" "+token+" >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	out, stderr, code = f.run("", nil, "setup", "agents", "--agent", "copilot", "--install", "--yes", "--json")
	if code != 1 || !strings.Contains(stderr, "EACCES") {
		t.Errorf("expected the npm diagnostic on stderr, exit=%d: %q", code, stderr)
	}
	if strings.Contains(stderr, token) || strings.Contains(out, token) {
		t.Fatal("installer credential escaped redaction")
	}
	if got := parseSetupAgents(t, out).Install; got == nil || got.Result != "failed" || !strings.Contains(got.FailureDetail, "EACCES") {
		t.Fatalf("missing machine-readable failure: %s", out)
	}
}

func TestSetupAgentsInstallWithFakeNPM(t *testing.T) {
	f := newSetupAgentsFixture(t)
	out, errOut, code := f.run("", nil, "setup", "agents", "--agent", "copilot", "--install", "--yes", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	r := parseSetupAgents(t, out)
	prefix := filepath.Join(f.c.home, ".local")
	if r.Install == nil || r.Install.Result != "installed" || r.Install.Version != "9.9.9" || r.Install.Method != "npm" {
		t.Fatalf("install result: %s", out)
	}
	if got := strings.Join(r.Install.Command, " "); got != filepath.Join(f.tools, "npm")+" install --global --prefix "+prefix+" @github/copilot@9.9.9" {
		t.Fatalf("command %q", got)
	}
	if !strings.Contains(strings.Join(r.Install.Rollback, " "), "uninstall") {
		t.Fatal("no rollback command")
	}
	argv, err := os.ReadFile(filepath.Join(f.c.home, "npm-argv"))
	if err != nil || strings.TrimSpace(string(argv)) != "install --global --prefix "+prefix+" @github/copilot@9.9.9" {
		t.Fatalf("fake npm argv %q (%v)", argv, err)
	}
	if r.Install.Smoke == nil || !r.Install.Smoke.Installed || r.Install.Smoke.Version != "9.9.9" {
		t.Fatalf("smoke check: %s", out)
	}
	receipts, err := os.ReadFile(filepath.Join(f.c.home, "support", "cli-installs.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var rec struct{ Agent, Method, Source, Version, Result, Time string }
	if json.Unmarshal([]byte(strings.TrimSpace(string(receipts))), &rec) != nil || rec.Agent != "copilot" || rec.Method != "npm" ||
		rec.Version != "9.9.9" || rec.Result != "installed" || rec.Time == "" || !strings.HasPrefix(rec.Source, f.srv.URL) {
		t.Fatalf("receipt %q", receipts)
	}
	// A second install does nothing: since b0f0d9169 an installed ACP agent
	// is reported as installed (exit 0) and npm does not run again.
	if out, errOut, code := f.run("", nil, "setup", "agents", "--agent", "copilot", "--install", "--yes"); code != 0 || !strings.Contains(out, "already installed") {
		t.Fatalf("reinstall: exit %d out=%q err=%q", code, out, errOut)
	}
	if again, _ := os.ReadFile(filepath.Join(f.c.home, "npm-argv")); strings.Count(string(again), "\n") != 1 {
		t.Fatalf("npm ran again on reinstall: %q", again)
	}
}

// Proves: a script installer is downloaded first, its size and sha256 are
// shown before anything runs, a wrong pinned sha256 runs nothing, the right
// one runs it with the no-profile-edit switch set, and a receipt records the
// hash. The "installer" is a local fake that writes a fake muse.
func TestSetupAgentsScriptInstallShowsChecksum(t *testing.T) {
	f := newSetupAgentsFixture(t)
	sum := sha256.Sum256([]byte(f.body))
	digest := hex.EncodeToString(sum[:])
	scriptEnv := filepath.Join(f.c.home, "script-env")

	// "n" answers the FIRST prompt (download), so nothing is fetched or run.
	out, errOut, code := f.run("n\ny\n", nil, "setup", "agents", "--agent", "muse", "--install")
	if code == 0 || strings.Contains(out, digest) || !strings.Contains(errOut, "Nothing was downloaded") {
		t.Fatalf("declined download: exit %d\nout=%s\nerr=%s", code, out, errOut)
	}
	out, errOut, code = f.run("y\nn\n", nil, "setup", "agents", "--agent", "muse", "--install")
	if code == 0 || !strings.Contains(out, digest) || !strings.Contains(errOut, "installer was not run") {
		t.Fatalf("download-then-decline: exit %d\nout=%s\nerr=%s", code, out, errOut)
	}
	if _, err := os.Stat(scriptEnv); err == nil {
		t.Fatal("installer ran without the second confirmation")
	}
	_, errOut, code = f.run("", nil, "setup", "agents", "--agent", "muse", "--install", "--yes", "--sha256", strings.Repeat("0", 64))
	if code == 0 || !strings.Contains(errOut, "sha256 mismatch") {
		t.Fatalf("pinned mismatch: exit %d %q", code, errOut)
	}
	if _, err := os.Stat(scriptEnv); err == nil {
		t.Fatal("installer ran despite a sha256 mismatch")
	}

	out, errOut, code = f.run("", nil, "setup", "agents", "--agent", "muse", "--install", "--yes", "--sha256", digest, "--json")
	if code != 0 {
		t.Fatalf("install: exit %d %s", code, errOut)
	}
	r := parseSetupAgents(t, out)
	if r.Install == nil || r.Install.Result != "installed" || r.Install.SHA256 != digest || r.Install.Size != int64(len(f.body)) || r.Install.Method != "script" {
		t.Fatalf("install result: %s", out)
	}
	env, _ := os.ReadFile(scriptEnv)
	if strings.TrimSpace(string(env)) != "MUSE_NO_MODIFY_PATH=1" {
		t.Fatalf("installer environment %q", env)
	}
	if _, err := os.Stat(filepath.Join(f.c.home, ".local", "bin", "muse")); err != nil {
		t.Fatal("fake muse missing:", err)
	}
	receipts, _ := os.ReadFile(filepath.Join(f.c.home, "support", "cli-installs.jsonl"))
	if !strings.Contains(string(receipts), digest) || !strings.Contains(string(receipts), `"agent":"muse"`) {
		t.Fatalf("receipt lacks the hash: %s", receipts)
	}
	// Not on PATH, and no profile edited.
	if _, err := os.Stat(filepath.Join(f.c.home, ".zshrc")); err == nil {
		t.Fatal("a shell profile was created")
	}
}

// Proves: installing is refused inside an unattended agent run and for a
// plugin-invoked commandem, before any lookup or write; status still works.
func TestSetupAgentsInstallSelfGate(t *testing.T) {
	f := newSetupAgentsFixture(t)
	for _, marker := range []string{"COMMANDEM_AGENT_RUN=1", "COMMANDEM_PLUGIN=1"} {
		_, errOut, code := f.run("", []string{marker}, "setup", "agents", "--agent", "copilot", "--install", "--yes")
		if code != 1 || !strings.Contains(errOut, "Run it yourself") {
			t.Fatalf("%s: exit %d %q", marker, code, errOut)
		}
		if _, err := os.Stat(filepath.Join(f.c.home, "npm-argv")); err == nil {
			t.Fatalf("%s: npm ran", marker)
		}
		if _, _, code := f.run("", []string{marker}, "setup", "agents", "--agent", "copilot", "--json"); code != 0 {
			t.Fatalf("%s: status was refused (exit %d)", marker, code)
		}
	}
	if _, err := os.Stat(filepath.Join(f.c.home, "support", "cli-installs.jsonl")); err == nil {
		t.Fatal("a refused install wrote a receipt")
	}
}

// Proves: --plan returns the exact npm command, source and publisher note
// without running npm or writing a receipt, and refuses --yes/--sha256.
func TestSetupAgentsPlanNPMRunsNothing(t *testing.T) {
	f := newSetupAgentsFixture(t)
	out, errOut, code := f.run("", nil, "setup", "agents", "--agent", "copilot", "--install", "--plan", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	r := parseSetupAgents(t, out)
	prefix := filepath.Join(f.c.home, ".local")
	if r.Install == nil || r.Install.Result != "planned" || r.Install.Version != "9.9.9" || r.Install.Method != "npm" {
		t.Fatalf("plan: %s", out)
	}
	if got := strings.Join(r.Install.Command, " "); got != filepath.Join(f.tools, "npm")+" install --global --prefix "+prefix+" @github/copilot@9.9.9" {
		t.Fatalf("command %q", got)
	}
	if !strings.Contains(out, `"publisher_note"`) {
		t.Fatalf("no publisher note: %s", out)
	}
	if _, err := os.Stat(filepath.Join(f.c.home, "npm-argv")); err == nil {
		t.Fatal("npm ran during --plan")
	}
	if _, err := os.Stat(filepath.Join(f.c.home, "support", "cli-installs.jsonl")); err == nil {
		t.Fatal("--plan wrote a receipt")
	}
	for _, bad := range [][]string{{"--yes"}, {"--sha256", strings.Repeat("0", 64)}} {
		args := append([]string{"setup", "agents", "--agent", "copilot", "--install", "--plan"}, bad...)
		if _, _, code := f.run("", nil, args...); code != 2 {
			t.Fatalf("%v accepted with --plan (exit %d)", bad, code)
		}
	}
	if _, _, code := f.run("", nil, "setup", "agents", "--agent", "copilot", "--plan"); code != 2 {
		t.Fatalf("--plan without --install accepted (exit %d)", code)
	}
}

// Proves: a script --plan downloads and hashes but runs nothing, leaves no
// temp directory behind, and that hash pinned into the confirmed install is
// accepted while a changed script is refused.
func TestSetupAgentsPlanScriptThenConfirmedInstall(t *testing.T) {
	f := newSetupAgentsFixture(t)
	sum := sha256.Sum256([]byte(f.body))
	digest := hex.EncodeToString(sum[:])
	tmp := filepath.Join(f.c.home, "tmp")
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		t.Fatal(err)
	}
	out, errOut, code := f.run("", []string{"TMPDIR=" + tmp}, "setup", "agents", "--agent", "muse", "--install", "--plan", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	r := parseSetupAgents(t, out)
	if r.Install == nil || r.Install.Result != "planned" || r.Install.SHA256 != digest || r.Install.Size != int64(len(f.body)) || r.Install.Method != "script" {
		t.Fatalf("plan: %s", out)
	}
	if _, err := os.Stat(filepath.Join(f.c.home, "script-env")); err == nil {
		t.Fatal("installer ran during --plan")
	}
	if ents, _ := os.ReadDir(tmp); len(ents) != 0 {
		t.Fatalf("plan left temp files: %v", ents)
	}
	// The script changes after the plan: the pinned hash must stop the run.
	f.body += "# changed\n"
	_, errOut, code = f.run("", nil, "setup", "agents", "--agent", "muse", "--install", "--yes", "--sha256", digest)
	if code == 0 || !strings.Contains(errOut, "sha256 mismatch") {
		t.Fatalf("changed script not refused: exit %d %q", code, errOut)
	}
	if _, err := os.Stat(filepath.Join(f.c.home, "script-env")); err == nil {
		t.Fatal("changed installer ran")
	}
}

// Proves: --plan is refused for an unattended run or plugin like --install.
func TestSetupAgentsPlanSelfGate(t *testing.T) {
	f := newSetupAgentsFixture(t)
	_, errOut, code := f.run("", []string{"COMMANDEM_AGENT_RUN=1"}, "setup", "agents", "--agent", "muse", "--install", "--plan")
	if code != 1 || !strings.Contains(errOut, "Run it yourself") {
		t.Fatalf("exit %d %q", code, errOut)
	}
}

// Proves: Antigravity plans as a vendor script run as the user (no sudo), a
// script that differs from the reviewed pin is refused, and the plan, shown
// before any confirmation, says the script edits the shell
// profile and names the file resolved from $SHELL. The "vendor script" is a
// local fake served over loopback; no live vendor call is made.
func TestSetupAgentsAntigravityPlanDisclosesShellProfileEdit(t *testing.T) {
	f := newSetupAgentsFixture(t)
	env := []string{
		"SHELL=/bin/zsh",
		"COMMANDEM_AGENT_INSTALL_SCRIPT_URL_ANTIGRAVITY=" + f.srv.URL + "/install.sh",
	}

	// The fake script is not the reviewed one, so the catalog pin refuses it,
	// naming the official installer; the plan still carries the disclosure.
	out, errOut, code := f.run("", env, "setup", "agents", "--agent", "antigravity", "--install", "--plan", "--json")
	if code != 1 {
		t.Fatalf("plan of a changed script: exit %d out=%s err=%s", code, out, errOut)
	}
	r := parseSetupAgents(t, out)
	if r.Install == nil || r.Install.Result != "refused" || r.Install.Method != "script" ||
		!strings.Contains(r.Install.FailureDetail, "changed since it was reviewed") ||
		!strings.Contains(r.Install.FailureDetail, "https://antigravity.google/docs/install/") {
		t.Fatalf("plan result: %s", out)
	}
	note := r.Install.PathNote
	for _, want := range []string{"~/.local/bin/agy", "edits your shell profile (~/.zshrc)"} {
		if !strings.Contains(note, want) {
			t.Fatalf("plan note lacks %q: %q", want, note)
		}
	}
	if strings.Contains(strings.ToLower(strings.Join(r.Install.Command, " ")+note), "sudo") {
		t.Fatalf("plan mentions sudo: %v %q", r.Install.Command, note)
	}

	// The same disclosure appears in the text plan BEFORE the first prompt, so
	// a "no" at that prompt has already seen it.
	out, errOut, code = f.run("n\n", env, "setup", "agents", "--agent", "antigravity", "--install")
	if code == 0 || !strings.Contains(out, "edits your shell profile (~/.zshrc)") {
		t.Fatalf("text plan lacks the disclosure before the prompt: exit %d\nout=%s\nerr=%s", code, out, errOut)
	}

	// An unknown shell still discloses, without naming a wrong file.
	out, _, code = f.run("", []string{"SHELL=/bin/tcsh", "COMMANDEM_AGENT_INSTALL_SCRIPT_URL_ANTIGRAVITY=" + f.srv.URL + "/install.sh"},
		"setup", "agents", "--agent", "antigravity", "--install", "--plan", "--json")
	if note := parseSetupAgents(t, out).Install.PathNote; code != 1 || !strings.Contains(note, "edits your shell profile to add") || strings.Contains(note, "(") {
		t.Fatalf("unknown shell: exit %d out=%s", code, out)
	}
}

// Proves: a script install into a destination the user cannot write is
// refused before the script is downloaded or run, with the official link in
// the error text, and only a pinned route reports script_reviewed.
func TestSetupAgentsScriptRefusesUnwritableDestination(t *testing.T) {
	f := newSetupAgentsFixture(t)
	local := filepath.Join(f.c.home, ".local")
	if err := os.MkdirAll(local, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(local, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(local, 0o755) })
	f.body = "#!/bin/sh\necho ran >> \"$HOME/script-ran\"\n"
	tmp := filepath.Join(f.c.home, "tmp")
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		t.Fatal(err)
	}
	env := []string{"COMMANDEM_AGENT_INSTALL_SCRIPT_URL_ANTIGRAVITY=" + f.srv.URL + "/install.sh", "TMPDIR=" + tmp}
	out, errOut, code := f.run("", env, "setup", "agents", "--agent", "antigravity", "--install", "--yes", "--json")
	r := parseSetupAgents(t, out)
	if code == 0 || r.Install == nil || r.Install.Result != "refused" ||
		!strings.Contains(r.Install.FailureDetail, "https://antigravity.google/docs/install/") ||
		!strings.Contains(r.Install.FailureDetail, "Nothing was run") {
		t.Fatalf("exit %d out=%s err=%s", code, out, errOut)
	}
	if _, err := os.Stat(filepath.Join(f.c.home, "script-ran")); err == nil {
		t.Fatal("installer ran despite an unwritable destination")
	}
	out, _, _ = f.run("", nil, "setup", "agents", "--json")
	// Only the pinned route (Antigravity) reports script_reviewed; Muse has no pin.
	var raw struct {
		Agents []map[string]any `json:"agents"`
	}
	if err := json.Unmarshal([]byte(out), &raw); err != nil {
		t.Fatalf("agents json: %v %s", err, out)
	}
	seen := 0
	for _, a := range raw.Agents {
		_, has := a["script_reviewed"]
		switch a["id"] {
		case "antigravity":
			seen++
			if !has {
				t.Fatalf("the pinned route does not report script_reviewed: %v", a)
			}
		case "muse":
			seen++
			if has {
				t.Fatalf("an unreviewed route reports script_reviewed: %v", a)
			}
		}
	}
	if seen != 2 {
		t.Fatalf("antigravity and muse rows not found: %s", out)
	}
}

// Proves: an installer that calls sudo gets a refusal, not a prompt, and the
// failure carries the official link.
// Uses Muse, a script agent with no reviewed pin, so the fake script runs
// and the sudo refusal is what fails it (a pinned agent would refuse earlier).
func TestSetupAgentsScriptCannotUseSudo(t *testing.T) {
	f := newSetupAgentsFixture(t)
	f.body = "#!/bin/sh\nsudo true || { echo denied >> \"$HOME/sudo-result\"; exit 7; }\necho allowed >> \"$HOME/sudo-result\"\n"
	tmp := filepath.Join(f.c.home, "tmp")
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		t.Fatal(err)
	}
	env := []string{"COMMANDEM_AGENT_INSTALL_SCRIPT_URL_MUSE=" + f.srv.URL + "/install.sh", "TMPDIR=" + tmp}
	out, errOut, code := f.run("", env, "setup", "agents", "--agent", "muse", "--install", "--yes", "--json")
	r := parseSetupAgents(t, out)
	if code == 0 || r.Install == nil || r.Install.Result != "failed" ||
		!strings.Contains(r.Install.FailureDetail, "exit_7") ||
		!strings.Contains(r.Install.FailureDetail, "https://dev.meta.ai") {
		t.Fatalf("exit %d out=%s err=%s", code, out, errOut)
	}
	got, _ := os.ReadFile(filepath.Join(f.c.home, "sudo-result"))
	if strings.TrimSpace(string(got)) != "denied" || !strings.Contains(errOut, "sudo is not allowed") {
		t.Fatalf("sudo result %q err=%s", got, errOut)
	}
}
