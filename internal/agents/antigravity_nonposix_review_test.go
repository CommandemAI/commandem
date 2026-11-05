package agents

import "testing"

func TestAntigravityUnsupportedShellStringsAskOnce(t *testing.T) {
	for _, shell := range []string{"dash", "ksh", "fish", "csh", "tcsh"} {
		t.Run(shell, func(t *testing.T) {
			got := fcRun(t, "bypassPermissions", "run_command", map[string]any{"CommandLine": shell + " -c 'ssh host true'"}, "deny")
			if got.reply.Decision != "deny" || len(got.confirms) != 1 {
				t.Errorf("unsupported shell must ask once: %s cards=%d", got.reply.Decision, len(got.confirms))
			}
			if len(got.confirms) > 0 && got.confirms[0].Pattern != "" {
				t.Error("unsupported shell offered a grant")
			}
		})
	}
}
