package launchd

import (
	"encoding/xml"
	"strings"
	"testing"
)

func TestRenderPlist(t *testing.T) {
	out, err := renderPlist("/Users/me/go/bin/commandem", "/Users/me/Library/Logs/commandem-daemon.log")
	if err != nil {
		t.Fatalf("renderPlist: %v", err)
	}
	s := string(out)

	// Must begin with a literal XML declaration. Regression guard: rendering
	// the plist through html/template (instead of text/template) escapes the
	// `<?xml` processing instruction to `&lt;?xml`, producing a plist launchd
	// silently refuses to load. xml.Unmarshal into struct{} is too lenient to
	// notice the escaped prefix, so assert on the raw bytes.
	if !strings.HasPrefix(s, "<?xml version=") {
		t.Fatalf("plist must start with a literal <?xml declaration, got: %.20q", s)
	}

	// Must be well-formed XML — a malformed plist means launchd
	// silently refuses to load the daemon.
	if err := xml.Unmarshal(out, new(struct{})); err != nil {
		t.Fatalf("rendered plist is not well-formed XML: %v", err)
	}

	for _, want := range []string{
		"<string>" + Label + "</string>",
		"<string>/Users/me/go/bin/commandem</string>",
		"<string>daemon</string>",
		"<string>/Users/me/Library/Logs/commandem-daemon.log</string>",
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
	out, err := renderPlist("/bin/commandem", "/var/log/p.log")
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	binIdx := strings.Index(s, "<string>/bin/commandem</string>")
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

func TestRenderPlist_ClaudeCheckIsIntervalTimer(t *testing.T) {
	p, err := renderPlistAgent(claudeCheckSpec(3600), "/b/polaris", "/l/cc.log")
	if err != nil {
		t.Fatal(err)
	}
	if err := xml.Unmarshal(p, new(struct{})); err != nil {
		t.Fatalf("claude-check plist not well-formed: %v", err)
	}
	s := string(p)
	for _, want := range []string{
		"<string>" + ClaudeCheckLabel + "</string>",
		"<string>claude-check</string>", "<string>--notify</string>",
		"<key>StartInterval</key>", "<integer>3600</integer>",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("claude-check plist missing %q\n%s", want, s)
		}
	}
	// The existing loop agents must NOT gain a StartInterval.
	if d, _ := renderPlistAgent(daemonSpec(), "/b/polaris", "/l/d.log"); strings.Contains(string(d), "StartInterval") {
		t.Error("daemon plist should not have a StartInterval")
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

func TestParsePositiveInt(t *testing.T) {
	tests := []struct {
		input   string
		want    int
		wantErr bool
	}{
		{"0", 0, false},
		{"1", 1, false},
		{"12345", 12345, false},
		{"99999", 99999, false},
		{"", 0, true},
		{"abc", 0, true},
		{"-1", 0, true},
		{"12.3", 0, true},
		{"12 34", 0, true},
	}
	for _, tc := range tests {
		t.Run(tc.input, func(t *testing.T) {
			got, err := parsePositiveInt(tc.input)
			if tc.wantErr {
				if err == nil {
					t.Errorf("parsePositiveInt(%q) = %d, want error", tc.input, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("parsePositiveInt(%q) unexpected error: %v", tc.input, err)
			}
			if got != tc.want {
				t.Errorf("parsePositiveInt(%q) = %d, want %d", tc.input, got, tc.want)
			}
		})
	}
}

func TestDaemonSpec(t *testing.T) {
	s := daemonSpec()
	if s.Label != Label {
		t.Errorf("Label = %q, want %q", s.Label, Label)
	}
	if len(s.Args) != 1 || s.Args[0] != "daemon" {
		t.Errorf("Args = %v, want [daemon]", s.Args)
	}
	if !s.KeepAlive {
		t.Error("daemon KeepAlive must be true")
	}
	if s.LogBase != "commandem-daemon.log" {
		t.Errorf("LogBase = %q, want commandem-daemon.log", s.LogBase)
	}
}

func TestRunnerSpec(t *testing.T) {
	t.Run("no extra args", func(t *testing.T) {
		s := runnerSpec(nil)
		if s.Label != RunnerLabel {
			t.Errorf("Label = %q, want %q", s.Label, RunnerLabel)
		}
		if s.KeepAlive {
			t.Error("runner KeepAlive must be false")
		}
		if s.LogBase != "commandem-runner.log" {
			t.Errorf("LogBase = %q, want commandem-runner.log", s.LogBase)
		}
		// Must always include runner + --from-launchd.
		if len(s.Args) < 2 || s.Args[0] != "runner" || s.Args[1] != "--from-launchd" {
			t.Errorf("Args = %v, want [runner --from-launchd ...]", s.Args)
		}
	})

	t.Run("with extra args", func(t *testing.T) {
		s := runnerSpec([]string{"--interval", "5m", "--budget-runs", "3"})
		// --from-launchd is always present, extra args follow.
		want := []string{"runner", "--from-launchd", "--interval", "5m", "--budget-runs", "3"}
		if len(s.Args) != len(want) {
			t.Fatalf("Args len = %d, want %d: %v", len(s.Args), len(want), s.Args)
		}
		for i, w := range want {
			if s.Args[i] != w {
				t.Errorf("Args[%d] = %q, want %q", i, s.Args[i], w)
			}
		}
	})
}

func TestLabelsAreDistinct(t *testing.T) {
	if Label == RunnerLabel {
		t.Fatal("daemon and runner labels must be distinct")
	}
	// Both should use the reverse-domain convention.
	for _, l := range []string{Label, RunnerLabel} {
		if !strings.HasPrefix(l, "com.scarcrux.commandem.") {
			t.Errorf("label %q does not follow reverse-domain convention", l)
		}
	}
}

func TestRenderPlistAgent_EmptyArgs(t *testing.T) {
	// A spec with no args should still produce valid XML with an
	// empty ProgramArguments beyond the binary path.
	spec := agentSpec{Label: "test.label", LogBase: "test.log", KeepAlive: false}
	out, err := renderPlistAgent(spec, "/usr/bin/test", "/var/log/test.log")
	if err != nil {
		t.Fatalf("renderPlistAgent: %v", err)
	}
	if err := xml.Unmarshal(out, new(struct{})); err != nil {
		t.Fatalf("not well-formed XML: %v", err)
	}
	s := string(out)
	if !strings.Contains(s, "<string>test.label</string>") {
		t.Error("missing label in output")
	}
	if !strings.Contains(s, "<string>/usr/bin/test</string>") {
		t.Error("missing binary path in output")
	}
}

func TestRenderPlistAgent_MultipleExtraArgs(t *testing.T) {
	spec := runnerSpec([]string{"--auto-execute", "--interval", "10m"})
	out, err := renderPlistAgent(spec, "/bin/commandem", "/log/r.log")
	if err != nil {
		t.Fatal(err)
	}
	if err := xml.Unmarshal(out, new(struct{})); err != nil {
		t.Fatalf("not well-formed XML: %v", err)
	}
	s := string(out)
	for _, want := range []string{
		"<string>runner</string>",
		"<string>--from-launchd</string>",
		"<string>--auto-execute</string>",
		"<string>--interval</string>",
		"<string>10m</string>",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in rendered plist", want)
		}
	}
}

func TestRenderPlistAgent_EnvironmentVariables(t *testing.T) {
	// The plist template includes PATH in EnvironmentVariables so the
	// daemon can find git, gh, etc. Verify it's present.
	out, err := renderPlist("/bin/commandem", "/log/d.log")
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	if !strings.Contains(s, "<key>EnvironmentVariables</key>") {
		t.Error("missing EnvironmentVariables key")
	}
	if !strings.Contains(s, "<key>PATH</key>") {
		t.Error("missing PATH key in EnvironmentVariables")
	}
	// Must include /opt/homebrew/bin for Apple Silicon.
	if !strings.Contains(s, "/opt/homebrew/bin") {
		t.Error("PATH missing /opt/homebrew/bin (needed on Apple Silicon)")
	}
}

func TestRenderPlistAgent_KeepAliveBranch(t *testing.T) {
	// Explicit test of the KeepAlive template branch for both values.
	tests := []struct {
		name      string
		keepAlive bool
		want      string
	}{
		{"true", true, "<true/>"},
		{"false", false, "<false/>"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			spec := agentSpec{Label: "test", KeepAlive: tc.keepAlive}
			out, err := renderPlistAgent(spec, "/bin/x", "/log/x.log")
			if err != nil {
				t.Fatal(err)
			}
			s := string(out)
			keepAliveSection := "<key>KeepAlive</key>\n    " + tc.want
			if !strings.Contains(s, keepAliveSection) {
				t.Errorf("KeepAlive section missing %q:\n%s", tc.want, s)
			}
		})
	}
}

// LabelPrefix honors COMMANDEM_LABEL_PREFIX and falls back to the default;
// every job label derives from that single prefix (no copy-pasted literal).
func TestLabelPrefixOverride(t *testing.T) {
	t.Setenv("COMMANDEM_LABEL_PREFIX", "")
	if got := LabelPrefix(); got != defaultLabelPrefix {
		t.Errorf("default LabelPrefix() = %q, want %q", got, defaultLabelPrefix)
	}
	t.Setenv("COMMANDEM_LABEL_PREFIX", "com.example.pol")
	if got := LabelPrefix(); got != "com.example.pol" {
		t.Errorf("overridden LabelPrefix() = %q, want com.example.pol", got)
	}
}

func TestLabelsShareDefaultPrefix(t *testing.T) {
	for _, l := range []string{Label, RunnerLabel, NotifyLabel, SlackLabel, ClaudeCheckLabel, LinksLabel} {
		if !strings.HasPrefix(l, defaultLabelPrefix+".") {
			t.Errorf("label %q does not derive from the default prefix %q", l, defaultLabelPrefix)
		}
	}
}
