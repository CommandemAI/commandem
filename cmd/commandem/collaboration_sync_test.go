package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
)

func TestCollaborationSyncJSONExposesVersionedProviderNeutralContractWithoutWriting(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	code, out := execVerb(t, "sync", "collaboration", "--json")
	if code != 0 {
		t.Fatalf("exit=%d output=%s", code, out)
	}
	var response collaborationSyncResponse
	if err := json.Unmarshal([]byte(out), &response); err != nil {
		t.Fatalf("decode response: %v\n%s", err, out)
	}
	if response.SchemaVersion != collabsync.CollaborationSurfaceSchemaVersion || response.Action != collabsync.SurfaceContract || response.CollaborationSync == nil {
		t.Fatalf("response=%+v", response)
	}
	if err := collabsync.ValidateCollaborationSurface(*response.CollaborationSync); err != nil {
		t.Fatal(err)
	}
	if response.CollaborationSync.Bindings == nil || response.CollaborationSync.Operations == nil || response.CollaborationSync.Inbox == nil || response.CollaborationSync.Health == nil || response.CollaborationSync.Conflicts == nil || response.CollaborationSync.Receipts == nil || response.CollaborationSync.Tombstones == nil {
		t.Fatalf("empty runtime collections must remain arrays: %s", out)
	}
	entries, err := os.ReadDir(home)
	if err != nil || len(entries) != 0 {
		t.Fatalf("read-only contract created state: entries=%v err=%v", entries, err)
	}
}

func TestCollaborationSyncTextNamesReferenceAndTestOnlyBoundaries(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	code, out := execVerb(t, "sync", "collaboration")
	if code != 0 {
		t.Fatalf("exit=%d output=%s", code, out)
	}
	for _, want := range []string{"Collaboration Sync contract", "local_markdown", "reference", "adversarial_fake", "test only", "network=false"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in %s", want, out)
		}
	}
}
