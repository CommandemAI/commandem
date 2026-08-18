package actions

import (
	"os"
	"os/exec"
	"testing"
)

func TestShellQuote(t *testing.T) {
	tests := []struct{ in, want string }{
		{"/simple/path", "'/simple/path'"},
		{"/has space/dir", "'/has space/dir'"},
		{"/it's/here", `'/it'\''s/here'`},
	}
	for _, tc := range tests {
		if got := shellQuote(tc.in); got != tc.want {
			t.Errorf("shellQuote(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// codePath must not depend on the inherited PATH. The menubar is a GUI
// process with launchd's PATH (/usr/bin:/bin:/usr/sbin:/sbin), so `code` --
// which installs to /usr/local/bin or /opt/homebrew/bin -- is invisible to a
// bare exec.LookPath. That is the field report "open project in VS Code from
// the tray did nothing", and the same class as the claudebin resolver.
func TestCodePathFoundWithoutPATH(t *testing.T) {
	t.Setenv("PATH", "/usr/bin:/bin:/usr/sbin:/sbin") // launchd's PATH
	if _, err := exec.LookPath("code"); err == nil {
		t.Skip("code is on the launchd PATH here; nothing to prove")
	}
	real := "/Applications/Visual Studio Code.app/Contents/Resources/app/bin/code"
	if _, err := os.Stat(real); err != nil {
		t.Skip("VS Code not installed on this machine")
	}
	if got := codePath(); got == "" {
		t.Error("codePath() empty with VS Code installed but not on PATH -- the tray menu would silently do nothing")
	}
}
