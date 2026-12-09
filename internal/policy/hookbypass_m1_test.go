package policy

import "testing"

// M1: an owner allow entry lifts only the segment it matches, not every later
// command on the same line.
func TestHookBypassAllowIsPerSegment(t *testing.T) {
	lifted := EffectiveMerge(Policy{Allow: []string{"git commit " + bypassFlag}}, Policy{})
	for _, tc := range []struct {
		name, cmd, want string
	}{
		{"the allowed command itself", "git commit " + bypassFlag + " -m x", "allow"},
		{"&& second bypass", "git commit " + bypassFlag + " && git merge " + bypassFlag + " side", "deny"},
		{"spaced ; second bypass", "git commit " + bypassFlag + " ; git merge " + bypassFlag + " side", "deny"},
		{"newline second bypass", "git commit " + bypassFlag + "\ngit push " + bypassFlag, "deny"},
		{"two allowed segments", "git commit " + bypassFlag + " -m a && git commit " + bypassFlag + " -m b", "allow"},
		{"allowed then ordinary", "git commit " + bypassFlag + " -m a && git status", "allow"},
		{"unlisted bypass alone", "git merge " + bypassFlag + " side", "deny"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got, _ := lifted.Test(tc.cmd); got != tc.want {
				t.Fatalf("Test(%q) = %q, want %q", tc.cmd, got, tc.want)
			}
		})
	}
}
