package collabsync

import (
	"context"
	"encoding/json"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestCollaborationSurfaceFileModesPreserveTransportAndEvidence(t *testing.T) {
	snapshot := CollaborationContractSnapshot()
	if err := ValidateCollaborationSurface(snapshot); err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Adapters) != 4 {
		t.Fatalf("catalog must contain four implemented reference/test transports: %+v", snapshot.Adapters)
	}
	local := surfaceFileModeAdapter(t, &snapshot, LocalMarkdownProvider)
	if local.Status != AdapterReference || local.TestOnly || local.Network || local.Credential != "none" {
		t.Fatalf("file-mode metadata changed the reference transport posture: %+v", local)
	}
	if !reflect.DeepEqual(local.Capabilities, LocalMarkdownCapabilities()) {
		t.Fatal("file modes changed the transport's capabilities or evidence revision")
	}
	if local.Conformance != "reviewed outbox plus typed pull round trip" {
		t.Fatalf("file modes changed existing transport evidence: %q", local.Conformance)
	}
	if len(local.FileModes) != 2 {
		t.Fatalf("expected directory and vault namespaces: %+v", local.FileModes)
	}
	modes := map[string]AdapterFileModeRecord{}
	for _, mode := range local.FileModes {
		if mode.Transport != LocalMarkdownProvider {
			t.Fatalf("mode invented another transport: %+v", mode)
		}
		modes[mode.ID] = mode
	}
	directory, directoryOK := modes["directory"]
	vault, vaultOK := modes["obsidian_vault"]
	if !directoryOK || !vaultOK {
		t.Fatalf("implemented file namespaces are missing: %+v", modes)
	}
	for _, fragment := range []string{"notes/", "comments/"} {
		if !strings.Contains(directory.Scope, fragment) {
			t.Fatalf("directory scope omits %q: %q", fragment, directory.Scope)
		}
	}
	for _, fragment := range []string{"existing vault", "Commandem/notes", "Commandem/comments", "unrelated", "not imported or changed"} {
		if !strings.Contains(vault.Scope, fragment) {
			t.Fatalf("vault scope omits %q: %q", fragment, vault.Scope)
		}
	}
	for _, fragment := range []string{"synthetic", "not an Obsidian application round trip"} {
		if !strings.Contains(vault.Conformance, fragment) {
			t.Fatalf("vault evidence omits %q: %q", fragment, vault.Conformance)
		}
	}
	if fake := surfaceFileModeAdapter(t, &snapshot, "adversarial_fake"); len(fake.FileModes) != 0 {
		t.Fatalf("test fixture advertises a usable file namespace: %+v", fake.FileModes)
	}

	// Compare catalog claims with the real file constructors, rather than
	// accepting a second provider or stronger evidence from the new labels.
	directoryAdapter, err := NewLocalMarkdownAdapter(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	vaultRoot := obsidianFixture(t)
	inspection, err := InspectObsidianVault(vaultRoot)
	if err != nil {
		t.Fatal(err)
	}
	if inspection.Transport != vault.Transport || !reflect.DeepEqual(inspection.Limitations, vault.Limitations) {
		t.Fatalf("catalog drifted from production vault restrictions: mode=%+v inspection=%+v", vault, inspection)
	}
	vaultAdapter, err := NewObsidianVaultAdapter(vaultRoot)
	if err != nil {
		t.Fatal(err)
	}
	if vaultAdapter.Root() != inspection.ManagedDirectory {
		t.Fatalf("advertised bounded namespace differs from production: got %q want %q", vaultAdapter.Root(), inspection.ManagedDirectory)
	}
	connection := ConnectionRef{Provider: LocalMarkdownProvider, Account: "local-files", Profile: "file-mode-test"}
	for name, adapter := range map[string]*LocalMarkdownAdapter{"directory": directoryAdapter, "obsidian_vault": vaultAdapter} {
		capabilities, err := adapter.Describe(context.Background(), connection)
		if err != nil || !reflect.DeepEqual(capabilities, local.Capabilities) {
			t.Fatalf("%s production capability evidence differs from catalog: capabilities=%+v err=%v", name, capabilities, err)
		}
	}
	projected, err := CollaborationSurfaceFromState(OperationsState{SchemaVersion: OperationsStoreSchemaVersion}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(surfaceFileModeAdapter(t, &projected, LocalMarkdownProvider).FileModes, local.FileModes) {
		t.Fatal("runtime surface lost the contract's file namespace metadata")
	}
}

func TestCollaborationSurfaceFileModesRetainLegacyJSONCompatibility(t *testing.T) {
	snapshot := CollaborationContractSnapshot()
	raw, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(raw, &envelope); err != nil {
		t.Fatal(err)
	}
	var adapters []map[string]json.RawMessage
	if err := json.Unmarshal(envelope["adapters"], &adapters); err != nil {
		t.Fatal(err)
	}
	for _, adapter := range adapters {
		delete(adapter, "file_modes")
	}
	envelope["adapters"], err = json.Marshal(adapters)
	if err != nil {
		t.Fatal(err)
	}
	legacyJSON, err := json.Marshal(envelope)
	if err != nil {
		t.Fatal(err)
	}
	var legacy CollaborationSurfaceSnapshot
	if err := json.Unmarshal(legacyJSON, &legacy); err != nil {
		t.Fatal(err)
	}
	if err := ValidateCollaborationSurface(legacy); err != nil {
		t.Fatalf("older snapshot without optional modes was rejected: %v", err)
	}
	for index := range snapshot.Adapters {
		snapshot.Adapters[index].FileModes = nil
	}
	if !reflect.DeepEqual(legacy, snapshot) {
		t.Fatal("missing optional metadata changed existing catalog fields")
	}
	roundTrip, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(roundTrip), "file_modes") {
		t.Fatal("absent optional modes must remain omitted on legacy round trip")
	}
}

func TestCollaborationSurfaceFileModesAcceptDocumentedBounds(t *testing.T) {
	snapshot := CollaborationContractSnapshot()
	local := surfaceFileModeAdapter(t, &snapshot, LocalMarkdownProvider)
	local.FileModes = make([]AdapterFileModeRecord, 16)
	for index := range local.FileModes {
		limitations := make([]string, 16)
		for limitation := range limitations {
			limitations[limitation] = strings.Repeat("l", 1024)
		}
		local.FileModes[index] = AdapterFileModeRecord{
			ID: "mode_" + strconv.Itoa(index), Label: strings.Repeat("l", 256),
			Transport: LocalMarkdownProvider, Scope: strings.Repeat("s", 1024),
			Conformance: strings.Repeat("c", 512), Limitations: limitations,
		}
	}
	local.FileModes[0].ID = strings.Repeat("m", 64)
	if err := ValidateCollaborationSurface(snapshot); err != nil {
		t.Fatalf("valid metadata at documented inclusive bounds was rejected: %v", err)
	}
}

func TestCollaborationSurfaceFileModesRejectInvalidMetadata(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*AdapterRecord)
	}{
		{"empty_id", func(adapter *AdapterRecord) { adapter.FileModes[0].ID = "" }},
		{"uppercase_id", func(adapter *AdapterRecord) { adapter.FileModes[0].ID = "Directory" }},
		{"hyphenated_id", func(adapter *AdapterRecord) { adapter.FileModes[0].ID = "bad-id" }},
		{"spaced_id", func(adapter *AdapterRecord) { adapter.FileModes[0].ID = "bad id" }},
		{"non_ascii_id", func(adapter *AdapterRecord) { adapter.FileModes[0].ID = "référence" }},
		{"path_id", func(adapter *AdapterRecord) { adapter.FileModes[0].ID = "vault/path" }},
		{"control_id", func(adapter *AdapterRecord) { adapter.FileModes[0].ID = "vault\nmode" }},
		{"long_id", func(adapter *AdapterRecord) { adapter.FileModes[0].ID = strings.Repeat("m", 65) }},
		{"duplicate_id", func(adapter *AdapterRecord) { adapter.FileModes[1].ID = adapter.FileModes[0].ID }},
		{"missing_transport", func(adapter *AdapterRecord) { adapter.FileModes[0].Transport = "" }},
		{"other_transport", func(adapter *AdapterRecord) { adapter.FileModes[0].Transport = "obsidian" }},
		{"blank_label", func(adapter *AdapterRecord) { adapter.FileModes[0].Label = " \t\n" }},
		{"blank_scope", func(adapter *AdapterRecord) { adapter.FileModes[0].Scope = " \t\n" }},
		{"blank_conformance", func(adapter *AdapterRecord) { adapter.FileModes[0].Conformance = " \t\n" }},
		{"no_limitations", func(adapter *AdapterRecord) { adapter.FileModes[0].Limitations = nil }},
		{"empty_limitations", func(adapter *AdapterRecord) { adapter.FileModes[0].Limitations = []string{} }},
		{"blank_limitation", func(adapter *AdapterRecord) { adapter.FileModes[0].Limitations = []string{"valid", " \t\n"} }},
		{"long_label", func(adapter *AdapterRecord) { adapter.FileModes[0].Label = strings.Repeat("l", 257) }},
		{"long_scope", func(adapter *AdapterRecord) { adapter.FileModes[0].Scope = strings.Repeat("s", 1025) }},
		{"long_conformance", func(adapter *AdapterRecord) { adapter.FileModes[0].Conformance = strings.Repeat("c", 513) }},
		{"long_limitation", func(adapter *AdapterRecord) { adapter.FileModes[0].Limitations = []string{strings.Repeat("l", 1025)} }},
		{"too_many_limitations", func(adapter *AdapterRecord) {
			adapter.FileModes[0].Limitations = make([]string, 17)
			for index := range adapter.FileModes[0].Limitations {
				adapter.FileModes[0].Limitations[index] = "explicit limitation"
			}
		}},
		{"too_many_modes", func(adapter *AdapterRecord) {
			mode := adapter.FileModes[0]
			adapter.FileModes = make([]AdapterFileModeRecord, 17)
			for index := range adapter.FileModes {
				adapter.FileModes[index] = mode
				adapter.FileModes[index].ID = "mode_" + strconv.Itoa(index)
			}
		}},
		{"test_only_flag", func(adapter *AdapterRecord) { adapter.TestOnly = true }},
		{"test_only_status", func(adapter *AdapterRecord) { adapter.Status = AdapterTestOnly }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			snapshot := CollaborationContractSnapshot()
			if err := ValidateCollaborationSurface(snapshot); err != nil {
				t.Fatalf("unmodified positive control was rejected: %v", err)
			}
			test.mutate(surfaceFileModeAdapter(t, &snapshot, LocalMarkdownProvider))
			if err := ValidateCollaborationSurface(snapshot); err == nil {
				t.Fatal("invalid file-mode metadata passed the surface validator")
			}
		})
	}
	for _, testOnly := range []bool{true, false} {
		t.Run("fake_adapter_modes_test_only_"+strconv.FormatBool(testOnly), func(t *testing.T) {
			snapshot := CollaborationContractSnapshot()
			mode := surfaceFileModeAdapter(t, &snapshot, LocalMarkdownProvider).FileModes[0]
			fake := surfaceFileModeAdapter(t, &snapshot, "adversarial_fake")
			fake.TestOnly = testOnly
			mode.Transport = fake.ID
			fake.FileModes = []AdapterFileModeRecord{mode}
			if err := ValidateCollaborationSurface(snapshot); err == nil {
				t.Fatal("test fixture advertised a file namespace")
			}
		})
	}
}

func surfaceFileModeAdapter(t *testing.T, snapshot *CollaborationSurfaceSnapshot, provider string) *AdapterRecord {
	t.Helper()
	for index := range snapshot.Adapters {
		if snapshot.Adapters[index].ID == provider {
			return &snapshot.Adapters[index]
		}
	}
	t.Fatalf("adapter %q missing from the actual contract", provider)
	return nil
}
