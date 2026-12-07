package main

import (
	"errors"
	"strings"
	"testing"
)

const matchTestLane = "claude@11111111-1111-4111-8111-111111111111"

func pinReloadAuthority(t *testing.T, origin admiralLaneControlOrigin, err error) {
	t.Helper()
	old := announceReloadAuthority
	announceReloadAuthority = func() (admiralLaneControlOrigin, error) { return origin, err }
	t.Cleanup(func() { announceReloadAuthority = old })
}

func matchTestProjects(t *testing.T, names ...string) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_WORKSPACE", "")
	t.Setenv("COMMANDEM_ALL_WORKSPACES", "")
	for _, n := range names {
		registerQuickProject(t, n)
	}
}

// Trigger: `announce --command reload ... Pathem` was refused as matching more
// than one project because the command path used a bare substring filter. It
// must use the shared rule: exact name first, then unique prefix, then unique
// substring.
func TestAnnounceCommandProjectUsesSharedMatchRule(t *testing.T) {
	matchTestProjects(t, "Pathem", "Pathem-codex-1", "Pathem-codex-2")
	pinReloadAuthority(t, admiralLaneOwner, nil)
	cases := []struct {
		pattern, want string
	}{
		{"Pathem", "Pathem"}, // exact beats the prefixed workbench names
		{"Pathem-codex-1", "Pathem-codex-1"},
		{"codex-2", "Pathem-codex-2"}, // unique substring
	}
	for _, tc := range cases {
		code, out := execVerb(t, "announce", "--command", "reload", "--reason", "r", "--to", matchTestLane, "--json", tc.pattern)
		if code != 0 || !strings.Contains(out, `"project": "`+tc.want+`"`) && !strings.Contains(out, `"project":"`+tc.want+`"`) {
			t.Errorf("%q: code=%d out=%s (want project %s)", tc.pattern, code, out, tc.want)
		}
	}
	// An ambiguous pattern is still refused and says which names it matched.
	code, out := execVerb(t, "announce", "--command", "reload", "--reason", "r", "--to", matchTestLane, "Pathem-co")
	if code == 0 || !strings.Contains(out, "Pathem-codex-1") || !strings.Contains(out, "commandem: announce --command:") {
		t.Errorf("ambiguous pattern: code=%d out=%s", code, out)
	}
	code, out = execVerb(t, "announce", "--command", "reload", "--reason", "r", "--to", matchTestLane, "nosuchproject")
	if code == 0 || !strings.Contains(out, "matches no registered project") {
		t.Errorf("unknown pattern: code=%d out=%s", code, out)
	}
}

// `--to @name` stays refused for a command (a durable name can outlive the
// process the command would restart), but an authorized caller is told the one
// live address to retry with. Control: an unauthorized caller is refused on
// authority, learns no address, and the lookup is never consulted.
func TestAnnounceCommandNamedLaneRefusalPrintsAddressOnlyWhenAuthorized(t *testing.T) {
	matchTestProjects(t, "Pathem")
	oldLookup := announceNameLiveAddress
	lookups := 0
	announceNameLiveAddress = func(name string) (string, error) {
		lookups++
		if name != "@pathem-codex-2" {
			return "", errors.New("no such name")
		}
		return matchTestLane, nil
	}
	t.Cleanup(func() { announceNameLiveAddress = oldLookup })

	pinReloadAuthority(t, admiralLaneOwner, nil)
	code, out := execVerb(t, "announce", "--command", "reload", "--reason", "r", "--to", "@pathem-codex-2", "Pathem")
	if code == 0 || !strings.Contains(out, "retry with --to "+matchTestLane) || strings.Contains(out, "Staged") {
		t.Fatalf("authorized: code=%d out=%s", code, out)
	}
	code, out = execVerb(t, "announce", "--command", "reload", "--reason", "r", "--to", "@nobody", "Pathem")
	if code == 0 || !strings.Contains(out, "needs one exact live --to provider@UUID") || strings.Contains(out, "Staged") {
		t.Fatalf("unknown name: code=%d out=%s", code, out)
	}

	lookups = 0
	pinReloadAuthority(t, "", errors.New("lane control requires the owner at a local terminal or the current Admiral"))
	code, out = execVerb(t, "announce", "--command", "reload", "--reason", "r", "--to", "@pathem-codex-2", "Pathem")
	if code == 0 || !strings.Contains(out, "lane control requires") || strings.Contains(out, matchTestLane) || lookups != 0 || strings.Contains(out, "Staged") {
		t.Fatalf("unauthorized caller: code=%d lookups=%d out=%s", code, lookups, out)
	}
	if code, out = execVerb(t, "announce", "--history", "--json"); code != 0 || strings.Contains(out, `"command"`) {
		t.Fatalf("nothing should be staged: %s", out)
	}
}
