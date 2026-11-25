package e2e

import (
	"encoding/json"
	"strings"
	"testing"
)

func linkJSON(t *testing.T, c *cli, key string, args ...string) map[string]any {
	t.Helper()
	out, diag, code := c.run(append([]string{"link"}, append(args, "--json")...)...)
	if code != 0 {
		t.Fatalf("link %v: exit %d %q %q", args, code, out, diag)
	}
	var top map[string]map[string]any
	var list map[string][]any
	if json.Unmarshal([]byte(out), &top) == nil && top[key] != nil {
		return top[key]
	}
	if json.Unmarshal([]byte(out), &list) == nil && list[key] != nil {
		return map[string]any{key: list[key]}
	}
	t.Fatalf("link %v: no %q key in %q", args, key, out)
	return nil
}

func TestLinkE2EOffByDefaultAndTheSettingIsLocal(t *testing.T) {
	c := newCLI(t)
	st := linkJSON(t, c, "link", "status")
	if st["enabled"] != false || st["signed_in"] != false {
		t.Fatalf("a fresh Mac is not off: %v", st)
	}
	// Enabling with no account is allowed but links nothing: signed_in stays false.
	st = linkJSON(t, c, "link", "config", "--enable")
	if st["enabled"] != true || st["signed_in"] != false {
		t.Fatalf("%v", st)
	}
	st = linkJSON(t, c, "link", "config", "--enable", "--service-url", "https://account.example.test", "--account-id", "a1", "--mac-device-id", "m1")
	if st["signed_in"] != true {
		t.Fatalf("%v", st)
	}
	st = linkJSON(t, c, "link", "config", "--disable", "--sign-out")
	if st["enabled"] != false || st["signed_in"] != false {
		t.Fatalf("%v", st)
	}
}

func TestLinkE2ERefusesAnInsecureServiceURLWithCleanStdout(t *testing.T) {
	c := newCLI(t)
	for _, bad := range []string{"http://account.example.test", "https://u:p@x.test", "https://x.test/path"} {
		out, diag, code := c.run("link", "config", "--enable", "--service-url", bad, "--account-id", "a", "--mac-device-id", "m", "--json")
		if code == 0 || out != "" || !strings.HasPrefix(diag, "commandem: ") {
			t.Fatalf("%s: exit %d stdout %q stderr %q", bad, code, out, diag)
		}
	}
	if st := linkJSON(t, c, "link", "status"); st["enabled"] != false {
		t.Fatalf("a refused config changed the setting: %v", st)
	}
}

func TestLinkE2EDecisionsAreRefusedInsideAnUnattendedRun(t *testing.T) {
	c := newCLI(t)
	for _, env := range []string{"COMMANDEM_AGENT_RUN=1", "COMMANDEM_PLUGIN=1"} {
		for _, args := range [][]string{{"link", "allow", "abc"}, {"link", "deny", "abc"}, {"link", "config", "--enable"}, {"link", "keygen", "--account-id", "a1"}} {
			out, diag, code := c.runEnv([]string{env}, args...)
			if code != 2 || out != "" || !strings.Contains(diag, "refused") {
				t.Fatalf("%s %v: exit %d %q %q", env, args, code, out, diag)
			}
		}
	}
	if st := linkJSON(t, c, "link", "status"); st["enabled"] != false {
		t.Fatalf("a refused run changed the setting: %v", st)
	}
}

func TestLinkE2EPendingAndAnUnknownRequest(t *testing.T) {
	c := newCLI(t)
	out, _, code := c.run("link", "pending", "--json")
	if code != 0 || !strings.Contains(out, `"requests": []`) {
		t.Fatalf("pending: %d %q", code, out)
	}
	linkJSON(t, c, "link", "config", "--enable", "--service-url", "https://account.example.test", "--account-id", "a1", "--mac-device-id", "m1")
	out, diag, code := c.run("link", "allow", "nope", "--json")
	if code == 0 || out != "" || !strings.HasPrefix(diag, "commandem: ") {
		t.Fatalf("unknown request: %d %q %q", code, out, diag)
	}
}

func TestLinkE2EKeygenProofVerifiesAndIsStable(t *testing.T) {
	c := newCLI(t)
	a := linkJSON(t, c, "key", "keygen", "--account-id", "a1", "--name", "Ada's Mac")
	b := linkJSON(t, c, "key", "keygen", "--account-id", "a1", "--name", "Ada's Mac")
	if a["public_key"] == "" || a["public_key"] != b["public_key"] || a["role"] != "mac" {
		t.Fatalf("%v / %v", a, b)
	}
	if _, diag, code := c.run("link", "keygen", "--json"); code == 0 || !strings.Contains(diag, "--account-id") {
		t.Fatalf("keygen without an account: %d %q", code, diag)
	}
}
