package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/collabsync"
)

func TestCollaborationHealthEvidenceCobraIsScopedAndReadOnly(t *testing.T) {
	f := newCollaborationBindingSetupFixture(t)
	binding := collabsync.Binding{ID: "health-binding", Connection: collabsync.ConnectionRef{Provider: collabsync.LocalMarkdownProvider, Account: "folder", Profile: "fixture"}, LocalProjectID: "health-project", RemoteContainer: "opaque-destination", Direction: collabsync.DirectionPush, Authority: collabsync.AuthorityLocalPrimary, Mapping: collabsync.LocalMarkdownMapping()}
	store := collabsync.NewOperationsStore(filepath.Join(f.support, "collaboration-operations.json"), collabsync.ClockFunc(func() time.Time { return time.Date(2026, 10, 10, 0, 0, 0, 0, time.UTC) }))
	if err := store.SaveBinding(binding, collabsync.CredentialReference{Profile: "fixture", Reference: "HEALTH_CREDENTIAL_CANARY"}, collabsync.LocalMarkdownCapabilities().EvidenceRevision); err != nil {
		t.Fatal(err)
	}
	before := collaborationBindingSetupTree(t, f.root)
	code, out := execVerb(t, "sync", "collaboration", "--json")
	if code != 0 {
		t.Fatalf("actual Cobra failed: exit=%d %s", code, out)
	}
	var response struct {
		Snapshot struct {
			Health []map[string]any `json:"health"`
		} `json:"collaboration_sync"`
	}
	if err := json.Unmarshal([]byte(out), &response); err != nil || len(response.Snapshot.Health) != 1 {
		t.Fatalf("health missing: %s %v", out, err)
	}
	h := response.Snapshot.Health[0]
	explanation, _ := h["explanation"].(string)
	if h["state"] != "healthy" || h["evidence_scope"] != "local_runtime_records" || h["provider_health"] != "unknown" || !strings.Contains(explanation, "not checked") {
		t.Errorf("actual Cobra health is not scoped: %+v", h)
	}
	code, plain := execVerb(t, "sync", "collaboration")
	if code != 0 || !strings.Contains(plain, "Health scope: local runtime records; provider health: unknown (not checked)") {
		t.Errorf("actual text omitted scope: exit=%d %s", code, plain)
	}
	for _, raw := range []string{out, plain} {
		if strings.Contains(raw, "HEALTH_CREDENTIAL_CANARY") {
			t.Fatal("health disclosure exposed credential reference")
		}
	}
	assertCollaborationBindingSetupTree(t, f.root, before)
}
