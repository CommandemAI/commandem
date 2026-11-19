package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/board"
	"github.com/CommandemAI/commandem/internal/ownereye"
)

// This fixture controls only current notification-budget eligibility. Its
// support/home roots contain no real project, session, credentials or nodes.
// None of these calls sends a notification or starts a CLI/provider process.
func ownerEyeEligibilityFixture(t *testing.T) {
	t.Helper()
	root := t.TempDir()
	home, support := filepath.Join(root, "home"), filepath.Join(root, "support")
	for _, dir := range []string{home, support} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("CFFIXED_USER_HOME", home)
	t.Setenv("COMMANDEM_HOME", support)
	t.Setenv("COMMANDEM_SUPPORT_DIR", support)
	t.Setenv("POLARIS_HOME", filepath.Join(root, "legacy-unused"))
	t.Setenv("COMMANDEM_NO_DOTENV", "1")
	t.Setenv("POLARIS_NO_DOTENV", "1")
	t.Setenv("COMMANDEM_NO_ROADMAP_AUTOSYNC", "1")
}

func ownerEyeEligibilityBoard(t *testing.T) {
	t.Helper()
	s, err := board.Open()
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 100; i++ {
		_, err := s.Post(board.Message{From: "fixture-source", To: "fixture-target",
			Kind: board.KindStatus, Body: fmt.Sprintf("synthetic status %03d", i)})
		if err != nil {
			t.Fatal(err)
		}
	}
	rows, err := s.List(0)
	if err != nil || len(rows) != 100 {
		t.Fatalf("INVALID board fixture delivery: retained=%d err=%v", len(rows), err)
	}
}

func ownerEyeEligibilityInbox(t *testing.T, count int, kind string, notify *bool, repeated bool) []ownerEyeSurface {
	t.Helper()
	items := make([]map[string]any, 0, count)
	for i := 0; i < count; i++ {
		title := fmt.Sprintf("synthetic event %03d", i)
		if repeated {
			title = "one repeated synthetic event"
		}
		item := map[string]any{"kind": kind, "project": "fixture-project", "title": title,
			"created": time.Now().UTC().Add(-time.Minute).Format(time.RFC3339Nano)}
		if notify != nil {
			item["notify"] = *notify
		}
		items = append(items, item)
	}
	raw, err := json.Marshal(map[string]any{"total": count, "items": items})
	if err != nil {
		t.Fatal(err)
	}
	return []ownerEyeSurface{{name: "inbox", raw: raw}}
}

