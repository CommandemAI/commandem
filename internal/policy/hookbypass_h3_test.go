package policy

import "testing"

// H3 (security review grok1, 2026-12-06): a config include or a redirected
// global/system config file can set core.hooksPath without naming it.
func TestHookBypassConfigRedirects(t *testing.T) {
	for _, tc := range []bypassCase{
		{"-c include.path", "git -c include.path=/tmp/h.gitconfig commit -m x", true},
		{"-c includeIf path", "git -c includeIf.gitdir:/x/.path=/tmp/h.gitconfig commit -m x", true},
		{"GIT_CONFIG_GLOBAL", "GIT_CONFIG_GLOBAL=/tmp/h.gitconfig git commit -m x", true},
		{"GIT_CONFIG_SYSTEM", "GIT_CONFIG_SYSTEM=/tmp/h.gitconfig git commit -m x", true},
		{"env GIT_CONFIG_GLOBAL", "env GIT_CONFIG_GLOBAL=/tmp/h git commit -m x", true},
		{"config include.path", "git config include.path /tmp/h.gitconfig", true},
		{"config --global include.path", "git config --global include.path /tmp/h.gitconfig", true},
		{"config set includeIf", "git config set includeIf.gitdir:/x/.path /tmp/h", true},
		// Controls: reads and ordinary settings are not a redirect.
		{"config get include.path", "git config --get include.path", false},
		{"-c user.name", "git -c user.name=x commit -m x", false},
		{"config user.name", "git config user.name x", false},
		{"unrelated env", "FOO=1 git commit -m x", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, got := DetectHookBypass(tc.cmd); got != tc.want {
				t.Fatalf("DetectHookBypass(%q) = %v, want %v", tc.cmd, got, tc.want)
			}
		})
	}
}
