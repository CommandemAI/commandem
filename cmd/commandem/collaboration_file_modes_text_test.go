package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
)

func TestCollaborationFileModesTextPreservesLegacySnapshotExactly(t *testing.T) {
	const legacyOutput = "Collaboration Sync contract\n" +
		"  local_markdown     Local Markdown (reference; network=false)\n" +
		"  adversarial_fake   Adversarial fake (test_only, test only; network=false)\n" +
		"  0 binding(s), 0 operation(s), 0 pending inbound event(s), 0 conflict(s), 0 receipt(s)\n"
	for _, emptySlice := range []bool{false, true} {
		t.Run("empty_slice_"+strconv.FormatBool(emptySlice), func(t *testing.T) {
			snapshot := collabsync.CollaborationContractSnapshot()
			// Freeze the old two-record consumer fixture, not today's additive
			// static inventory. New reference rows have their own CLI controls.
			snapshot.Adapters = snapshot.Adapters[:2]
			for index := range snapshot.Adapters {
				if emptySlice {
					snapshot.Adapters[index].FileModes = []collabsync.AdapterFileModeRecord{}
				} else {
					snapshot.Adapters[index].FileModes = nil
				}
			}
			if err := collabsync.ValidateCollaborationSurface(snapshot); err != nil {
				t.Fatal(err)
			}
			var output bytes.Buffer
			writeCollaborationSyncContract(&output, snapshot)
			if output.String() != legacyOutput {
				t.Fatalf("optional absent metadata changed legacy text\n got: %q\nwant: %q", output.String(), legacyOutput)
			}
		})
	}
}

func TestCollaborationFileModesTextRendersUnknownModeWithoutProviderBranches(t *testing.T) {
	snapshot := collaborationFileModesTextFixture()
	if err := collabsync.ValidateCollaborationSurface(snapshot); err != nil {
		t.Fatal(err)
	}
	before, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	var first, second bytes.Buffer
	writeCollaborationSyncContract(&first, snapshot)
	writeCollaborationSyncContract(&second, snapshot)
	if first.String() != second.String() {
		t.Fatal("repeated static file-mode rendering changed output")
	}
	for _, line := range []string{
		"    File modes (static file compatibility; configured modes and live providers are not verified):\n",
		"      \"future_mode\": \"Future file namespace\" (transport=\"future_files\")\n",
		"        Scope: \"bounded future namespace\"\n",
		"        Evidence: \"synthetic file controls; no live application round trip\"\n",
		"        Limit: \"no external replication certification\"\n",
		"  2 binding(s), 3 operation(s), 1 pending inbound event(s), 4 conflict(s), 5 receipt(s)\n",
	} {
		if !strings.Contains(first.String(), line) {
			t.Fatalf("generic valid metadata missing %q from %q", line, first.String())
		}
	}
	after, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("text rendering mutated the JSON contract or source evidence")
	}
}

func TestCollaborationFileModesTextQuotesEmbeddedControlsOnSingleLines(t *testing.T) {
	snapshot := collaborationFileModesTextFixture()
	mode := &snapshot.Adapters[0].FileModes[0]
	mode.Label = "namespace\nforged adapter\r\x1b[31m"
	mode.Scope = "scope\n  99 binding(s)\t"
	mode.Conformance = "synthetic evidence\n        Evidence: invented live proof"
	mode.Limitations = []string{"limit\nforged header", "quoted \"limit\" with \\ and \x00 control"}
	if err := collabsync.ValidateCollaborationSurface(snapshot); err != nil {
		t.Fatalf("valid bounded descriptive fields must reach the renderer control: %v", err)
	}
	var output bytes.Buffer
	writeCollaborationSyncContract(&output, snapshot)
	text := output.String()
	for _, value := range []string{mode.Label, mode.Scope, mode.Conformance, mode.Limitations[0], mode.Limitations[1]} {
		if !strings.Contains(text, strconv.Quote(value)) || strings.Contains(text, value) {
			t.Fatalf("descriptive field was not quoted onto one line: value=%q output=%q", value, text)
		}
	}
	if strings.ContainsAny(text, "\r\t\x00\x1b") {
		t.Fatalf("raw terminal controls escaped the descriptive field boundary: %q", text)
	}
	// Heading, adapter, modes header, mode, scope, evidence, two limits, counts.
	if strings.Count(text, "\n") != 9 {
		t.Fatalf("embedded controls forged extra output lines: %q", text)
	}
}

