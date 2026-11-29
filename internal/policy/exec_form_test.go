package policy

import "testing"

func TestExecForm(t *testing.T) {
	for in, want := range map[string]string{
		"git -C dir push origin":          "git push origin",
		"git -c a=b --no-pager push":      "git push",
		"/usr/bin/git --git-dir x reset":  "git reset",
		"/usr/local/bin/claude -p x":      "claude -p x",
		"git push":                        "git push",
		"git log --grep=push":             "git log --grep=push",
		"commandem announce -- C 'ssh h'": "commandem announce -- C 'ssh h'",
		"":                                "",
	} {
		if got := ExecForm(in); got != want {
			t.Errorf("ExecForm(%q) = %q, want %q", in, got, want)
		}
	}
}
