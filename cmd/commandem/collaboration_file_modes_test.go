package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
)

func TestCollaborationFileModesCobraCatalogIsAdditiveAndReadOnly(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "absent-support"))
	code, out := execVerb(t, "sync", "collaboration", "--json")
	if code != 0 {
		t.Fatalf("catalog exit=%d output=%s", code, out)
	}
	var response collaborationSyncResponse
	if err := json.Unmarshal([]byte(out), &response); err != nil {
		t.Fatalf("decode catalog: %v", err)
	}
	if response.SchemaVersion != collabsync.CollaborationSurfaceSchemaVersion || response.Action != collabsync.SurfaceContract || response.CollaborationSync == nil {
		t.Fatalf("catalog changed its existing envelope: %+v", response)
	}
	snapshot := *response.CollaborationSync
	if err := collabsync.ValidateCollaborationSurface(snapshot); err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Adapters) != 4 {
		t.Fatalf("implemented static catalog count=%d; expected four", len(snapshot.Adapters))
	}
	var local *collabsync.AdapterRecord
	for i := range snapshot.Adapters {
		adapter := &snapshot.Adapters[i]
		switch adapter.ID {
		case collabsync.LocalMarkdownProvider:
			local = adapter
		case "adversarial_fake":
			if len(adapter.FileModes) != 0 || adapter.Status != collabsync.AdapterTestOnly || !adapter.TestOnly {
				t.Fatalf("file modes changed the test-only adapter: %+v", adapter)
			}
		case collabsync.GenericGitProvider, collabsync.WebDAVManagedFilesProvider:
			if len(adapter.FileModes) != 0 || adapter.Status != collabsync.AdapterReference || adapter.TestOnly || !adapter.Network {
				t.Fatalf("network reference invented file modes or support posture: %+v", adapter)
			}
			expected := collabsync.GitAdapterCapabilities()
			if adapter.ID == collabsync.WebDAVManagedFilesProvider {
				expected = collabsync.WebDAVManagedFilesCapabilities()
			}
			if !reflect.DeepEqual(adapter.Capabilities, expected) || len(adapter.Limitations) == 0 {
				t.Fatal("actual catalog lost reference capabilities or limitations")
			}
			t.Logf("actual Cobra reference provider=%s status=%s evidence=%s", adapter.ID, adapter.Status, adapter.Capabilities.EvidenceRevision)
		default:
			t.Fatalf("unimplemented provider advertised: %s", adapter.ID)
		}
	}
	if local == nil || local.Status != collabsync.AdapterReference || local.Network || local.TestOnly || local.Credential != "none" || !reflect.DeepEqual(local.Capabilities, collabsync.LocalMarkdownCapabilities()) {
		t.Fatalf("file modes changed Local Markdown's support evidence: %+v", local)
	}
	modes := map[string]collabsync.AdapterFileModeRecord{}
	for _, mode := range local.FileModes {
		if _, exists := modes[mode.ID]; exists {
			t.Fatalf("duplicate catalog mode %q", mode.ID)
		}
		if mode.Transport != local.ID || mode.Label == "" || mode.Scope == "" || mode.Conformance == "" || len(mode.Limitations) == 0 {
			t.Fatalf("catalog mode lacks its transport or evidence boundary: %+v", mode)
		}
		modes[mode.ID] = mode
	}
	if len(modes) != 2 || modes["directory"].ID == "" || modes["obsidian_vault"].ID == "" {
		t.Fatalf("implemented file modes missing from the actual command: %+v", modes)
	}

	// Decode through the pre-file-modes consumer shape as well. Unknown
	// metadata must leave its provider identity and capability evidence intact.
	var legacy struct {
		SchemaVersion int `json:"schema_version"`
		Collaboration struct {
			Adapters []struct {
				ID           string                   `json:"id"`
				Label        string                   `json:"label"`
				Status       collabsync.AdapterStatus `json:"status"`
				Network      bool                     `json:"network"`
				TestOnly     bool                     `json:"test_only"`
				Credential   string                   `json:"credential"`
				Capabilities collabsync.Capabilities  `json:"capabilities"`
			} `json:"adapters"`
		} `json:"collaboration_sync"`
	}
	if err := json.Unmarshal([]byte(out), &legacy); err != nil || legacy.SchemaVersion != collabsync.CollaborationSurfaceSchemaVersion || len(legacy.Collaboration.Adapters) != 4 {
		t.Fatalf("legacy catalog decoder failed: %+v error=%v", legacy, err)
	}
	for _, adapter := range legacy.Collaboration.Adapters {
		if adapter.ID == collabsync.LocalMarkdownProvider && (adapter.Label != "Local Markdown" || adapter.Status != collabsync.AdapterReference || adapter.Network || adapter.TestOnly || adapter.Credential != "none" || !reflect.DeepEqual(adapter.Capabilities, collabsync.LocalMarkdownCapabilities())) {
			t.Fatalf("legacy decoder lost transport evidence: %+v", adapter)
		}
	}
	if snapshot.Bindings == nil || snapshot.Operations == nil || snapshot.Inbox == nil || snapshot.Health == nil || snapshot.Conflicts == nil || snapshot.Receipts == nil || snapshot.Tombstones == nil {
		t.Fatal("empty runtime collections must remain arrays")
	}
	code, second := execVerb(t, "sync", "collaboration", "--json")
	if code != 0 || second != out {
		t.Fatalf("repeated read changed static catalog: exit=%d", code)
	}
	entries, err := os.ReadDir(home)
	if err != nil || len(entries) != 0 {
		t.Fatalf("catalog read created local state: entries=%v error=%v", entries, err)
	}
}