func TestCollaborationFileModesTextSuppressesBothTestOnlyRepresentations(t *testing.T) {
	for _, fixture := range []struct {
		name     string
		status   collabsync.AdapterStatus
		testOnly bool
	}{
		{"flag", collabsync.AdapterReference, true},
		{"status", collabsync.AdapterTestOnly, false},
		{"both", collabsync.AdapterTestOnly, true},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			snapshot := collaborationFileModesTextFixture()
			adapter := &snapshot.Adapters[0]
			adapter.Status, adapter.TestOnly = fixture.status, fixture.testOnly
			var output bytes.Buffer
			writeCollaborationSyncContract(&output, snapshot)
			text := output.String()
			for _, forbidden := range []string{"File modes", "future_mode", "Future file namespace", "bounded future namespace", "synthetic file controls", "no external replication certification"} {
				if strings.Contains(text, forbidden) {
					t.Fatalf("test-only representation leaked usable mode detail %q: %q", forbidden, text)
				}
			}
			if !strings.Contains(text, "future_files") || !strings.Contains(text, string(fixture.status)) || !strings.Contains(text, "2 binding(s), 3 operation(s), 1 pending inbound event(s), 4 conflict(s), 5 receipt(s)") {
				t.Fatalf("mode suppression changed provider identity, status or runtime counts: %q", text)
			}
		})
	}
}

func TestCollaborationFileModesTextCobraExposesCatalogWithoutChangingJSONOrFiles(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "absent-support"))
	code, before := execVerb(t, "sync", "collaboration", "--json")
	if code != 0 {
		t.Fatalf("JSON positive control exit=%d output=%s", code, before)
	}
	var response collaborationSyncResponse
	if err := json.Unmarshal([]byte(before), &response); err != nil || response.CollaborationSync == nil {
		t.Fatalf("JSON positive control decode error=%v", err)
	}
	code, output := execVerb(t, "sync", "collaboration")
	if code != 0 {
		t.Fatalf("plain catalog exit=%d output=%s", code, output)
	}
	if !strings.Contains(output, "static file compatibility; configured modes and live providers are not verified") {
		t.Fatalf("mode list omitted its static scope: %s", output)
	}
	for _, adapter := range response.CollaborationSync.Adapters {
		for _, mode := range adapter.FileModes {
			for _, value := range []string{mode.ID, mode.Label, mode.Transport, mode.Scope, mode.Conformance} {
				if !strings.Contains(output, strconv.Quote(value)) {
					t.Fatalf("plain catalog hides JSON mode field %q: %s", value, output)
				}
			}
			for _, limit := range mode.Limitations {
				if !strings.Contains(output, "        Limit: "+strconv.Quote(limit)+"\n") {
					t.Fatalf("plain catalog hides mode limitation %q: %s", limit, output)
				}
			}
		}
	}
	code, after := execVerb(t, "sync", "collaboration", "--json")
	if code != 0 || after != before {
		t.Fatalf("text rendering changed existing JSON bytes: exit=%d", code)
	}
	code, repeated := execVerb(t, "sync", "collaboration")
	if code != 0 || repeated != output {
		t.Fatalf("repeated text read changed catalog: exit=%d", code)
	}
	entries, err := os.ReadDir(home)
	if err != nil || !reflect.DeepEqual(entries, []os.DirEntry{}) {
		t.Fatalf("read-only text catalog created files: entries=%v err=%v", entries, err)
	}
}

func collaborationFileModesTextFixture() collabsync.CollaborationSurfaceSnapshot {
	snapshot := collabsync.CollaborationContractSnapshot()
	capabilities := collabsync.LocalMarkdownCapabilities()
	capabilities.Provider = "future_files"
	snapshot.Adapters = []collabsync.AdapterRecord{{
		ID: "future_files", Label: "Future files", Status: collabsync.AdapterReference,
		Credential: "none", Conformance: "unchanged transport evidence", Capabilities: capabilities,
		Limitations: []string{"transport limits"},
		FileModes: []collabsync.AdapterFileModeRecord{{
			ID: "future_mode", Label: "Future file namespace", Transport: "future_files",
			Scope: "bounded future namespace", Conformance: "synthetic file controls; no live application round trip",
			Limitations: []string{"no external replication certification"},
		}},
	}}
	snapshot.Bindings = make([]collabsync.SurfaceBindingRecord, 2)
	snapshot.Operations = make([]collabsync.SurfaceOperationRecord, 3)
	snapshot.Inbox = make([]collabsync.SurfaceInboxRecord, 1)
	snapshot.Conflicts = make([]collabsync.SurfaceConflictRecord, 4)
	snapshot.Receipts = make([]collabsync.SurfaceReceiptRecord, 5)
	return snapshot
}
