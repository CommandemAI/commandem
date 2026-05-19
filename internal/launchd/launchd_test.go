package launchd

import (
	"encoding/xml"
	"strings"
	"testing"
)

func TestRenderPlist(t *testing.T) {
	out, err := renderPlist("/Users/me/go/bin/polaris", "/Users/me/Library/Logs/polaris-daemon.log")
	if err != nil {
		t.Fatalf("renderPlist: %v", err)
	}
	s := string(out)

	// Must be well-formed XML — a malformed plist means launchd
	// silently refuses to load the daemon.
	if err := xml.Unmarshal(out, new(struct{})); err != nil {
		t.Fatalf("rendered plist is not well-formed XML: %v", err)
	}

	for _, want := range []string{
		"<string>" + Label + "</string>",
		"<string>/Users/me/go/bin/polaris</string>",
		"<string>daemon</string>",
		"<string>/Users/me/Library/Logs/polaris-daemon.log</string>",
		"<key>RunAtLoad</key>",
		"<key>KeepAlive</key>",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("rendered plist missing %q\n---\n%s", want, s)
		}
	}
}

func TestRenderPlist_PathsAreDistinctFields(t *testing.T) {
	// Regression guard: bin path and log path must not be swapped.
	out, err := renderPlist("/bin/polaris", "/var/log/p.log")
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	binIdx := strings.Index(s, "<string>/bin/polaris</string>")
	logIdx := strings.Index(s, "<string>/var/log/p.log</string>")
	if binIdx < 0 || logIdx < 0 {
		t.Fatal("expected both paths present")
	}
	// ProgramArguments (bin) comes before StandardOutPath (log) in the
	// template; if they're swapped the daemon execs the log file.
	if binIdx > logIdx {
		t.Error("bin path appears after log path — fields likely swapped")
	}
}

func TestRenderPlist_RunnerDistinctFromDaemon(t *testing.T) {
	d, err := renderPlistAgent(daemonSpec(), "/b/polaris", "/l/d.log")
	if err != nil {
		t.Fatal(err)
	}
	r, err := renderPlistAgent(runnerSpec([]string{"--auto-execute"}), "/b/polaris", "/l/r.log")
	if err != nil {
		t.Fatal(err)
	}
	if err := xml.Unmarshal(r, new(struct{})); err != nil {
		t.Fatalf("runner plist not well-formed: %v", err)
	}
	rs := string(r)
	// Distinct label so install/uninstall never crosses the daemon.
	if !strings.Contains(rs, "<string>"+RunnerLabel+"</string>") ||
		strings.Contains(rs, Label) {
		t.Error("runner plist must carry RunnerLabel, not the daemon Label")
	}
	// Always --from-launchd so the installed runner honors the stop
	// sentinel; plus the user's chosen extra arg.
	for _, want := range []string{
		"<string>runner</string>", "<string>--from-launchd</string>",
		"<string>--auto-execute</string>",
	} {
		if !strings.Contains(rs, want) {
			t.Errorf("runner plist missing %q", want)
		}
	}
	// Runner is RunAtLoad-only: KeepAlive false (a deliberate kill is
	// not silently undone by a launchd respawn). Daemon stays true.
	if !strings.Contains(rs, "<key>KeepAlive</key>\n    <false/>") {
		t.Errorf("runner KeepAlive must be <false/>:\n%s", rs)
	}
	if !strings.Contains(string(d), "<key>KeepAlive</key>\n    <true/>") {
		t.Error("daemon KeepAlive must remain <true/>")
	}
}
