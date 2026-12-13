package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/serverteam/serverteamtest"
)

// orgRun runs `commandem org ...` for one Mac (its own private HOME) with
// the browser disabled and a fast confirmation poll.
func orgRun(t *testing.T, c *cli, extraEnv []string, stdin string, args ...string) (string, string, int) {
	t.Helper()
	bin := orgTestBinary
	if bin == "" {
		bin = binPath
	}
	cmd := exec.Command(bin, append([]string{"org"}, args...)...)
	cmd.Env = append(baseEnv(c.home), "COMMANDEM_ORG_NO_BROWSER=1", "COMMANDEM_ORG_POLL=10ms")
	cmd.Env = append(cmd.Env, extraEnv...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatalf("org %v: %v", args, err)
	}
	return out.String(), errb.String(), code
}

// orgTestBinary is a test-only build of the CLI whose org_roots.go (replaced
// by a build overlay) trusts the test server's certificate. The stock binary
// never trusts it.
var orgTestBinary string

func buildOrgTestBinary(t *testing.T, caPEM []byte) string {
	t.Helper()
	bin, err := buildCLIFixtureOverlay("org-test-ca-"+strings.ReplaceAll(t.Name(), "/", "-"), "cmd/commandem/org_roots.go", func(src string) (string, error) {
		const marker = `var orgTrustedRootsPEM = ""`
		if !strings.Contains(src, marker) {
			return "", fmt.Errorf("org_roots.go no longer holds %q", marker)
		}
		return strings.Replace(src, marker, "var orgTrustedRootsPEM = "+strconv.Quote(string(caPEM)), 1), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return bin
}

func orgJSONOut(t *testing.T, out string) map[string]json.RawMessage {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		t.Fatalf("not a JSON object: %v\n%s", err, out)
	}
	return m
}

// TestOrgBoardEndToEnd drives every org verb through the real binary
// against the REAL team server handler (internal/serverteam, behind a TLS
// listener with a fake OIDC issuer; see serverteamtest).
func TestOrgBoardEndToEnd(t *testing.T) {
	srv := serverteamtest.New(t, "owner@example.com")
	srv.Grant("b@example.com", "collaborator")
	srv.Grant("x@example.com", "collaborator")
	const marker = "ORG-E2E-TITLE-MARKER"
	orgTestBinary = buildOrgTestBinary(t, srv.CAPEM)
	defer func() { orgTestBinary = "" }()
	a, b := newCLI(t), newCLI(t)
	mustOK := func(c *cli, env []string, stdin string, args ...string) string {
		t.Helper()
		out, errs, code := orgRun(t, c, env, stdin, args...)
		if code != 0 {
			t.Fatalf("org %v exited %d: %s", args, code, errs)
		}
		return out
	}
	mustFail := func(c *cli, env []string, stdin string, args ...string) string {
		t.Helper()
		out, errs, code := orgRun(t, c, env, stdin, args...)
		if code == 0 {
			t.Fatalf("org %v should have failed; stdout %s", args, out)
		}
		if out != "" && strings.HasPrefix(strings.TrimSpace(out), "{") {
			t.Fatalf("a failed --json verb must keep stdout clean: %s", out)
		}
		return errs
	}

	// status before anything: a named key, no device.
	st := orgJSONOut(t, mustOK(a, nil, "", "status", "--json"))
	if _, ok := st["orgs"]; !ok {
		t.Fatalf("status --json has no orgs key: %v", st)
	}

	// create enrolls this Mac (the fake confirms at once) and does the rest.
	created := orgJSONOut(t, mustOK(a, nil, "", "create", "acme", "--server", srv.URL, "--email", "owner@example.com", "--show-recovery-code", "--json"))
	var org struct{ Workspace, Fingerprint string }
	if err := json.Unmarshal(created["org"], &org); err != nil || org.Workspace == "" || org.Fingerprint == "" {
		t.Fatalf("create --json org: %v %s", err, created["org"])
	}
	var code string
	if err := json.Unmarshal(created["recovery_code"], &code); err != nil || code == "" {
		t.Fatalf("create --json shows the recovery code once: %v", err)
	}

	// b enrolls; admit needs the matching fingerprint.
	enr := orgJSONOut(t, mustOK(b, nil, "", "enroll", srv.URL, "--email", "b@example.com", "--json"))
	var dev struct{ Fingerprint string }
	_ = json.Unmarshal(enr["device"], &dev)
	if dev.Fingerprint == "" {
		t.Fatalf("enroll --json: %s", enr["device"])
	}
	if e := mustFail(a, nil, "", "admit", "acme", "b@example.com"); !strings.Contains(e, "--fingerprint") {
		t.Fatalf("admit without a fingerprint: %s", e)
	}
	if e := mustFail(a, nil, "", "admit", "acme", "b@example.com", "--fingerprint", "AAAA-AAAA-AAAA-AAAA-AAAA-AAAA-AAAA-AAAA"); !strings.Contains(e, "no device") {
		t.Fatalf("admit with a wrong fingerprint: %s", e)
	}
	// joining before the admit names the missing step.
	if e := mustFail(b, nil, "", "join", "acme", "--server", srv.URL, "--workspace", org.Workspace, "--root-fingerprint", org.Fingerprint); !strings.Contains(e, "org admit") {
		t.Fatalf("join before admit must name the admit step: %s", e)
	}
	adm := orgJSONOut(t, mustOK(a, nil, "", "admit", "acme", "b@example.com", "--fingerprint", dev.Fingerprint, "--json"))
	if _, ok := adm["admit"]; !ok {
		t.Fatalf("admit --json: %v", adm)
	}
	if out := mustOK(a, nil, "", "admit", "acme", "b@example.com", "--fingerprint", dev.Fingerprint); !strings.Contains(out, "can now join") {
		t.Fatalf("admit must say the member can now join: %s", out)
	}

	// join pins the root only on a matching fingerprint.
	mustFail(b, nil, "", "join", "acme", "--server", srv.URL, "--workspace", org.Workspace, "--root-fingerprint", "AAAA-AAAA-AAAA-AAAA-AAAA-AAAA-AAAA-AAAA")
	mustOK(b, nil, "", "join", "acme", "--server", srv.URL, "--workspace", org.Workspace, "--root-fingerprint", org.Fingerprint)

	// share: dry run shows the exact plaintext and sends nothing.
	dir := a.gitRepo("alpha")
	_ = dir
	if _, e, code := a.run("roadmap", "alpha", "--add", marker, "--status", "now"); code != 0 {
		t.Fatalf("roadmap add: %s", e)
	}
	before := srv.RequestCount()
	out := mustOK(a, nil, "", "share", "alpha", "acme")
	if !strings.Contains(out, "Dry run") || !strings.Contains(out, marker) || !strings.Contains(out, "--level states") {
		t.Fatalf("share preview must show the exact titles and the opt-down: %s", out)
	}
	if srv.RequestCount() != before {
		t.Fatal("a share preview sent a request")
	}
	states := mustOK(a, nil, "", "share", "alpha", "acme", "--level", "states")
	if strings.Contains(states, marker) {
		t.Fatal("level states must not show titles")
	}
	mustOK(a, nil, "", "share", "alpha", "acme", "--apply")
	if srv.RequestCount() == before {
		t.Fatal("share --apply should have created a slot")
	}
	mid := srv.RequestCount()
	dry := orgJSONOut(t, mustOK(a, nil, "", "push", "alpha", "acme", "--dry-run", "--json"))
	if _, ok := dry["push"]; !ok || srv.RequestCount() != mid {
		t.Fatalf("push --dry-run must send nothing: %v", dry)
	}
	pushed := orgJSONOut(t, mustOK(a, nil, "", "push", "alpha", "acme", "--json"))
	if !strings.Contains(string(pushed["push"]), `"published"`) {
		t.Fatalf("push --json: %s", pushed["push"])
	}

	// b pulls and sees a's board; board and ls read the cache.
	pulled := orgJSONOut(t, mustOK(b, nil, "", "pull", "acme", "--json"))
	if !strings.Contains(string(pulled["boards"]), marker) {
		t.Fatalf("second Mac did not see the first Mac's board: %s", pulled["boards"])
	}
	cached := orgJSONOut(t, mustOK(b, nil, "", "board", "acme", "--json"))
	if !strings.Contains(string(cached["boards"]), marker) {
		t.Fatalf("board --json: %s", cached["boards"])
	}
	ls := orgJSONOut(t, mustOK(b, nil, "", "ls", "--json"))
	if !strings.Contains(string(ls["orgs"]), org.Workspace) {
		t.Fatalf("ls --json: %s", ls["orgs"])
	}
	if found := srv.FindPlaintext(marker); len(found) != 0 {
		t.Fatalf("the real team server stored a plaintext title: %v", found)
	}

	// spend: dry run writes nothing; --apply and --member write.
	mustOK(a, nil, "", "spend", "alpha", "acme", "on")
	mustOK(a, nil, "", "spend", "alpha", "acme", "on", "--apply")
	mustOK(a, nil, "", "spend", "--member", "acme", "on", "--apply")

	// Unattended runs: read verbs work, changing verbs are refused.
	agent := []string{"COMMANDEM_AGENT_RUN=1"}
	plugin := []string{"COMMANDEM_PLUGIN=1"}
	for _, env := range [][]string{agent, plugin} {
		mustOK(a, env, "", "status", "--json")
		mustOK(a, env, "", "pull", "acme")
		for _, args := range [][]string{
			{"enroll", srv.URL, "--email", "x@example.com"}, {"create", "other", "--server", srv.URL}, {"join", "x", "--server", srv.URL},
			{"admit", "acme", "b@example.com", "--fingerprint", dev.Fingerprint}, {"remove", "acme", "b@example.com", "--yes"},
			{"rotate", "acme", "--yes"}, {"recover", "x"}, {"share", "alpha", "acme", "--apply"}, {"unshare", "alpha", "acme", "--apply"},
			{"spend", "alpha", "acme", "off", "--apply"},
		} {
			if e := mustFail(a, env, "", args...); !strings.Contains(e, "refused inside an unattended") {
				t.Fatalf("org %v under %v: %s", args, env, e)
			}
		}
	}

	// remove and rotate prompt; --yes proceeds; the removed member is cut off.
	if e := mustFail(a, nil, "", "remove", "acme", "b@example.com"); !strings.Contains(e, "not removed") {
		t.Fatalf("remove without confirmation: %s", e)
	}
	rm := orgJSONOut(t, mustOK(a, nil, "", "remove", "acme", "b@example.com", "--yes", "--json"))
	if !strings.Contains(string(rm["remove"]), `"rotated": true`) || !strings.Contains(string(rm["remove"]), `"rotation_pending": false`) {
		t.Fatalf("remove --json must rotate by default: %s", rm["remove"])
	}
	mustFail(b, nil, "", "pull", "acme")
	// a second rotate still works and moves to the next epoch.
	rot := orgJSONOut(t, mustOK(a, nil, "", "rotate", "acme", "--yes", "--json"))
	if !strings.Contains(string(rot["rotate"]), `"epoch": 2`) {
		t.Fatalf("rotate --json: %s", rot["rotate"])
	}

	// recover on a fresh Mac needs the code; with it the root key returns.
	fresh := newCLI(t)
	mustOK(fresh, nil, "", "enroll", srv.URL, "--email", "owner@example.com")
	if e := mustFail(fresh, nil, "", "recover", "acme", "--server", srv.URL, "--workspace", org.Workspace); !strings.Contains(e, "recovery code") {
		t.Fatalf("recover without the code: %s", e)
	}
	rec := orgJSONOut(t, mustOK(fresh, nil, code+"\n", "recover", "acme", "--server", srv.URL, "--workspace", org.Workspace, "--code-stdin", "--json"))
	if !strings.Contains(string(rec["key_pending"]), "true") {
		t.Fatalf("recover --json: %v", rec)
	}
	// a member device that holds the key re-wraps it; the recovered Mac then
	// holds the key too, so key_pending clears and it can pull.
	// before the re-wrap the recovered Mac holds the root key but cannot read.
	if out, _, _ := orgRun(t, fresh, nil, "", "pull", "acme", "--json"); strings.Contains(out, marker) {
		t.Fatalf("a recovered Mac must not read before a re-wrap: %s", out)
	}
	rw := orgJSONOut(t, mustOK(a, nil, "", "rewrap", "acme", "--json"))
	if !strings.Contains(string(rw["rewrap"]), `"devices": [`) || strings.Contains(string(rw["rewrap"]), `"devices": []`) {
		t.Fatalf("rewrap --json: %s", rw["rewrap"])
	}
	if !strings.Contains(string(rw["rewrap"]), `"fingerprint"`) || !strings.Contains(string(rw["rewrap"]), "owner@example.com") {
		t.Fatalf("rewrap --json must name each recipient: %s", rw["rewrap"])
	}
	rpulled := orgJSONOut(t, mustOK(fresh, nil, "", "pull", "acme", "--json"))
	if !strings.Contains(string(rpulled["boards"]), marker) {
		t.Fatalf("the recovered Mac must read the team board after the re-wrap: %s", rpulled["boards"])
	}
	// nothing is waiting any more: both the holder and the recovered Mac no-op cleanly.
	if out := mustOK(fresh, nil, "", "rewrap", "acme"); !strings.Contains(out, "No device") {
		t.Fatalf("rewrap with nothing to wrap must no-op: %s", out)
	}
	if out := mustOK(a, nil, "", "rewrap", "acme"); !strings.Contains(out, "No device") {
		t.Fatalf("a second rewrap has nothing to do: %s", out)
	}

	// unshare: preview, then apply.
	out = mustOK(a, nil, "", "unshare", "alpha", "acme")
	if !strings.Contains(out, "Dry run") {
		t.Fatalf("unshare preview: %s", out)
	}
	mustOK(a, nil, "", "unshare", "alpha", "acme", "--apply")
	if _, errs, code := orgRun(t, a, nil, "", "push", "alpha", "acme"); code == 0 || !strings.Contains(errs, "not shared") {
		t.Fatalf("push after unshare: %d %s", code, errs)
	}
	if st := orgJSONOut(t, mustOK(a, nil, "", "status", "--json")); !strings.Contains(string(st["orgs"]), org.Workspace) {
		t.Fatalf("status --json: %v", st)
	}
}

// A release build must not let the environment add a trusted certificate
// authority: anyone who can set variables could then intercept org traffic.
// The stock binary is run with every test-looking variable set; it must
// still refuse the harness's self-signed certificate.
func TestOrgIgnoresATestCAInTheEnvironment(t *testing.T) {
	skipUnlessDarwin(t, "the macOS Keychain trust store (Go on Linux reads SSL_CERT_FILE)")
	srv := serverteamtest.New(t, "owner@example.com")
	ca := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(ca, srv.CAPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	c := newCLI(t)
	cmd := exec.Command(binPath, "org", "enroll", srv.URL, "--email", "owner@example.com", "--no-browser", "--wait", "1s")
	cmd.Env = append(baseEnv(c.home), "COMMANDEM_E2E=1", "COMMANDEM_ORG_TEST_CA="+ca, "SSL_CERT_FILE="+ca, "COMMANDEM_ORG_POLL=10ms")
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	if err == nil {
		t.Fatalf("a release build trusted a certificate named in the environment: %s", out.String())
	}
	if !strings.Contains(errb.String(), "certificate") {
		t.Fatalf("expected a certificate refusal, got: %s", errb.String())
	}
	if srv.Confirmed != 0 {
		t.Fatal("a device was enrolled over an untrusted connection")
	}
}
