package agents

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/privacygate"
	"github.com/CommandemAI/commandem/internal/privacyrecovery"
)

func recoveryPublisherControl(t *testing.T) (*int, *string) {
	t.Helper()
	old := privacyRecoveryPublish
	calls, root := new(int), new(string)
	privacyRecoveryPublish = func(_ context.Context, captured string, episode privacyrecovery.Episode) privacyrecovery.Response {
		*calls = *calls + 1
		*root = captured
		return privacyrecovery.Response{SchemaVersion: 1, Episode: &episode}
	}
	t.Cleanup(func() { privacyRecoveryPublish = old })
	return calls, root
}

func TestPrivacyRecoveryOnlyFinalBoundaryPublishesOnce(t *testing.T) {
	calls, _ := recoveryPublisherControl(t)
	failure := newPrivacyPreflightFailure(ChatOpts{Project: "fixture-project", PrivacyMode: "standard"}, &privacygate.Refusal{AckRequired: true}, privacyRecoveryStartup)
	pure := privacyChatEvent(ChatEvent{}, failure, "startup")
	if pure.Privacy == nil || pure.PrivacyRecovery != nil || pure.PrivacyRecoveryItem != nil || *calls != 0 {
		t.Fatal("pure classifier published or lost its three-key privacy value")
	}
	privacyRecoveryChatEvent(ChatEvent{Event: "notice"}, failure, "startup")
	if *calls != 0 {
		t.Fatal("non-final event published")
	}
	first := privacyRecoveryChatEvent(ChatEvent{Event: "error"}, errors.Join(errors.New("outer"), failure), "startup")
	second := privacyRecoveryChatEvent(ChatEvent{Event: "error"}, failure, "startup")
	if *calls != 1 || first.PrivacyRecovery == nil || first.PrivacyRecoveryItem == nil || second.PrivacyRecovery == nil || first.PrivacyRecovery.Descriptor.ID != second.PrivacyRecovery.Descriptor.ID {
		t.Fatal("same typed failure did not preserve one published recovery identity")
	}
	if first.PrivacyRecoveryItem.Notify || first.PrivacyRecoveryItem.Ref != first.PrivacyRecovery.Descriptor.ID || first.PrivacyRecoveryItem.Episode != first.PrivacyRecovery.Descriptor.ID {
		t.Fatal("canonical item identity/notification contract lost")
	}
}

func TestPrivacyRecoveryRetentionAndRootAreCapturedAtFailure(t *testing.T) {
	calls, publishedRoot := recoveryPublisherControl(t)
	firstRoot, laterRoot := t.TempDir(), t.TempDir()
	t.Setenv("COMMANDEM_HOME", firstRoot)
	opts := ChatOpts{Project: "fixture-project", PrivacyMode: "standard"}
	failure := newPrivacyPreflightFailure(opts, &privacygate.Refusal{}, privacyRecoveryTurn)
	opts.Incognito, opts.PrivacyMode = true, "incognito"
	t.Setenv("COMMANDEM_HOME", laterRoot)
	event := privacyRecoveryChatEvent(ChatEvent{Event: "error"}, failure, "turn")
	if *calls != 1 || *publishedRoot != firstRoot || event.PrivacyRecovery == nil || event.PrivacyRecovery.Descriptor.Retention != privacyrecovery.Standard {
		t.Fatal("mutable caller/environment relabeled the captured failure")
	}
	for _, private := range []ChatOpts{
		{Project: "fixture-project", Incognito: true},
		{Project: "fixture-project", PrivacyMode: "incognito"},
		{Project: "fixture-project", PrivacyMode: "unknown-mode"},
	} {
		e := privacyRecoveryChatEvent(ChatEvent{Event: "error"}, newPrivacyPreflightFailure(private, &privacygate.Refusal{}, privacyRecoveryStartup), "startup")
		if e.PrivacyRecovery == nil || e.PrivacyRecovery.Descriptor.Retention != privacyrecovery.Ephemeral || e.PrivacyRecovery.Publication != privacyrecovery.InMemory {
			t.Fatal("private/unknown mode did not remain ephemeral")
		}
	}
	if *calls != 1 {
		t.Fatal("private or unknown retention invoked persistence")
	}
}

