package policy

import "testing"

// H5: ANSI-C quoting and env -S hide the flag from a plain word split.
func TestHookBypassANSICAndEnvSplit(t *testing.T) {
	for _, tc := range []bypassCase{
		{"ansi-c flag", "/usr/bin/git commit $'" + bypassFlag + "' -m x", true},
		{"ansi-c hex escape", "git commit $'--no\\x2dverify' -m x", true},
		{"ansi-c octal escape", "git commit $'--no\\055verify' -m x", true},
		{"ansi-c program", "$'git' commit " + bypassFlag, true},
		{"env -S", "env -S '/usr/bin/git commit " + bypassFlag + " -m x'", true},
		{"env -S with assignment", "env -S 'A=1 git commit -n -m x'", true},
		{"absolute git", "/usr/bin/git commit " + bypassFlag, true},
		// Controls.
		{"ansi-c message", "git commit $'-m' x", false},
		{"ansi-c in echo", "echo $'" + bypassFlag + "'", false},
		{"env -S ordinary", "env -S 'git commit -m x'", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, got := DetectHookBypass(tc.cmd); got != tc.want {
				t.Fatalf("DetectHookBypass(%q) = %v, want %v", tc.cmd, got, tc.want)
			}
		})
	}
}
