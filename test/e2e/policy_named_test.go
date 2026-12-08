package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// FA-10: the named floor entries and the approval list through `policy test`
// and `policy ls`. Red on main: no classifier, so `rm -rf ~` reports
// "no rule matches" (ALLOW) and a repository lift of approval:wipe is named
// Bash(approval:wipe:*) instead of the entry.
func TestPolicyTestNamedFloorEntries(t *testing.T) {
	c := newPolicySourceCLI(t)
	type verdictJSON struct {
		Verdict string `json:"verdict"`
		Named   *struct {
			Entry string `json:"entry"`
			Tier  string `json:"tier"`
		} `json:"named"`
	}
	test := func(command string) (verdictJSON, int) {
		out, diagnostic, code := policySourceRun(c, "policy", "test", command, "--json")
		var v verdictJSON
		if err := json.Unmarshal([]byte(out), &v); err != nil {
			t.Fatalf("policy test %q: %v out=%q stderr=%q", command, err, out, diagnostic)
		}
		return v, code
	}

	v, code := test("rm -rf ~")
	if v.Verdict != "ask" || v.Named == nil || v.Named.Entry != "approval:wipe" || v.Named.Tier != "approval" || code != 0 {
		t.Fatalf("rm -rf ~ = %+v exit=%d, want ask approval:wipe", v, code)
	}
	v, _ = test("rm -rf ./build")
	if v.Verdict != "allow" || v.Named != nil {
		t.Fatalf("rm -rf ./build = %+v, want allow with no named entry", v)
	}
	v, _ = test(`git commit -m "fix hooks"`)
	if v.Named != nil {
		t.Fatalf("a commit message mentioning hooks is a hit: %+v", v)
	}

	// Lifting exactly the approval entry removes the card; nothing else moves.
	if _, diagnostic, code := policySourceRun(c, "policy", "add", "unsafe-allow", "approval:wipe"); code != 0 {
		t.Fatalf("lift approval:wipe: exit=%d %s", code, diagnostic)
	}
	if v, _ = test("rm -rf ~"); v.Verdict != "allow" {
		t.Fatalf("after lifting approval:wipe, rm -rf ~ = %+v, want allow", v)
	}
	out, _, _ := policySourceRun(c, "policy", "test", "rm -rf ~")
	if !strings.Contains(out, "policy: approval lifted: agents may wipe") {
		t.Fatalf("lift not disclosed: %q", out)
	}
	if v, _ = test("echo x > ~/Library/Application\\ Support/commandem/policy.toml"); v.Named != nil && v.Named.Entry == "approval:wipe" {
		t.Fatalf("lifting approval:wipe lifted or confused another entry: %+v", v)
	}
}

func TestPolicyRepositoryCannotLiftNamedEntry(t *testing.T) {
	c := newPolicySourceCLI(t)
	manifest := policySourceProject(t, c, "named-lift")
	raw := "name = \"named-lift\"\nworking_dir = \".\"\n[policy]\nunsafe_allow = [\"approval:wipe\", \"critical-rm\"]\n"
	if err := os.WriteFile(manifest, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	out, diagnostic, code := policySourceRun(c, "policy", "ls", "named-lift", "--json")
	if code != 0 {
		t.Fatalf("policy ls: exit=%d %s", code, diagnostic)
	}
	var payload struct {
		Effective struct {
			NamedLifts   []struct{ Entry string }         `json:"named_lifts"`
			RefusedLifts []struct{ Entry, Source string } `json:"refused_lifts"`
		} `json:"effective"`
	}
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Effective.NamedLifts) != 0 {
		t.Fatalf("a repository lift counted: %+v", payload.Effective.NamedLifts)
	}
	refused := map[string]string{}
	for _, r := range payload.Effective.RefusedLifts {
		refused[r.Entry] = r.Source
	}
	for _, name := range []string{"approval:wipe", "critical-rm"} {
		if refused[name] != "project" {
			t.Errorf("%s missing from refused_lifts: %+v", name, payload.Effective.RefusedLifts)
		}
	}
	root := filepath.Dir(manifest)
	out, _, _ = policySourceRun(c, "policy", "test", "rm -rf ~", "named-lift")
	if !strings.HasPrefix(out, "ASK ") {
		t.Fatalf("a repository lift removed the card for %s: %q", root, out)
	}
}