func TestPrivacyRecoveryUnknownPublicationIsNeverReplayed(t *testing.T) {
	old := privacyRecoveryPublish
	t.Cleanup(func() { privacyRecoveryPublish = old })
	calls := 0
	privacyRecoveryPublish = func(context.Context, string, privacyrecovery.Episode) privacyrecovery.Response {
		calls++
		return privacyrecovery.Response{SchemaVersion: 1, Reason: privacyrecovery.Deadline, Unknown: true}
	}
	failure := newPrivacyPreflightFailure(ChatOpts{Project: "fixture-project"}, &privacygate.Refusal{}, privacyRecoveryTurn)
	a := privacyRecoveryChatEvent(ChatEvent{Event: "error"}, failure, "turn")
	b := privacyRecoveryChatEvent(ChatEvent{Event: "error"}, failure, "turn")
	if calls != 1 || a.PrivacyRecovery == nil || b.PrivacyRecovery == nil || a.PrivacyRecovery.Publication != privacyrecovery.PersistenceUnknown || a.PrivacyRecovery.Descriptor.ID != b.PrivacyRecovery.Descriptor.ID {
		t.Fatal("unknown mutation was replayed, discarded or called saved")
	}
}

func TestPrivacyRecoveryMixedBatchSharesIdentityAcrossEmissionOrder(t *testing.T) {
	calls, _ := recoveryPublisherControl(t)
	origins := []privacyQueuedOrigin{{Origin: "owner", MessageID: "ordinary"}, {Origin: "owner", MessageID: "correction", steering: true}}
	if privacyRecoveryBatchScope(origins) != privacyRecoveryMixed {
		t.Fatal("mixed batch was relabeled as one origin")
	}
	for _, order := range [][]string{{"turn", "steer"}, {"steer", "turn"}} {
		failure := newPrivacyPreflightFailure(ChatOpts{Project: "fixture-project"}, &privacygate.Refusal{}, privacyRecoveryBatchScope(origins))
		var id string
		for _, phase := range order {
			kind := "error"
			if phase == "steer" {
				kind = "steer_failed"
			}
			e := privacyRecoveryChatEvent(ChatEvent{Event: kind, UserMessageID: phase}, failure, phase)
			if e.PrivacyRecovery == nil || e.PrivacyRecovery.Descriptor.Scope != privacyrecovery.Mixed || e.Privacy.Phase != phase || e.UserMessageID != phase || e.PrivacyRecoveryItem == nil || strings.TrimSuffix(e.PrivacyRecoveryItem.Title, ".") != "A combined input was not sent" {
				t.Fatal("per-origin wire phase changed the shared dispatch descriptor")
			}
			if id != "" && id != e.PrivacyRecovery.Descriptor.ID {
				t.Fatal("one batch created multiple occurrence IDs")
			}
			id = e.PrivacyRecovery.Descriptor.ID
		}
	}
	if *calls != 2 {
		t.Fatal("publication was not once per independent failed batch")
	}
	if privacyRecoveryBatchScope([]privacyQueuedOrigin{{}}) != privacyRecoveryUnknown {
		t.Fatal("missing metadata defaulted to ordinary input")
	}
}

func TestPrivacyRecoveryEarlyWriterFailureKeepsCapturedContext(t *testing.T) {
	calls, _ := recoveryPublisherControl(t)
	origins := []privacyQueuedOrigin{{Origin: "owner", MessageID: "correction", steering: true}}
	_, err := privacyClaudeWrite(ChatOpts{Project: "fixture-project", Incognito: true}, origins, []byte("PRIVATE_INPUT_CANARY"), io.Discard)
	var typed *privacyPreflightFailure
	if !errors.As(err, &typed) {
		t.Fatal("early unsupported writer lost typed failure")
	}
	e := privacyRecoveryChatEvent(ChatEvent{Event: "steer_failed", UserMessageID: "correction"}, err, "steer")
	if *calls != 0 || e.PrivacyRecovery == nil || e.PrivacyRecovery.Descriptor.Scope != privacyrecovery.Steer || e.PrivacyRecovery.Descriptor.Retention != privacyrecovery.Ephemeral {
		t.Fatal("early writer failure lost project/scope/private retention")
	}
	wire, _ := json.Marshal(e.PrivacyRecovery)
	if strings.Contains(string(wire), "PRIVATE_INPUT_CANARY") || strings.Contains(string(wire), "correction") {
		t.Fatal("input or queued message identity entered recovery descriptor")
	}
}

