package privacygate

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeManifest(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "commandem.toml"), []byte("name = \"fixture\"\n"+body), 0600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestCheckBlocksBeforeCredentialEgressWithoutLeakingValue(t *testing.T) {
	secret := "AKIA" + strings.Repeat("7", 16)
	_, err := Check(Request{WorkingDir: t.TempDir(), Provider: "claude", Prompt: "token=" + secret, Unattended: true, OpaqueWorkspace: true})
	var refusal *Refusal
	if !errors.As(err, &refusal) {
		t.Fatalf("expected refusal, got %v", err)
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatal("refusal leaked matched credential")
	}
	if refusal.Result.Decision.FindingCount != 1 || refusal.AckRequired {
		t.Fatalf("unexpected refusal: %+v", refusal)
	}
}

func TestCheckRequiresHumanAckButNeverAcceptsUnattendedAck(t *testing.T) {
	dir := writeManifest(t, "[privacy]\ncategories = [\"customer_data\"]\n")
	for _, tc := range []struct {
		name, provider                    string
		unattended, acknowledged, allowed bool
	}{
		{name: "interactive review", provider: "local", acknowledged: false},
		{name: "interactive acknowledged", provider: "local", acknowledged: true, allowed: true},
		{name: "unattended cannot ack", provider: "local", unattended: true, acknowledged: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Check(Request{WorkingDir: dir, Provider: tc.provider, Unattended: tc.unattended, Acknowledged: tc.acknowledged})
			if (err == nil) != tc.allowed {
				t.Fatalf("allowed=%v err=%v", tc.allowed, err)
			}
		})
	}
}

func TestOpaqueRestrictedWorkspaceRequiresVerifiedPosture(t *testing.T) {
	dir := writeManifest(t, "[privacy]\nclassification = \"restricted\"\nrestricted_paths = [\"private/**\"]\n")
	result, err := Check(Request{WorkingDir: dir, Provider: "local", OpaqueWorkspace: true})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Scan.RestrictedContext || result.Decision.Decision != "allow" {
		t.Fatalf("unexpected result: %+v", result)
	}
}
