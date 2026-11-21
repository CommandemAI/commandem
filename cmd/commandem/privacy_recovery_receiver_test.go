package main

import (
	"bytes"
	"context"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/privacyrecovery"
)

func recoveryWireFixture(t *testing.T, retention privacyrecovery.Retention) privacyrecovery.Episode {
	t.Helper()
	d := privacyrecovery.Descriptor{SchemaVersion: 1, ID: "pvr-1234567890abcdef12345678",
		Project: "fixture-project", CreatedAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
		Kind: privacyrecovery.ReviewRequired, Scope: privacyrecovery.Startup, Retention: retention}
	publication := privacyrecovery.Saved
	if retention == privacyrecovery.Ephemeral {
		publication = privacyrecovery.InMemory
	}
	e, err := privacyrecovery.NewEpisode(d, publication, privacyrecovery.NoReason)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestPrivacyRecoveryReceiverPureReviewNeverReadsSupport(t *testing.T) {
	e := recoveryWireFixture(t, privacyrecovery.Ephemeral)
	now := e.Descriptor.CreatedAt.Add(time.Minute)
	request := privacyrecovery.Request{Operation: privacyrecovery.OperationReviewEphemeral,
		Episode: &e, ID: e.Descriptor.ID, ReviewedAt: &now}
	body, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	code := executePrivacyRecoveryReceiver([]string{"__privacy-recovery", "review-ephemeral"}, bytes.NewReader(body), &output,
		func(string) (string, bool) { t.Fatal("pure reducer inspected environment/support"); return "", false })
	var response privacyrecovery.Response
	if code != 0 || json.Unmarshal(output.Bytes(), &response) != nil || response.Reason != privacyrecovery.NoReason || response.Episode == nil {
		t.Fatalf("pure review unavailable: exit=%d report=%s", code, output.String())
	}
	if response.Episode.ReviewState != privacyrecovery.Reviewed || !privacyrecovery.SameDescriptor(e.Descriptor, response.Episode.Descriptor) || response.Episode.ReviewedAt == nil || !response.Episode.ReviewedAt.Equal(now) {
		t.Fatal("review changed immutable identity or failed exact acknowledgement")
	}
}

func TestPrivacyRecoveryReceiverRejectsExtraArgAndMismatchedOperation(t *testing.T) {
	for _, args := range [][]string{
		{"__privacy-recovery", "list", "--root=/untrusted"},
		{"__privacy-recovery", "run"},
		{"__privacy-recovery", "publish"},
	} {
		var output bytes.Buffer
		code := executePrivacyRecoveryReceiver(args, strings.NewReader(`{"operation":"list"}`), &output,
			func(string) (string, bool) { t.Fatal("invalid request reached root inspection"); return "", false })
		var response privacyrecovery.Response
		if json.Unmarshal(output.Bytes(), &response) != nil || response.Reason != privacyrecovery.InvalidDescriptor || response.Episode != nil {
			t.Fatalf("invalid receiver request accepted: exit=%d report=%s", code, output.String())
		}
	}
}

func TestPrivacyRecoveryReceiverRejectsOversizeAndDuplicateInput(t *testing.T) {
	for _, input := range []string{
		strings.Repeat(" ", privacyrecovery.MaxWorkerRequestBytes+1),
		`{"operation":"list","operation":"publish"}`,
		`{"operation":"list","root":"/untrusted"}`,
	} {
		var output bytes.Buffer
		executePrivacyRecoveryReceiver([]string{"__privacy-recovery", "list"}, strings.NewReader(input), &output,
			func(string) (string, bool) { t.Fatal("invalid input inspected support"); return "", false })
		var response privacyrecovery.Response
		if json.Unmarshal(output.Bytes(), &response) != nil || response.Reason != privacyrecovery.InvalidDescriptor {
			t.Fatal("invalid input did not fail closed")
		}
	}
}

func TestPrivacyRecoveryReceiverPrecedesDefaultStartup(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "main.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "main" {
			continue
		}
		first, ok := fn.Body.List[0].(*ast.IfStmt)
		if !ok {
			t.Fatal("receiver is not the first startup boundary")
		}
		assign, ok := first.Init.(*ast.AssignStmt)
		if !ok || len(assign.Rhs) != 1 {
			t.Fatal("first startup guard has no receiver")
		}
		call, ok := assign.Rhs[0].(*ast.CallExpr)
		if !ok {
			t.Fatal("first startup guard is not a call")
		}
		name, ok := call.Fun.(*ast.Ident)
		if !ok || name.Name != "tryPrivacyRecoveryReceiver" {
			t.Fatal("normal startup can run before recovery receiver")
		}
		return
	}
	t.Fatal("main not found")
}

func TestPrivacyRecoveryInboxHealthyAuditFailureAndUnavailable(t *testing.T) {
	old := privacyRecoveryInboxRead
	t.Cleanup(func() { privacyRecoveryInboxRead = old })
	e := recoveryWireFixture(t, privacyrecovery.Standard)
	privacyRecoveryInboxRead = func(context.Context) privacyrecovery.Response {
		return privacyrecovery.Response{SchemaVersion: 1, Episodes: []privacyrecovery.Episode{e}}
	}
	items, err := inboxPrivacyRecoveryErr(t.Context())
	if err != nil || len(items) != 1 || items[0].Kind != "blocked" || items[0].Urgency != urgencyBlocked || items[0].Notify || items[0].PrivacyRecovery == nil || items[0].Ref != e.Descriptor.ID || items[0].Episode != e.Descriptor.ID {
		t.Fatalf("healthy projection lost blocked identity: %#v %v", items, err)
	}
	if items[0].Action != "inbox --kind blocked" ||
		items[0].URL != "commandem://inbox/privacy-recovery/"+e.Descriptor.ID ||
		!strings.Contains(items[0].Detail, "Review the held message") ||
		strings.Contains(items[0].Detail, "Open project to continue") {
		t.Fatal("recovery must lead to review of the held message")
	}
	e.Descriptor.AuditFailed = true
	items, err = inboxPrivacyRecoveryErr(t.Context())
	if err != nil || len(items) != 1 || !items[0].PrivacyRecovery.Descriptor.AuditFailed || !strings.Contains(strings.ToLower(items[0].Detail), "audit") {
		t.Fatal("audit failure hid the original blocked work")
	}
	privacyRecoveryInboxRead = func(context.Context) privacyrecovery.Response {
		return privacyrecovery.Response{SchemaVersion: 1, Reason: privacyrecovery.CorruptSource}
	}
	items, err = inboxPrivacyRecoveryErr(t.Context())
	if err == nil || len(items) != 1 || items[0].PrivacyRecovery != nil || !strings.Contains(items[0].Title, "unavailable") {
		t.Fatal("failed source became empty or actionable as a recovery episode")
	}
	if inboxSourceHealth(map[string]error{"privacy_recovery": err})["privacy_recovery"] != "unavailable" {
		t.Fatal("source health lost read failure")
	}
}