func TestPrivacyRecoveryContinuationAndMissingContextAreTruthful(t *testing.T) {
	calls, _ := recoveryPublisherControl(t)
	opts := ChatOpts{Project: "fixture-project", Incognito: true, privacyRecoveryContinuation: true}
	failure := newPrivacyPreflightFailure(opts, &privacygate.Refusal{}, privacyRecoveryTurnScope(opts))
	e := privacyRecoveryChatEvent(ChatEvent{Event: "error"}, &privacyContinuationFailure{cause: failure}, "turn")
	if e.PrivacyRecovery == nil || e.PrivacyRecovery.Descriptor.Scope != privacyrecovery.Continuation || !strings.Contains(e.Message, "original request was already accepted") {
		t.Fatal("continuation refusal denied the original input")
	}
	legacy := privacyRecoveryChatEvent(ChatEvent{Event: "error"}, &privacyPreflightFailure{cause: &privacygate.Refusal{}}, "turn")
	if legacy.PrivacyRecovery != nil || *calls != 0 || !strings.Contains(legacy.Message, "coverage is incomplete") {
		t.Fatal("missing constructor context implied Standard persistence")
	}
	if newPrivacyPreflightFailure(ChatOpts{Project: "/raw/background/path"}, &privacygate.Refusal{}, privacyRecoveryNonChat).recovery != nil {
		t.Fatal("background run invented a duplicate chat episode")
	}
}

type recoveryAuditFailure struct{ cause error }

func (e *recoveryAuditFailure) Error() string             { return "PRIVATE_AUDIT_CAUSE_CANARY" }
func (e *recoveryAuditFailure) Unwrap() error             { return e.cause }
func (e *recoveryAuditFailure) PrivacyAuditCause() string { return "audit_write_failed" }

func TestPrivacyRecoveryAuditHealthDoesNotReplacePolicyDisposition(t *testing.T) {
	recoveryPublisherControl(t)
	failure := newPrivacyPreflightFailure(ChatOpts{Project: "fixture-project"},
		&recoveryAuditFailure{cause: &privacygate.Refusal{AckRequired: true}}, privacyRecoveryStartup)
	e := privacyRecoveryChatEvent(ChatEvent{Event: "error"}, failure, "startup")
	if e.Privacy == nil || e.Privacy.Kind != "review_required" || !e.Privacy.AuditFailed ||
		e.PrivacyRecovery == nil || e.PrivacyRecovery.Descriptor.Kind != privacyrecovery.ReviewRequired || !e.PrivacyRecovery.Descriptor.AuditFailed {
		t.Fatal("audit failure replaced or hid the original review-required refusal")
	}
	body, err := json.Marshal(e)
	if err != nil || strings.Contains(string(body), "PRIVATE_AUDIT_CAUSE_CANARY") {
		t.Fatal("raw audit cause escaped the fixed wire presentation")
	}
	invalid := privacyRecoveryChatEvent(ChatEvent{Event: "error"}, newPrivacyPreflightFailure(ChatOpts{Project: "/PRIVATE_PATH_CANARY"}, &privacygate.Refusal{}, privacyRecoveryStartup), "startup")
	body, _ = json.Marshal(invalid)
	if invalid.PrivacyRecovery != nil || strings.Contains(string(body), "PRIVATE_PATH_CANARY") || !strings.Contains(invalid.Message, "coverage is incomplete") {
		t.Fatal("unsafe project label was saved or hidden as complete coverage")
	}
}
