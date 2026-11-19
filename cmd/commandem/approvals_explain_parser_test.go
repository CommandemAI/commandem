package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/approvalexplain"
)

func TestApprovalsExplainSelectorBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name     string
		args     []string
		selected bool
		count    int
	}{
		{"equals", []string{"approvals", "--explain=ID"}, true, 1},
		{"separate", []string{"approvals", "--explain", "ID", "--json"}, true, 1},
		{"before_verb", []string{"--explain=ID", "approvals"}, true, 1},
		{"value_owns_flag_like_token", []string{"approvals", "--explain", "--json"}, true, 1},
		{"value_owns_selector_like_token", []string{"approvals", "--explain", "--explain=literal"}, true, 1},
		{"duplicate", []string{"approvals", "--explain=one", "--explain=two"}, true, 2},
		{"escaped", []string{"approvals", "--", "--explain=literal"}, false, 0},
		{"unrelated", []string{"version", "--", "--explain=literal"}, false, 0},
		{"different_verb", []string{"version", "approvals", "--explain=literal"}, false, 1},
		{"value_is_not_verb", []string{"--explain", "approvals"}, false, 1},
		{"ordinary_list", []string{"approvals", "--json"}, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := approvalsExplainRequested(tc.args); got != tc.selected {
				t.Fatal("selection", got, tc.selected)
			}
			if got := approvalExplainSelectorCount(tc.args); got != tc.count {
				t.Fatal("count", got, tc.count)
			}
		})
	}
}

func TestApprovalsExplainStrictPublicParser(t *testing.T) {
	for _, args := range [][]string{
		{"approvals", "--explain=PRIVATE_ID", "--all-workspaces"},
		{"--all-workspaces", "approvals", "--explain=PRIVATE_ID"},
		{"approvals", "--explain=PRIVATE_ID", "--json=not-a-bool"},
		{"approvals", "--explain=PRIVATE_ID", "--help"},
		{"approvals", "--explain=PRIVATE_ID", "--", "extra"},
		{"approvals", "--explain=" + strings.Repeat("Z", 257)},
		{"approvals", "--explain=PRIVATE_ID\u00a0OTHER"},
		{"approvals", "--explain=PRIVATE_ID\u007fOTHER"},
	} {
		state := explainFixtureHome(t)
		explainFixtureJournal(t, state, explainFixtureEvent("unrelated", "resolved", "allow", "desktop_chat"))
		before := explainTreeSnapshot(t, state)
		code, output := explainExecute(t, args...)
		if code != 2 || strings.TrimSpace(output) != approvalExplainRefusal {
			t.Fatal("strict fixed refusal", code, output)
		}
		if !reflect.DeepEqual(before, explainTreeSnapshot(t, state)) {
			t.Fatal("invalid parser mutated state")
		}
	}
}

func TestApprovalsExplainArgumentOwnershipAndBounds(t *testing.T) {
	for _, tc := range []struct {
		name, id string
		args     []string
	}{
		{"flag_like_operand", "--json", []string{"approvals", "--explain", "--json"}},
		{"selector_like_operand", "--explain=literal", []string{"approvals", "--explain", "--explain=literal"}},
		{"before_verb", "before-verb", []string{"--explain=before-verb", "approvals"}},
		{"maximum_id", strings.Repeat("Z", 256), []string{"approvals", "--explain=" + strings.Repeat("Z", 256), "--json=false"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := explainFixtureHome(t)
			explainFixtureJournal(t, state, explainFixtureEvent(tc.id, "expired", "allow", "timeout"))
			before := explainTreeSnapshot(t, state)
			code, output := explainExecute(t, tc.args...)
			requireExplainText(t, code, output, "Recorded Commandem approval expired with an allow outcome.")
			if strings.Contains(output, tc.id) {
				t.Fatal("ID leaked")
			}
			if !reflect.DeepEqual(before, explainTreeSnapshot(t, state)) {
				t.Fatal("explanation mutated state")
			}
		})
	}
}

func TestApprovalsExplainHistoryDoesNotReconcilePendingRegistry(t *testing.T) {
	state := explainFixtureHome(t)
	const id = "historical-disappeared-request"
	explainFixtureJournal(t, state, explainFixtureEvent(id, "resolved", "allow", "desktop_chat"))
	registry := filepath.Join(state, "approvals")
	if err := os.Mkdir(registry, 0700); err != nil {
		t.Fatal(err)
	}
	raw := []byte(`{"id":"historical-disappeared-request","owner_pid":2147483647,"socket":"PRIVATE_SOCKET","nonce":"PRIVATE_NONCE","preview":"PRIVATE_PREVIEW"}`)
	if err := os.WriteFile(filepath.Join(registry, "dead-owner.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	before := explainTreeSnapshot(t, state)
	code, output := explainExecute(t, []string{"approvals", "--explain=" + id, "--json"}...)
	var got approvalexplain.Explanation
	if code != 0 || json.Unmarshal([]byte(output), &got) != nil || got.State != "resolved_allow" || got.MatchedRows != 1 || !got.Incomplete {
		t.Fatal("missing recorded history", code, got.State, got.MatchedRows)
	}
	if !reflect.DeepEqual(before, explainTreeSnapshot(t, state)) {
		t.Fatal("explain touched pending registry")
	}
	for _, secret := range []string{id, "PRIVATE_SOCKET", "PRIVATE_NONCE", "PRIVATE_PREVIEW"} {
		if strings.Contains(output, secret) {
			t.Fatal("payload or identity leaked")
		}
	}
	if !strings.Contains(output, "not proof of a currently pending request") {
		t.Fatal("missing current-request uncertainty")
	}
}

func TestApprovalsExplainPreservesSameKeyConflicts(t *testing.T) {
	for _, duplicate := range []bool{false, true} {
		state := explainFixtureHome(t)
		first := explainFixtureEvent("same-key-request", "resolved", "allow", "desktop_chat")
		second := first
		expected := "resolved_allow"
		if !duplicate {
			second.Outcome = "deny"
			expected = "inconsistent"
		}
		explainFixtureJournal(t, state, first, second)
		code, output := explainExecute(t, "approvals", "--explain=same-key-request", "--json")
		var got approvalexplain.Explanation
		if code != 0 || json.Unmarshal([]byte(output), &got) != nil || got.State != expected || got.MatchedRows != 2 {
			t.Fatal("wrong duplicate/conflict projection", code, got.State, got.MatchedRows)
		}
		if duplicate && got.DuplicateRows != 1 || !duplicate && got.DuplicateRows != 0 {
			t.Fatal("wrong identical duplicate count", got.DuplicateRows)
		}
	}
}