func TestOwnerEyeNotificationBudgetEligibility(t *testing.T) {
	t.Run("board_activity_is_not_doctor_notification_volume", func(t *testing.T) {
		ownerEyeEligibilityFixture(t)
		ownerEyeEligibilityBoard(t)
		events := gatherOwnerEyeNotificationEvents(nil)
		if len(events) != 0 {
			t.Errorf("activity-only board produced %d notification-budget events, want0", len(events))
		}
		if got := ownereye.ScoreNotificationBudget(events, time.Now(), nil); got.Status != ownereye.StatusPass {
			t.Errorf("activity-only board budget=%s, want pass: %+v", got.Status, got.Findings)
		}
	})
	t.Run("board_activity_is_not_health_notification_volume", func(t *testing.T) {
		ownerEyeEligibilityFixture(t)
		ownerEyeEligibilityBoard(t)
		if got := ownerEyeHealthSignal(); got.Status != ownereye.StatusPass {
			t.Errorf("activity-only board health budget=%s, want pass: %+v", got.Status, got.Findings)
		}
	})
	for _, kind := range []string{"killed", "future-activity-only"} {
		t.Run("explicit_false_"+kind, func(t *testing.T) {
			ownerEyeEligibilityFixture(t)
			no := false
			events := gatherOwnerEyeNotificationEvents(ownerEyeEligibilityInbox(t, 100, kind, &no, false))
			if len(events) != 0 {
				t.Errorf("explicit notify:false produced%d notification-budget events, want0", len(events))
			}
			if got := ownereye.ScoreNotificationBudget(events, time.Now(), nil); got.Status != ownereye.StatusPass {
				t.Errorf("explicit activity-only budget=%s, want pass: %+v", got.Status, got.Findings)
			}
		})
	}
	t.Run("eligible_approval_over_budget_still_fails", func(t *testing.T) {
		ownerEyeEligibilityFixture(t)
		yes := true
		events := gatherOwnerEyeNotificationEvents(ownerEyeEligibilityInbox(t, 11, "approval", &yes, false))
		if len(events) != 11 {
			t.Fatalf("INVALID eligible delivery: got%d events, want11", len(events))
		}
		if got := ownereye.ScoreNotificationBudget(events, time.Now(), nil); got.Status != ownereye.StatusFail {
			t.Errorf("11 eligible approvals budget=%s, want fail", got.Status)
		}
	})
	t.Run("eligible_repeats_retain_existing_collapse", func(t *testing.T) {
		ownerEyeEligibilityFixture(t)
		yes := true
		events := gatherOwnerEyeNotificationEvents(ownerEyeEligibilityInbox(t, 11, "approval", &yes, true))
		if len(events) != 11 {
			t.Fatalf("INVALID repeated delivery: got%d events, want11 raw", len(events))
		}
		got := ownereye.ScoreNotificationBudget(events, time.Now(), nil)
		if got.Status != ownereye.StatusPass || len(got.Findings) != 1 || got.Findings[0].Evidence["raw_24h"] != 11 || got.Findings[0].Evidence["collapsed_24h"] != 1 {
			t.Errorf("existing repeated eligible behavior changed: %+v", got)
		}
	})
	t.Run("legacy_missing_notify_remains_visible_unknown_eligibility", func(t *testing.T) {
		ownerEyeEligibilityFixture(t)
		events := gatherOwnerEyeNotificationEvents(ownerEyeEligibilityInbox(t, 1, "approval", nil, false))
		if len(events) != 1 {
			t.Errorf("legacy row silently discarded: got%d events, want1 conservative compatibility event", len(events))
		}
		t.Log("Legacy notify field absent: eligibility and delivery UNKNOWN; conservative compatibility is not observed notification proof")
	})
	t.Run("legacy_unknown_kind_remains_unmapped_failure", func(t *testing.T) {
		ownerEyeEligibilityFixture(t)
		events := gatherOwnerEyeNotificationEvents(ownerEyeEligibilityInbox(t, 1, "future-unknown", nil, false))
		got := ownereye.ScoreNotificationBudget(events, time.Now(), nil)
		if len(events) != 1 || got.Status != ownereye.StatusFail || len(got.Findings) != 1 || got.Findings[0].Name != "inbox:future-unknown" {
			t.Errorf("unknown legacy eligibility hidden or mistaken for known notification: events%d result%+v", len(events), got)
		}
	})
}

func TestOwnerEyeNotificationBudgetLegacyDisclosure(t *testing.T) {
	check := func(t *testing.T, surfaces []ownerEyeSurface, want ownereye.Status, count int) {
		t.Helper()
		events := gatherOwnerEyeNotificationEvents(surfaces)
		got := ownerEyeNotificationBudget(events, surfaces, time.Now())
		if got.Status != want {
			t.Errorf("actual command budget status=%s, want%s", got.Status, want)
		}
		var warning *ownereye.Finding
		for i := range got.Findings {
			if got.Findings[i].Name == "legacy_inbox_eligibility" {
				warning = &got.Findings[i]
			}
		}
		if count == 0 {
			if warning != nil {
				t.Errorf("known notify flag incorrectly disclosed as unknown: %+v", warning)
			}
			return
		}
		if warning == nil {
			t.Errorf("actual budget builder omitted UNKNOWN legacy eligibility/delivery warning: %+v", got)
			return
		}
		if warning.Status != ownereye.StatusWarn || warning.Evidence["items"] != count ||
			warning.Evidence["eligibility"] != "unknown" || warning.Evidence["delivery"] != "unknown" ||
			!strings.Contains(warning.Message, "UNKNOWN") || !strings.Contains(warning.Message, "delivery") {
			t.Errorf("legacy uncertainty disclosure not explicit/coherent: %+v", warning)
		}
		if count == 1 && len(events) == 0 {
			t.Error("legacy warning discarded the conservative compatibility event")
		}
	}
	t.Run("legacy_known_without_flag_warns", func(t *testing.T) {
		ownerEyeEligibilityFixture(t)
		check(t, ownerEyeEligibilityInbox(t, 1, "approval", nil, false), ownereye.StatusWarn, 1)
	})
	t.Run("legacy_over_budget_preserves_fail", func(t *testing.T) {
		ownerEyeEligibilityFixture(t)
		check(t, ownerEyeEligibilityInbox(t, 11, "approval", nil, false), ownereye.StatusFail, 11)
	})
	t.Run("legacy_unmapped_preserves_fail", func(t *testing.T) {
		ownerEyeEligibilityFixture(t)
		check(t, ownerEyeEligibilityInbox(t, 1, "future-unknown", nil, false), ownereye.StatusFail, 1)
	})
	t.Run("known_flag_has_no_legacy_warning", func(t *testing.T) {
		ownerEyeEligibilityFixture(t)
		yes := true
		check(t, ownerEyeEligibilityInbox(t, 1, "approval", &yes, false), ownereye.StatusPass, 0)
	})
}

