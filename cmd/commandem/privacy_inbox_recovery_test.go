//go:build darwin || linux

package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/privacy"
	"github.com/CommandemAI/commandem/internal/privacygate"
	"github.com/CommandemAI/commandem/internal/privacyreceipt"
)

// These controls reuse the real private fixture and production boundaries.
// No provider may run in any arm; only the blocked arm enters the chat handler.
func privacyInboxItems(t *testing.T) []inboxItem {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	items, failures := gatherInboxStatus(ctx, time.Now().Add(-time.Hour), "", true)
	if ctx.Err() != nil || len(failures) != 0 {
		t.Fatalf("INSTRUMENT_INVALID: private Inbox read did not complete cleanly: %v", failures)
	}
	var selected []inboxItem
	for _, item := range items {
		if item.Project == "web-privacy-fixture" {
			selected = append(selected, item)
		}
	}
	return selected
}

func privacyInboxNoProvider(t *testing.T, marker string) {
	t.Helper()
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("INSTRUMENT_INVALID: a provider ran or tripwire state is unreadable")
	}
}

func TestPrivacyBlockedChatAppearsInInboxWithoutApproval(t *testing.T) {
	_, marker := webPrivacyErrorFixture(t, "categories = [\"customer_data\"]\n")
	events := webPrivacyErrorRequest(t, newTestWebServer(t), `{"project":"web-privacy-fixture","message":"PRIVATE_INBOX_PROMPT_CANARY","agent":"claude","privacy_mode":"standard"}`)
	privacyInboxNoProvider(t, marker)
	if len(events) != 1 || webPrivacyErrorString(t, events[0], "event") != "error" || !strings.Contains(string(events[0]["privacy"]), "review_required") {
		t.Fatal("INSTRUMENT_INVALID: expected typed startup privacy refusal was not delivered")
	}
	items := privacyInboxItems(t)
	if len(items) != 1 {
		t.Errorf("PRIVACY_INBOX_BLOCKER_MISSING: one refused chat attempt must appear even without pending tool approval; got %d", len(items))
		return
	}
	item := items[0]
	if item.Kind != "blocked" || item.Ref == "" || item.Episode == "" {
		t.Error("PRIVACY_INBOX_IDENTITY: final privacy refusal needs a stable actionable episode")
	}
	if item.Action == "" || strings.HasPrefix(item.Action, "approve-tool ") {
		t.Error("PRIVACY_INBOX_RECOVERY: blocked privacy work is not a pending tool approval")
	}
	if strings.Contains(item.Title+item.Detail+item.Action+item.URL, "PRIVATE_INBOX_PROMPT_CANARY") {
		t.Error("PRIVACY_INBOX_CONTENT: prompt content must not enter the recovery item")
	}
	again := privacyInboxItems(t)
	if len(again) != 1 || again[0].Ref != item.Ref || again[0].Episode != item.Episode {
		t.Error("PRIVACY_INBOX_DUPLICATE: reading twice must preserve the same single episode")
	}
	privacyInboxNoProvider(t, marker)
}

func TestPrivacyAllowedCheckDoesNotCreateInboxBlocker(t *testing.T) {
	root, marker := webPrivacyErrorFixture(t, "classification = \"internal\"\n")
	result, err := privacygate.Check(privacygate.Request{
		Project: "web-privacy-fixture", WorkingDir: filepath.Join(root, "project"),
		Provider: "claude", Account: "default", PrivacyMode: "standard",
		ProfileHome: filepath.Join(root, "profile"), RuntimeHome: filepath.Join(root, "profile"),
	})
	if err != nil || result.Decision.Decision != privacy.DecisionAllow {
		t.Fatalf("INSTRUMENT_INVALID: ordinary privacy admission was not delivered: %v", err)
	}
	if items := privacyInboxItems(t); len(items) != 0 {
		t.Errorf("PRIVACY_INBOX_FALSE_ALLOW_ALERT: admitted request produced %d items", len(items))
	}
	privacyInboxNoProvider(t, marker)
}

func TestPrivacyAdmittedOverrideAuditDoesNotCreateInboxBlocker(t *testing.T) {
	root, marker := webPrivacyErrorFixture(t, "categories = [\"customer_data\"]\n")
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	project, err := filepath.EvalSymlinks(filepath.Join(root, "project"))
	if err != nil {
		t.Fatal("INSTRUMENT_INVALID: private project canonicalization failed")
	}
	settings := "[privacy]\nproject_override_schema=1\n[[privacy.project_overrides]]\nproject_name=\"web-privacy-fixture\"\ncanonical_root=\"" + project + "\"\nallow_sensitive_review=true\nallow_classified_posture=false\n"
	if err := os.WriteFile(filepath.Join(root, "state", "settings.toml"), []byte(settings), 0600); err != nil {
		t.Fatal("INSTRUMENT_INVALID: private owner settings could not be written")
	}
	profile := filepath.Join(root, "profile")
	opts := agents.ChatOpts{Project: "web-privacy-fixture", WorkingDir: project,
		Account: "default", AgentHome: profile, PrivacyProfileHome: profile, PrivacyMode: "standard"}
	authorization, err := captureChatPrivacyAuthorization(privacyOverrideChatCmd(t,
		"--authorize-project-privacy", "--privacy-override-client=chat-v1"), "claude", opts)
	if err != nil || authorization == nil {
		t.Fatalf("INSTRUMENT_INVALID: explicit private owner capture failed: %v", err)
	}
	disclosed := 0
	result, err := privacygate.Check(privacygate.Request{Project: opts.Project, WorkingDir: project,
		Provider: "claude", Account: "default", ProfileHome: profile, RuntimeHome: profile,
		PrivacyMode: "standard", OpaqueWorkspace: true, OverrideAuthorization: authorization,
		OverrideOrigin: "owner", OverrideDisclose: func(privacygate.OverrideDisclosure) error { disclosed++; return nil },
	})
	if err != nil || disclosed != 1 || result.Decision.Decision != privacy.DecisionRequireAck {
		t.Fatalf("INSTRUMENT_INVALID: original review requirement was not explicitly admitted: err=%v uses=%d", err, disclosed)
	}
	receipts, err := privacyreceipt.Recent(10)
	if err != nil || len(receipts) != 1 || receipts[0].Decision != string(privacy.DecisionRequireAck) {
		t.Fatal("INSTRUMENT_INVALID: opposing raw review audit was not delivered")
	}
	if items := privacyInboxItems(t); len(items) != 0 {
		t.Errorf("PRIVACY_INBOX_FALSE_OVERRIDE_ALERT: final admitted override produced %d items", len(items))
	}
	privacyInboxNoProvider(t, marker)
}
