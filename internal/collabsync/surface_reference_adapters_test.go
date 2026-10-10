package collabsync

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestCollaborationCatalogIncludesImplementedNetworkReferences(t *testing.T) {
	snapshot := CollaborationContractSnapshot()
	if err := ValidateCollaborationSurface(snapshot); err != nil {
		t.Fatal(err)
	}
	for provider, expected := range map[string]Capabilities{
		GenericGitProvider:         GitAdapterCapabilities(),
		WebDAVManagedFilesProvider: WebDAVManagedFilesCapabilities(),
	} {
		t.Run(provider, func(t *testing.T) {
			var found []AdapterRecord
			for _, record := range snapshot.Adapters {
				if record.ID == provider {
					found = append(found, record)
				}
			}
			if len(found) != 1 {
				t.Fatalf("implemented reference %s count=%d; expected exactly one", provider, len(found))
			}
			record := found[0]
			if !reflect.DeepEqual(record.Capabilities, expected) {
				t.Fatal("catalog drifted from the production descriptor")
			}
			if record.Status != AdapterReference || !record.Network || record.TestOnly || len(record.FileModes) != 0 || record.Credential == "" || record.Credential == "none" {
				t.Fatalf("reference transport posture is dishonest: %+v", record)
			}
			limits := strings.Join(record.Limitations, "\n")
			for _, fragment := range []string{"setup", "live", "not verified", "ancestry"} {
				if !strings.Contains(limits, fragment) {
					t.Fatalf("missing %q boundary in %s", fragment, limits)
				}
			}
			if provider == WebDAVManagedFilesProvider {
				for _, fragment := range []string{"Nextcloud", "discovery", "ACL", "delayed", "concurrent local writers", "synchronization tokens"} {
					if !strings.Contains(limits, fragment) {
						t.Fatalf("missing WebDAV boundary %q", fragment)
					}
				}
			}
			t.Logf("delivered provider=%s evidence=%s status=%s", provider, record.Capabilities.EvidenceRevision, record.Status)
		})
	}
}

func TestCollaborationCatalogReferencesDoNotConfigureRuntime(t *testing.T) {
	contract := CollaborationContractSnapshot()
	snapshot, err := CollaborationSurfaceFromState(OperationsState{SchemaVersion: OperationsStoreSchemaVersion}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Bindings)+len(snapshot.Health)+len(snapshot.Operations)+len(snapshot.Inbox)+len(snapshot.Conflicts)+len(snapshot.Receipts)+len(snapshot.Tombstones) != 0 {
		t.Fatal("static references synthesized configured runtime state")
	}
	for _, record := range snapshot.Adapters {
		var expected *AdapterRecord
		for i := range contract.Adapters {
			if contract.Adapters[i].ID == record.ID {
				expected = &contract.Adapters[i]
			}
		}
		if expected == nil || !reflect.DeepEqual(record, *expected) {
			t.Fatalf("runtime projection changed reference %s", record.ID)
		}
	}
	if len(snapshot.Adapters) != len(contract.Adapters) {
		t.Fatal("runtime projection dropped static references")
	}
}

func TestCollaborationCatalogReferenceCapabilitiesAreNotSharedMutableState(t *testing.T) {
	first := CollaborationContractSnapshot()
	for i := range first.Adapters {
		if first.Adapters[i].ID == GenericGitProvider || first.Adapters[i].ID == WebDAVManagedFilesProvider {
			first.Adapters[i].Capabilities.Resources[ArtifactNote] = ResourceCapability{}
			first.Adapters[i].Limitations[0] = "mutated caller snapshot"
		}
	}
	for _, record := range CollaborationContractSnapshot().Adapters {
		switch record.ID {
		case GenericGitProvider:
			if !reflect.DeepEqual(record.Capabilities, GitAdapterCapabilities()) {
				t.Fatal("caller mutation contaminated Git descriptor")
			}
		case WebDAVManagedFilesProvider:
			if !reflect.DeepEqual(record.Capabilities, WebDAVManagedFilesCapabilities()) {
				t.Fatal("caller mutation contaminated WebDAV descriptor")
			}
		}
		if strings.Contains(strings.Join(record.Limitations, "\n"), "mutated caller snapshot") {
			t.Fatal("caller mutation contaminated reference limitations")
		}
	}
}