func ownerEyeMixedNotifyFixture(t *testing.T, value any) []ownerEyeSurface {
	t.Helper()
	yes := true
	surfaces := ownerEyeEligibilityInbox(t, 11, "approval", &yes, false)
	var wire struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(surfaces[0].raw, &wire); err != nil {
		t.Fatal(err)
	}
	wire.Items = append(wire.Items, map[string]any{"kind": "approval", "project": "fixture-project",
		"title": "one malformed field must not erase siblings", "notify": value,
		"created": time.Now().UTC().Add(-time.Minute).Format(time.RFC3339Nano)})
	raw, err := json.Marshal(map[string]any{"total": len(wire.Items), "items": wire.Items})
	if err != nil {
		t.Fatal(err)
	}
	return []ownerEyeSurface{{name: "inbox", raw: raw}}
}

func TestOwnerEyeNotificationBudgetMalformedNotify(t *testing.T) {
	for _, tc := range []struct {
		name  string
		value any
	}{
		{"string", "synthetic-notify-value-canary"},
		{"object", map[string]any{"not_a_boolean": "synthetic-notify-value-canary"}},
		{"null", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ownerEyeEligibilityFixture(t)
			surfaces := ownerEyeMixedNotifyFixture(t, tc.value)
			events := gatherOwnerEyeNotificationEvents(surfaces)
			if len(events) != 12 {
				t.Errorf("one nonboolean notify erased other eligible rows: got%d budget inputs, want12 conservative inputs", len(events))
			}
			got := ownerEyeNotificationBudget(events, surfaces, time.Now())
			if got.Status != ownereye.StatusFail {
				t.Errorf("eleven known eligible approvals lost their budget failure: got%s, wantfail", got.Status)
			}
		})
	}
}

func TestOwnerEyeNotificationBudgetInvalidNotifyDisclosure(t *testing.T) {
	for _, tc := range []struct {
		name  string
		value any
	}{
		{"string", "synthetic-notify-value-canary"},
		{"object", map[string]any{"not_a_boolean": "synthetic-notify-value-canary"}},
		{"null", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ownerEyeEligibilityFixture(t)
			surfaces := ownerEyeMixedNotifyFixture(t, tc.value)
			got := ownerEyeNotificationBudget(gatherOwnerEyeNotificationEvents(surfaces), surfaces, time.Now())
			found := false
			for _, finding := range got.Findings {
				if finding.Name != "legacy_inbox_eligibility" {
					continue
				}
				found = true
				if finding.Status != ownereye.StatusWarn || finding.Evidence["items"] != 1 || finding.Evidence["eligibility"] != "unknown" || finding.Evidence["delivery"] != "unknown" {
					t.Errorf("invalid notify lacked exact provisional disclosure: %+v", finding)
				}
				if strings.Contains(finding.Message, "synthetic-notify-value-canary") || strings.Contains(finding.Fix, "synthetic-notify-value-canary") {
					t.Error("warning echoed submitted malformed notify content")
				}
			}
			if !found || got.Status != ownereye.StatusFail {
				t.Errorf("unknown field warning/budget failure missing: %+v", got)
			}
		})
	}
}
