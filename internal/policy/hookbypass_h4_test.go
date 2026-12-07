package policy

import "testing"

// H4: an export in an earlier segment reaches a later git segment.
func TestHookBypassExportedEnvironment(t *testing.T) {
	for _, tc := range []bypassCase{
		{"export count/key/value", "export GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=" + hooksKey + " GIT_CONFIG_VALUE_0=/dev/null; git commit -m x", true},
		{"export then &&", "export GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=" + hooksKey + " GIT_CONFIG_VALUE_0=/dev/null && git commit -m x", true},
		{"export across lines", "export GIT_CONFIG_KEY_0=" + hooksKey + "\nexport GIT_CONFIG_VALUE_0=/dev/null\ngit commit -m x", true},
		{"export parameters", "export GIT_CONFIG_PARAMETERS=\"'" + hooksKey + "=/dev/null'\"; git commit -m x", true},
		{"export global config", "export GIT_CONFIG_GLOBAL=/tmp/h; git commit -m x", true},
		// Controls.
		{"export unrelated", "export FOO=1; git commit -m x", false},
		{"export without git", "export GIT_CONFIG_KEY_0=" + hooksKey + "; echo hi", false},
		{"git before export", "git commit -m x; export GIT_CONFIG_KEY_0=" + hooksKey, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, got := DetectHookBypass(tc.cmd); got != tc.want {
				t.Fatalf("DetectHookBypass(%q) = %v, want %v", tc.cmd, got, tc.want)
			}
		})
	}
}
