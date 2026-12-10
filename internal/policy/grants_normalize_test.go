package policy

import (
	"testing"
)

// owner decision, 2026-12-10 for `npx wrangler pages deploy ... 2>&1 |
// tail -1` should remember the command, not the trailing noise, and must never
// widen across ; && || or another command.
func TestNormalizeGrantCommand(t *testing.T) {
	const head = "npx wrangler pages deploy build/client --project-name example-account --branch main --commit-dirty=true"
	for _, tc := range []struct{ in, want string }{
		{head + " 2>&1 | tail -1", head},
		{head + " 2>&1", head},
		{head + " | head -20", head},
		{head + " 2>&1 | tail -n 5", head},
		{head + "  2>&1 | tail -1 | head -2", head},
		{head, head},
		// Compound or otherwise composed commands keep the exact form.
		{"cd /tmp && " + head + " 2>&1 | tail -1", "cd /tmp && " + head + " 2>&1 | tail -1"},
		{"a; b 2>&1", "a; b 2>&1"},
		{"a || b | tail -1", "a || b | tail -1"},
		{"a | grep x | tail -1", "a | grep x | tail -1"},
		{"cat x > out 2>&1", "cat x > out 2>&1"},
		{"echo $(date) | tail -1", "echo $(date) | tail -1"},
		{"make | tail -f", "make | tail -f"},
		{"2>&1 | tail -1", "2>&1 | tail -1"},
	} {
		if got := NormalizeGrantCommand(tc.in); got != tc.want {
			t.Errorf("NormalizeGrantCommand(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestGrantCommandNormalizesAndScopesPersist(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	root := t.TempDir()
	const head = "npx wrangler pages deploy build/client --project-name example-account"
	acts, err := GrantCommand(root, root, head+" 2>&1 | tail -1")
	if err != nil || len(acts) != 1 || acts[0].Resource != head {
		t.Fatalf("GrantCommand = %+v, %v", acts, err)
	}
	if err := AddGrant("example-account", "", "claude", "project", acts); err != nil {
		t.Fatal(err)
	}
	same, _ := GrantCommand(root, root, head+" --branch main | tail -3")
	if ok, _ := GrantsAllow("example-account", "", same, false); !ok {
		t.Error("project rule must cover the same command with other trailing trims")
	}
	if ok, _ := GrantsAllow("other", "", same, false); ok {
		t.Error("project rule must not apply to another project")
	}
	chained, _ := GrantCommand(root, root, head+" && git push")
	if ok, _ := GrantsAllow("example-account", "", chained, false); ok {
		t.Error("rule must not widen across &&")
	}
	if err := AddGrant("example-account", "", "claude", "global", acts); err != nil {
		t.Fatal(err)
	}
	if ok, _ := GrantsAllow("other", "", same, false); !ok {
		t.Error("global rule must apply in every project")
	}
}
