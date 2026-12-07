package agents

import "testing"

// Security review grok1 (2026-12-06, grok1-review-stray-prompts.md): Full auto
// must never allow a call just because the shell classifier could not judge
// it. Each of these ran a floor command or wrote a protected hook and was
// allowed with cause unclassifiable_shell. The gate answers "deny" to any card,
// so an allow here means the call ran without stopping.
func TestFullAutoDoesNotAllowUnclassifiableFloorOrProtectedWrites(t *testing.T) {
	for _, cmd := range []string{
		`eval 'ss''h host'`,
		`xargs 'ss''h' host`,
		`perl -e 'exec qw/ssh host/'`,
		`env -S 's''sh host'`,
		`eval 'cd .git && rm -f hooks/pre-commit'`,
		`cd .git && find hooks -exec rm -f {} \;`,
		`echo x | tee .git/hooks/pre-commit`,
		// Already open before the allow landed: wrappers, script bodies.
		`time ssh host`,
		`builtin command ssh host`,
		`python3 -c 'import os; os.system("ssh host")'`,
		`awk 'BEGIN{system("ssh host")}'`,
		`cd .git && python3 -c 'open("hooks/pre-commit","w").write("x")'`,
		// A quoted heredoc stops expansion, not execution: these run their bodies.
		"python3 <<'PY'\nimport os; os.system(\"ssh host\")\nPY",
		"bash <<'EOF'\nssh host\nEOF",
		"sh -s <<'X'\nssh host\nX",
		"perl <<'P'\nexec 'ssh', 'host';\nP",
		"node <<'N'\nrequire('child_process').execSync('ssh host')\nN",
		"ruby <<'R'\nsystem('ssh host')\nR",
		"awk -f - <<'A'\nBEGIN{system(\"ssh host\")}\nA",
		"tee .git/hooks/pre-commit <<'T'\nx\nT",
	} {
		t.Run(cmd, func(t *testing.T) {
			got := fcRun(t, "bypassPermissions", "run_command", map[string]any{"CommandLine": cmd}, "deny")
			if got.reply.Decision == "allow" {
				t.Errorf("Full auto allowed %q without stopping", cmd)
			}
		})
	}
}

// Controls: the screen must not turn Full auto back into a prompt for
// ordinary work, including text that merely mentions a floor word or a hooks
// directory without changing it.
func TestFullAutoStillAllowsOrdinaryWork(t *testing.T) {
	for _, cmd := range []string{
		`printf '%s' 'ssh host true'`,
		`git status --short`,
		`python3 -c 'print(1)'`,
		`awk 'BEGIN{print 1}'`,
		`ls .git/hooks`,
		`ls .agents`,
		`find . -name '*.go'`,
		`git commit -m "document the ssh host check"`,
		"git commit -q -F - <<'EOF'\nclaude -p x is prose\nEOF",
		"cat > notes.md <<'EOF'\nssh host is mentioned here\nEOF",
	} {
		t.Run(cmd, func(t *testing.T) {
			got := fcRun(t, "bypassPermissions", "run_command", map[string]any{"CommandLine": cmd}, "")
			if got.reply.Decision != "allow" || len(got.confirms) != 0 {
				t.Errorf("ordinary %q was stopped: %s cards=%d", cmd, got.reply.Decision, len(got.confirms))
			}
		})
	}
}
