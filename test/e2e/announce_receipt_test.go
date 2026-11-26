package e2e

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/announce"
)

func TestAnnounceReceiptLifecycleRealBinary(t *testing.T) {
	const project = "receipt-fixture"
	const lane = "codex@22222222-2222-4222-8222-222222222222"
	const stagedAt = "2026-11-20T10:00:00Z"
	const resolvedAt = "2026-11-20T10:00:01Z"
	const readAt = "2026-11-20T10:00:02Z"
	const payload = "SYNTHETIC_PRIVATE_ANNOUNCE_BODY"
	c := newCLI(t)
	state := filepath.Join(c.home, "receipt-support")
	env := []string{"COMMANDEM_SUPPORT_DIR=" + state}
	run := func(t *testing.T, args ...string) string {
		t.Helper()
		out, stderr, code := c.runEnv(env, args...)
		if code != 0 || stderr != "" {
			t.Fatalf("%v: exit=%d stderr=%q", args, code, stderr)
		}
		return out
	}
	repo := c.gitRepo(project)
	run(t, "add", repo)
	out := run(t, "announce", "--to", lane, "--yes", "--json", project, payload)
	var stage struct {
		IDs []string `json:"ids"`
	}
	if err := json.Unmarshal([]byte(out), &stage); err != nil || len(stage.IDs) != 1 {
		t.Fatalf("stage result: %v %s", err, out)
	}
	id := stage.IDs[0]

	write := func(t *testing.T, dir, fileID string, value any) {
		t.Helper()
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		announceLanesBinaryWrite(t, filepath.Join(state, dir, fileID+".json"), string(raw))
	}
	receipt := func(t *testing.T, id, outcome, reason string, matching int, read string) {
		t.Helper()
		record := map[string]any{
			"schema_version": 1, "id": id, "project": project, "outcome": outcome,
			"staged_at": stagedAt, "resolved_at": resolvedAt, "to": lane, "draft_requested": false,
			"reason": reason, "matching_lanes": matching,
		}
		if read != "" {
			record["read_at"] = read
		}
		write(t, "announce_receipts", id, record)
	}
	check := func(t *testing.T, id, lifecycle, resolved, read, provider string) {
		t.Helper()
		out := run(t, "announce", "--receipt", id, "--json")
		if strings.Contains(out, payload) || strings.Contains(out, `"message"`) || strings.Contains(out, `"options"`) {
			t.Fatalf("receipt output exposed note content: %s", out)
		}
		var result struct {
			Receipt struct {
				ID             string `json:"id"`
				Lifecycle      string `json:"lifecycle"`
				ResolvedAt     string `json:"resolved_at"`
				ReadAt         string `json:"read_at"`
				ProviderStatus string `json:"provider_status"`
			} `json:"receipt"`
		}
		if err := json.Unmarshal([]byte(out), &result); err != nil {
			t.Fatalf("receipt is not JSON: %v\n%s", err, out)
		}
		r := result.Receipt
		if r.ID != id || r.Lifecycle != lifecycle || r.ResolvedAt != resolved || r.ReadAt != read || r.ProviderStatus != provider {
			t.Fatalf("want %s lifecycle=%s resolved=%q read=%q provider=%q, got %s", id, lifecycle, resolved, read, provider, out)
		}
	}

	t.Run("actual stage has no resolution", func(t *testing.T) {
		before := announceLanesBinaryTree(t, state)
		check(t, id, "staged", "", "", "")
		if !reflect.DeepEqual(before, announceLanesBinaryTree(t, state)) {
			t.Fatal("receipt lookup changed the support tree")
		}
	})
	t.Run("provider acceptance is still delivered", func(t *testing.T) {
		const id = "delivered-fixture"
		// Keep a stale copy of the stage to exercise receipt precedence after
		// the watcher has recorded a terminal routing result.
		write(t, "announce", id, map[string]any{"id": id, "project": project, "created_at": stagedAt, "message": payload})
		receipt(t, id, string(announce.OutcomeDelivered), string(announce.ReasonLiveLaneAccepted), 1, "")
		write(t, "announce_delivery", id, map[string]any{
			"schema_version": 1, "id": id, "selected_at": stagedAt,
			"confirmation_deadline": "2026-11-20T10:00:30Z", "overflow_count": 0,
			"receivers": []map[string]any{{
				"lane": lane, "bubble_id": "11111111-1111-4111-8111-111111111111",
				"generation": 1, "acknowledgement": "codex_steer",
				"stages": []map[string]string{
					{"stage": "lane_selected", "at": stagedAt},
					{"stage": "write_started", "at": stagedAt},
					{"stage": "bytes_written", "at": resolvedAt},
					{"stage": "provider_acknowledged", "at": readAt},
				},
			}},
		})
		provider := "provider_acknowledged"
		if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
			provider = "observation_unavailable" // The existing private trace reader has no backend here.
		}
		check(t, id, "delivered", resolvedAt, "", provider)
	})
	t.Run("routing expiry is resolved without a read", func(t *testing.T) {
		receipt(t, "expired-fixture", string(announce.OutcomeExpired), string(announce.ReasonDeliveryWindowExpired), 0, "")
		check(t, "expired-fixture", "expired", resolvedAt, "", "")
		out := run(t, "announce", "--receipt", "expired-fixture")
		want := "expired-fixture  expired  receipt-fixture\n" +
			"  staged at 2026-11-20T10:00:00Z\n" +
			"  resolved at 2026-11-20T10:00:01Z\n"
		if out != want {
			t.Fatalf("receipt text got %q, want %q", out, want)
		}
	})
	t.Run("incompatible send flags cannot stage a note", func(t *testing.T) {
		before := announceLanesBinaryTree(t, state)
		out, stderr, code := c.runEnv(env, "announce", "--receipt", id, "--to", lane, "--yes", project, payload)
		if code != 2 || out != "" || !strings.Contains(stderr, "usage") {
			t.Fatalf("incompatible mode exit=%d stdout=%q stderr=%q", code, out, stderr)
		}
		if !reflect.DeepEqual(before, announceLanesBinaryTree(t, state)) {
			t.Fatal("invalid receipt invocation changed the support tree")
		}
	})
	t.Run("explicit read timestamp is a separate observation", func(t *testing.T) {
		receipt(t, "read-fixture", string(announce.OutcomeDelivered), string(announce.ReasonLiveLaneAccepted), 1, readAt)
		check(t, "read-fixture", "read", resolvedAt, readAt, "observation_unavailable")
	})
}
