package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/interactionevents"
)

func writeInstalledInfoFixture(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "Info.plist")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func installedInfoFixture() string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
<key>CFBundleDocumentTypes</key><array><dict><key>CommandemGitCommit</key><string>nested-shadow</string></dict></array>
<key>CFBundleShortVersionString</key><string>1.2.3</string>
<key>CFBundleVersion</key><string>45</string>
<key>CommandemGitCommit</key><string>abcdef01</string>
</dict></plist>`
}

func TestInstalledAppVerificationRequiresExactReleaseAndUsableStages(t *testing.T) {
	path := writeInstalledInfoFixture(t, installedInfoFixture())
	pending := verifyInstalledAppAt(path, interactionevents.Report{})
	if pending.Status != "pending_normal_launch" || pending.Release == nil || pending.Release.Revision != "abcdef01" {
		t.Fatalf("pending=%+v", pending)
	}
	if strings.Join(pending.MissingStages, ",") != "launched,launch_ready,first_usable" {
		t.Fatalf("pending missing=%v", pending.MissingStages)
	}

	other := interactionevents.AppReleaseMetrics{Version: "1.2.3", Build: "44", Revision: "abcdef01", Launches: 1, LaunchReady: 1, FirstUsable: 1}
	if got := verifyInstalledAppAt(path, interactionevents.Report{App: &interactionevents.AppMetrics{Releases: []interactionevents.AppReleaseMetrics{other}}}); got.Status != "pending_normal_launch" {
		t.Fatalf("different build verified: %+v", got)
	}

	exact := other
	exact.Build = "45"
	exact.FirstUsable = 0
	incomplete := verifyInstalledAppAt(path, interactionevents.Report{App: &interactionevents.AppMetrics{Releases: []interactionevents.AppReleaseMetrics{exact}}})
	if incomplete.Status != "incomplete" || strings.Join(incomplete.ObservedStages, ",") != "launched,launch_ready" || strings.Join(incomplete.MissingStages, ",") != "first_usable" {
		t.Fatalf("incomplete=%+v", incomplete)
	}
	exact.FirstUsable = 1
	verified := verifyInstalledAppAt(path, interactionevents.Report{App: &interactionevents.AppMetrics{Releases: []interactionevents.AppReleaseMetrics{exact}}})
	if verified.Status != "verified" || len(verified.MissingStages) != 0 || verified.Cohort == nil {
		t.Fatalf("verified=%+v", verified)
	}
}

func TestInstalledAppVerificationFailsClosedByClass(t *testing.T) {
	if got := verifyInstalledAppAt(filepath.Join(t.TempDir(), "missing.plist"), interactionevents.Report{}); got.Status != "unavailable" || got.FailureClass != "not_installed" {
		t.Fatalf("missing=%+v", got)
	}
	malformed := writeInstalledInfoFixture(t, "<plist><dict>")
	if got := verifyInstalledAppAt(malformed, interactionevents.Report{}); got.FailureClass != "invalid_plist" {
		t.Fatalf("malformed=%+v", got)
	}
	missing := writeInstalledInfoFixture(t, `<plist><dict><key>CFBundleVersion</key><string>45</string></dict></plist>`)
	if got := verifyInstalledAppAt(missing, interactionevents.Report{}); got.FailureClass != "missing_release_fields" {
		t.Fatalf("missing fields=%+v", got)
	}
}

func TestMetricsVerifyInstalledIsOneTapAndDoesNotLaunchApp(t *testing.T) {
	oldPath := installedCommandemInfoPath
	installedCommandemInfoPath = writeInstalledInfoFixture(t, installedInfoFixture())
	defer func() { installedCommandemInfoPath = oldPath }()
	t.Setenv("COMMANDEM_HOME", t.TempDir())

	code, stdout := execVerb(t, "metrics", "--verify-installed")
	if code != 1 || !strings.Contains(stdout, "pending normal launch") ||
		!strings.Contains(stdout, "does not open or restart Commandem") {
		t.Fatalf("code=%d output=%q", code, stdout)
	}
	if code, _ := execVerb(t, "metrics", "--verify-installed", "--family", "chat"); code != 2 {
		t.Fatalf("incompatible family code=%d", code)
	}
}
