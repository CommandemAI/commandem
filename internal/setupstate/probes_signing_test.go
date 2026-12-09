package setupstate

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Canaries stand in for a certificate's common name and SHA-1. Neither may
// ever reach the evidence (names redacted, roadmap 778 G9).
const (
	signingNameCanary = "Developer ID Application: PRIVATE_NAME_CANARY (TEAMCANARY)"
	signingHashCanary = "0123456789ABCDEF0123456789ABCDEF01234567"
)

func signingListing(n int) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		b.WriteString("  ")
		b.WriteString(string(rune('0' + i)))
		b.WriteString(") " + signingHashCanary + " \"" + signingNameCanary + "\"\n")
	}
	word := "identities"
	if n == 1 {
		word = "identity"
	}
	b.WriteString("     " + string(rune('0'+n)) + " valid " + word + " found\n")
	return b.String()
}

func TestParseSigningIdentities(t *testing.T) {
	for _, tc := range []struct {
		name, in, state, reason string
		count                   int
	}{
		{"two", signingListing(2), "ok", "signing_identity_found", 2},
		{"one", signingListing(1), "ok", "signing_identity_found", 1},
		{"none", "     0 valid identities found\n", "needs_attention", "signing_identity_missing", 0},
		{"count_disagrees_with_rows", "  1) " + signingHashCanary + " \"x\"\n     3 valid identities found\n", "unknown", "signing_status_invalid", 0},
		{"no_summary", "  1) " + signingHashCanary + " \"x\"\n", "unknown", "signing_status_invalid", 0},
		{"empty", "", "unknown", "signing_status_invalid", 0},
		{"garbage", "security: SecKeychainSearchCopyNext: error\n", "unknown", "signing_status_invalid", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseSigningIdentities([]byte(tc.in))
			if got.State != tc.state || got.Reason != tc.reason || got.Count != tc.count {
				t.Fatalf("got %+v, want state=%s reason=%s count=%d", got, tc.state, tc.reason, tc.count)
			}
			blob, _ := json.Marshal(got)
			if strings.Contains(string(blob), "CANARY") || strings.Contains(string(blob), signingHashCanary) {
				t.Fatalf("evidence leaks an identity: %s", blob)
			}
		})
	}
}

func TestSigningProbeRunnerRunsOnlyFindIdentity(t *testing.T) {
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "args")
	bin := filepath.Join(dir, "security")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + argsFile + "\ncat <<'EOF'\n" + signingListing(2) + "EOF\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	got := SigningProbeRunner{Binary: bin, Env: []string{}}.Probe(context.Background())
	if got.State != "ok" || got.Count != 2 {
		t.Fatalf("got %+v", got)
	}
	args, _ := os.ReadFile(argsFile)
	if strings.Join(strings.Fields(string(args)), " ") != "find-identity -v -p codesigning" {
		t.Fatalf("probe ran %q, want only find-identity -v -p codesigning", args)
	}
	// Control: a relative binary or nil environment never spawns anything.
	if got := (SigningProbeRunner{Binary: "security", Env: []string{}}).Probe(context.Background()); got.Reason != "signing_probe_unavailable" {
		t.Fatalf("relative binary: %+v", got)
	}
	if got := (SigningProbeRunner{Binary: bin}).Probe(context.Background()); got.Reason != "signing_probe_unavailable" {
		t.Fatalf("nil env: %+v", got)
	}
	// A failing process with no parseable listing is a probe failure.
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho boom >&2\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if got := (SigningProbeRunner{Binary: bin, Env: []string{}}).Probe(context.Background()); got.Reason != "signing_probe_failed" {
		t.Fatalf("failing process: %+v", got)
	}
}
