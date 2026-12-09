package launcher

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func contains(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

func noEnv(string) string { return "" }

func TestCredentialDenialsDenyOtherEnginesNotOwn(t *testing.T) {
	home := t.TempDir()
	got := CredentialDenials("codex", home, noEnv)
	if !contains(got, filepath.Join(home, ".claude", ".credentials.json")) {
		t.Fatalf("claude credentials not denied for codex: %v", got)
	}
	if !contains(got, filepath.Join(home, ".gemini", "oauth_creds.json")) {
		t.Fatalf("gemini credentials not denied for codex: %v", got)
	}
	if contains(got, filepath.Join(home, ".codex", "auth.json")) {
		t.Fatalf("own account auth must stay readable: %v", got)
	}
	own := CredentialDenials("claude", home, noEnv)
	if contains(own, filepath.Join(home, ".claude", ".credentials.json")) {
		t.Fatalf("claude must read its own credentials: %v", own)
	}
	if !contains(own, filepath.Join(home, ".codex", "auth.json")) {
		t.Fatalf("codex auth not denied for claude: %v", own)
	}
}

func TestCredentialDenialsHonorEngineHomeOverride(t *testing.T) {
	home := t.TempDir()
	alt := filepath.Join(t.TempDir(), "codexhome")
	got := CredentialDenials("claude", home, func(k string) string {
		if k == "CODEX_HOME" {
			return alt
		}
		return ""
	})
	if !contains(got, filepath.Join(alt, "auth.json")) {
		t.Fatalf("CODEX_HOME auth.json not denied: %v", got)
	}
}

func TestCredentialDenialsUnknownOwnExemptsNothing(t *testing.T) {
	home := t.TempDir()
	got := CredentialDenials("mystery", home, noEnv)
	for _, want := range []string{
		filepath.Join(home, ".claude", ".credentials.json"),
		filepath.Join(home, ".codex", "auth.json"),
		filepath.Join(home, ".gemini", "oauth_creds.json"),
	} {
		if !contains(got, want) {
			t.Errorf("unknown engine must not exempt %s: %v", want, got)
		}
	}
}

func TestSupportDenialsKeepGrantsButNeverSecrets(t *testing.T) {
	support := t.TempDir()
	for _, n := range []string{"lanes", "notes", "chats", "admin.tok", "apns", "android-signing", "approvals", "policy.toml", "other"} {
		if err := os.MkdirAll(filepath.Join(support, n), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	got, err := SupportDenials(support, []string{filepath.Join(support, "lanes"), filepath.Join(support, "approvals")})
	if err != nil {
		t.Fatal(err)
	}
	if contains(got, filepath.Join(support, "lanes")) {
		t.Errorf("granted store was denied: %v", got)
	}
	for _, n := range []string{"notes", "chats", "other", "admin.tok", "apns", "android-signing", "approvals", "policy.toml"} {
		if !contains(got, filepath.Join(support, n)) {
			t.Errorf("%s must be denied (secrets override grants): %v", n, got)
		}
	}
}

func TestSupportDenialsRefuseBadInput(t *testing.T) {
	support := t.TempDir()
	if _, err := SupportDenials(support, []string{"/etc"}); err == nil {
		t.Fatal("grant outside the support root must be refused")
	}
	if _, err := SupportDenials("relative/dir", nil); err == nil {
		t.Fatal("relative support root must be refused")
	}
	if _, err := SupportDenials(support, []string{support}); err == nil {
		t.Fatal("granting the whole root must be refused")
	}
}

func TestSupportDenialsMissingRootIsEmpty(t *testing.T) {
	got, err := SupportDenials(filepath.Join(t.TempDir(), "absent"), nil)
	if err != nil || len(got) != 0 {
		t.Fatalf("got %v, %v", got, err)
	}
}

var _ = strings.Contains
