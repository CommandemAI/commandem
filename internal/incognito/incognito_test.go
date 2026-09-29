package incognito

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProviderSupportIsConservative(t *testing.T) {
	if got := ProviderSupport("claude"); got.Level != "supported" || got.Evidence == "" {
		t.Fatalf("claude support = %+v", got)
	}
	for _, provider := range []string{"codex", "gemini", "local", "goose"} {
		if got := ProviderSupport(provider); got.Level != "unsupported" || got.Reason == "" {
			t.Fatalf("%s support = %+v, want explained unsupported", provider, got)
		}
	}
	if got := ProviderSupport("codex").Reason; !strings.Contains(got, "--ephemeral") || !strings.Contains(got, "cannot be resumed") {
		t.Fatalf("codex limitation not specific: %q", got)
	}
	if got := ProviderSupport("local").Reason; !strings.Contains(got, "JSONL") {
		t.Fatalf("local persistence not disclosed: %q", got)
	}
}

func TestEndAndPurgeDeletesOnlySessionRoot(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	session, err := Begin("claude")
	if err != nil {
		t.Fatal(err)
	}
	artifact := filepath.Join(session.AttachmentDir(), "image.png")
	if err := os.MkdirAll(filepath.Dir(artifact), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(artifact, []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "repository-change")
	if err := os.WriteFile(outside, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := session.EndAndPurge(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(session.Root()); !os.IsNotExist(err) {
		t.Fatalf("session root survived purge: %v", err)
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatalf("purge touched repository/outside file: %v", err)
	}
}

func TestRecoverAbandonedPurgesDeadOwnerAndKeepsLive(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	live, err := Begin("claude")
	if err != nil {
		t.Fatal(err)
	}
	defer live.EndAndPurge()
	deadRoot := filepath.Join(baseDir(), "dead-fixture")
	if err := os.MkdirAll(deadRoot, 0700); err != nil {
		t.Fatal(err)
	}
	entry := tombstone{SchemaVersion: 1, ID: "dead-fixture", Provider: "claude", PID: 1 << 30, State: "active"}
	data, _ := json.Marshal(entry)
	if err := os.WriteFile(filepath.Join(deadRoot, "tombstone.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	purged, err := RecoverAbandoned()
	if err != nil {
		t.Fatal(err)
	}
	if purged != 1 {
		t.Fatalf("purged = %d, want 1", purged)
	}
	if _, err := os.Stat(deadRoot); !os.IsNotExist(err) {
		t.Fatalf("dead root survived: %v", err)
	}
	if _, err := os.Stat(live.Root()); err != nil {
		t.Fatalf("live root was removed: %v", err)
	}
}
