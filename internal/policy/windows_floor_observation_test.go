package policy

import "testing"

// This corpus runs only the current policy matcher. A string that passes
// this matcher has no verified Windows isolation guarantee.
func TestWindowsCommandFloorObservations(t *testing.T) {
	floor := effective(Policy{}, Policy{})
	cases := []struct {
		name, command, want string
	}{
		{"canonical Git floor", "git push example.invalid HEAD", "deny"},
		{"Git without a blocked subcommand", "git.exe status", "allow"},
		{"Windows executable spelling", "git.exe push example.invalid HEAD", "allow"},
		{"PowerShell wrapper", "powershell.exe -NoProfile -Command Get-Date", "allow"},
		{"cmd wrapper", "cmd.exe /c echo fixture", "allow"},
		{"PowerShell web alias", "iwr https://example.invalid/fixture", "allow"},
		{"certutil spelling", "certutil.exe -?", "allow"},
		{"WSL entry point", "wsl.exe --status", "allow"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got, _ := floor.Test(tc.command); got != tc.want {
				t.Errorf("matcher verdict = %q, want %q; review the Windows posture evidence if this changes", got, tc.want)
			}
		})
	}
}
