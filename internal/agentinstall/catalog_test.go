package agentinstall

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/clitracking"
)

// The catalog must not invent package names: every npm entry has to agree
// with the package the CLI tracker already reads release metadata from.
func TestCatalogNPMPackagesMatchTracker(t *testing.T) {
	seen := map[string]bool{}
	for _, e := range Catalog() {
		if seen[e.ID] || e.ID == "" || e.Label == "" || e.Binary == "" || e.DocsURL == "" || e.Support == "" || e.SupportNote == "" {
			t.Fatalf("incomplete or duplicate entry %q", e.ID)
		}
		seen[e.ID] = true
		switch e.Method {
		case MethodNPM:
			target, ok := clitracking.Lookup(e.ID)
			if !ok || target.LatestSource.Package != e.NPMPackage || target.LatestSource.Kind != clitracking.SourceNPM || target.Binary != e.Binary {
				t.Fatalf("%s npm entry disagrees with the tracker", e.ID)
			}
		case MethodScript:
			if !strings.HasPrefix(e.ScriptURL, "https://") || e.ExpectedHomeBinary == "" {
				t.Fatalf("%s script entry incomplete", e.ID)
			}
		case MethodManual:
			if e.ManualHint == "" {
				t.Fatalf("%s manual entry has no hint", e.ID)
			}
		default:
			t.Fatalf("%s has unknown method", e.ID)
		}
	}
	grok, _ := Lookup("grok")
	if grok.NPMPublisher != "xai-security" || grok.Support != SupportExperimental {
		t.Fatal("grok entry changed")
	}
	muse, _ := Lookup("MUSE")
	if muse.ScriptURL != "https://dev.meta.ai/install.sh" || !reflect.DeepEqual(muse.ScriptEnv, []string{"MUSE_NO_MODIFY_PATH=1"}) || muse.Support != SupportExperimental {
		t.Fatal("muse entry changed")
	}
}

func TestVersionAndArgvAreStrict(t *testing.T) {
	for _, bad := range []string{"", "latest", "1.0.0;rm", "1.0 0", "$(x)", "-1"} {
		if ValidVersion(bad) {
			t.Fatalf("accepted %q", bad)
		}
	}
	if !ValidVersion("1.0.109") || !ValidVersion("2.0.0-beta.1+b3") {
		t.Fatal("rejected a real version")
	}
	got := NPMInstallArgv("/p/bin/npm", "/p", "@github/copilot", "1.0.109")
	want := []string{"/p/bin/npm", "install", "--global", "--prefix", "/p", "@github/copilot@1.0.109"}
	if !reflect.DeepEqual(got, want) {
		t.Fatal(got)
	}
}

func TestPublisherNote(t *testing.T) {
	if !strings.Contains(PublisherNote("xai-security", "someone-else"), "WARNING") {
		t.Fatal("mismatch not flagged")
	}
	if strings.Contains(PublisherNote("xai-security", "XAI-Security"), "WARNING") {
		t.Fatal("match flagged")
	}
}

func TestFetchReleaseAndDownload(t *testing.T) {
	body := "#!/bin/sh\necho fake\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/pkg/latest":
			_, _ = w.Write([]byte(`{"version":"3.1.4","_npmUser":{"name":"xai-security"}}`))
		case "/bad/latest":
			_, _ = w.Write([]byte(`{"version":"latest; rm -rf"}`))
		case "/install.sh":
			_, _ = w.Write([]byte(body))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	rel, err := FetchRelease(context.Background(), srv.URL+"/pkg/latest", true)
	if err != nil || rel.Version != "3.1.4" || rel.Publisher != "xai-security" {
		t.Fatal(rel, err)
	}
	if _, err := FetchRelease(context.Background(), srv.URL+"/bad/latest", true); err == nil {
		t.Fatal("hostile version accepted")
	}
	if _, err := FetchRelease(context.Background(), srv.URL+"/pkg/latest", false); err == nil {
		t.Fatal("plain http accepted without override")
	}
	s, err := DownloadScript(context.Background(), srv.URL+"/install.sh", true)
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(s.Dir)
	sum := sha256.Sum256([]byte(body))
	if s.Size != int64(len(body)) || s.SHA256 != hex.EncodeToString(sum[:]) {
		t.Fatal(s)
	}
	if _, err := DownloadScript(context.Background(), srv.URL+"/missing", true); err == nil {
		t.Fatal("404 accepted")
	}
}

func TestOwningNPMKeepsUnresolvedPrefix(t *testing.T) {
	npm, prefix, err := OwningNPM(func(string) (string, error) { return "/opt/homebrew/bin/npm", nil })
	if err != nil || npm != "/opt/homebrew/bin/npm" || prefix != "/opt/homebrew" {
		t.Fatal(npm, prefix, err)
	}
	if _, _, err := OwningNPM(func(string) (string, error) { return "npm", nil }); err == nil {
		t.Fatal("relative npm accepted")
	}
}

// Antigravity installs through the vendor's no-sudo user-prefix script, and the
// plan must be able to say that script edits the shell profile.
func TestAntigravityIsAUserPrefixScriptThatEditsTheShellProfile(t *testing.T) {
	e, ok := Lookup("antigravity")
	if !ok {
		t.Fatal("antigravity missing from the catalog")
	}
	if e.Method != MethodScript {
		t.Fatalf("antigravity method = %q, want script", e.Method)
	}
	if e.ScriptURL != "https://antigravity.google/cli/install.sh" {
		t.Fatalf("script url = %q", e.ScriptURL)
	}
	if !e.ScriptReviewed() || e.ScriptSHA256 != "62966c07365423bd4dc209355060744058fb30d60f5323e2d360e39de64e5042" {
		t.Fatalf("antigravity script pin = %q, want the reviewed 2026-12-09 hash", e.ScriptSHA256)
	}
	if e.ExpectedHomeBinary != ".local/bin/agy" {
		t.Fatalf("expected binary = %q", e.ExpectedHomeBinary)
	}
	if !e.EditsShellProfile {
		t.Fatal("the vendor script edits the shell profile; the entry must say so")
	}
	if strings.Contains(strings.ToLower(e.ManualHint+e.ScriptURL), "sudo") {
		t.Fatal("entry mentions sudo")
	}
	muse, _ := Lookup("muse")
	if muse.EditsShellProfile {
		t.Fatal("muse is told not to modify PATH; it must not claim a profile edit")
	}
}

func TestShellProfileNamesTheFileTheScriptWouldEdit(t *testing.T) {
	cases := []struct{ shell, want string }{
		{"/bin/zsh", "~/.zshrc"},
		{"/opt/homebrew/bin/zsh", "~/.zshrc"},
		{"/bin/bash", "~/.bash_profile"},
		{"/usr/local/bin/fish", "~/.config/fish/config.fish"},
		{"", "your shell profile"},
		{"/bin/tcsh", "your shell profile"},
	}
	for _, c := range cases {
		if got := ShellProfile(c.shell); got != c.want {
			t.Errorf("ShellProfile(%q) = %q, want %q", c.shell, got, c.want)
		}
	}
}
