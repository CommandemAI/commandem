package e2e

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/collabsync"
)

func TestCollaborationHealthEvidenceCLIIsLocalAndReadOnly(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	support := filepath.Join(c.home, "support")
	store := collabsync.NewOperationsStore(filepath.Join(support, "collaboration-operations.json"), collabsync.ClockFunc(func() time.Time { return time.Date(2026, 10, 10, 0, 0, 0, 0, time.UTC) }))
	binding := collabsync.Binding{ID: "health-e2e", Connection: collabsync.ConnectionRef{Provider: collabsync.LocalMarkdownProvider, Account: "folder", Profile: "fixture"}, LocalProjectID: "health-project", RemoteContainer: "opaque-destination", Direction: collabsync.DirectionPush, Authority: collabsync.AuthorityLocalPrimary, Mapping: collabsync.LocalMarkdownMapping()}
	if err := store.SaveBinding(binding, collabsync.CredentialReference{Profile: "fixture", Reference: "HEALTH_SECRET_REFERENCE_CANARY"}, collabsync.LocalMarkdownCapabilities().EvidenceRevision); err != nil {
		t.Fatal(err)
	}
	before := collaborationFileModesTree(t, c.home)
	env := []string{"COMMANDEM_HOME=" + support}
	out, stderr, code := c.runEnv(env, "sync", "collaboration", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("actual CLI read failed: exit=%d stderr=%s", code, stderr)
	}
	var response struct {
		Snapshot struct {
			Health []map[string]any `json:"health"`
		} `json:"collaboration_sync"`
	}
	if err := json.Unmarshal([]byte(out), &response); err != nil || len(response.Snapshot.Health) != 1 {
		t.Fatalf("actual CLI health missing: %s %v", out, err)
	}
	h := response.Snapshot.Health[0]
	explanation, _ := h["explanation"].(string)
	if h["state"] != "healthy" || h["evidence_scope"] != "local_runtime_records" || h["provider_health"] != "unknown" || !strings.Contains(explanation, "not checked") {
		t.Errorf("actual CLI health is not scoped: %+v", h)
	}
	plain, stderr, code := c.runEnv(env, "sync", "collaboration")
	if code != 0 || stderr != "" {
		t.Fatalf("actual CLI text failed: exit=%d stderr=%s", code, stderr)
	}
	if !strings.Contains(plain, "Health scope: local runtime records; provider health: unknown (not checked)") {
		t.Errorf("actual text omitted scope: %s", plain)
	}
	if strings.Contains(out+plain, "HEALTH_SECRET_REFERENCE_CANARY") {
		t.Fatal("read exposed credential reference")
	}
	if !reflect.DeepEqual(before, collaborationFileModesTree(t, c.home)) {
		t.Fatal("health read changed fixture entries, bytes, modes, links or mtimes")
	}
	t.Logf("actual saved destination=%v local_state=%v remote_health=%v", h["binding_id"], h["state"], h["provider_health"])
}
