package interactionevents

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func suggestionFixture(impression, suggestion, family, path string, rank int) SuggestionEnvelope {
	return SuggestionEnvelope{
		SchemaVersion: SuggestionSchemaVersion, ImpressionID: impression,
		SuggestionID: suggestion, Family: family, Source: "matrix_index",
		SourceSession: "session-1", EvidenceID: "evidence-1", ProjectID: "project-1",
		Provider: "codex", Account: "profile-a", Model: "gpt-6-sol", Rank: rank,
		Reason: "recent", Scorer: "deterministic", ScorerVersion: "v1",
		TransitionID: "transition-1", GenerationPath: path, CacheState: "miss",
		PrivacyMode: "standard", Surface: "chat", Producer: "go_test",
	}
}

func TestSuggestionEnvelopeIsContentFreeAndStageBound(t *testing.T) {
	forbidden := map[string]bool{
		"Text": true, "Prompt": true, "Draft": true, "Response": true,
		"Transcript": true, "Body": true, "Path": true, "Arguments": true,
	}
	for _, typ := range []reflect.Type{reflect.TypeOf(SuggestionEnvelope{}), reflect.TypeOf(SuggestionObservation{})} {
		for i := 0; i < typ.NumField(); i++ {
			if forbidden[typ.Field(i).Name] {
				t.Fatalf("%s exposes forbidden content field %s", typ.Name(), typ.Field(i).Name)
			}
		}
	}

	request := suggestionFixture("imp-1", "", "starter", "history_retrieval", 0)
	if _, err := SuggestionEvent(request, SuggestionObservation{Stage: "generated"}); err != nil {
		t.Fatalf("request-level generated event: %v", err)
	}
	if _, err := SuggestionEvent(request, SuggestionObservation{Stage: "impressed"}); err == nil || !strings.Contains(err.Error(), "suggestion_id") {
		t.Fatalf("candidate stage accepted without binding: %v", err)
	}
	candidate := suggestionFixture("imp-1", "s-1", "starter", "history_retrieval", 1)
	candidate.CostMicros = 4
	if _, err := SuggestionEvent(candidate, SuggestionObservation{Stage: "impressed"}); err == nil || !strings.Contains(err.Error(), "cost_known") {
		t.Fatalf("unqualified cost was accepted: %v", err)
	}
	candidate.CostMicros = 0
	if _, err := SuggestionEvent(candidate, SuggestionObservation{Stage: "edited"}); err == nil {
		t.Fatal("edited event accepted without edit bucket")
	}
	if _, err := SuggestionEvent(candidate, SuggestionObservation{Stage: "rated", Rating: "helpful free text"}); err == nil {
		t.Fatal("rated event accepted a non-contract value")
	}
}

func TestAppendSuggestionPseudonymizesAccountAndIncognitoPersistsNothing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	path := filepath.Join(home, "suggestions.jsonl")
	journal := Journal{Path: path, MaxLines: 20, Now: func() time.Time { return time.Unix(100, 0) }}
	envelope := suggestionFixture("imp-1", "s-1", "smart_reply", "deterministic", 1)
	persisted, err := AppendSuggestion(journal, envelope, SuggestionObservation{Stage: "impressed"})
	if err != nil || !persisted {
		t.Fatalf("append=(%v,%v)", persisted, err)
	}
	events, stats := Read(path)
	if stats.Unique != 1 || len(events) != 1 {
		t.Fatalf("events=%+v stats=%+v", events, stats)
	}
	event := events[0]
	if event.AccountID == "profile-a" || !strings.HasPrefix(event.AccountID, "acct-") || event.AccountIDKind != "hmac-sha256-v1" {
		t.Fatalf("account was not pseudonymized: %+v", event)
	}
	if event.SuggestionID != "s-1" || event.ImpressionID != "imp-1" || event.SuggestionKind != "smart_reply" || event.GenerationPath != "deterministic" {
		t.Fatalf("suggestion identity lost: %+v", event)
	}

	privatePath := filepath.Join(home, "private.jsonl")
	envelope.PrivacyMode = "incognito"
	persisted, err = AppendSuggestion(Journal{Path: privatePath}, envelope, SuggestionObservation{Stage: "impressed"})
	if err != nil || persisted {
		t.Fatalf("incognito append=(%v,%v)", persisted, err)
	}
	if _, err := os.Stat(privatePath); !os.IsNotExist(err) {
		t.Fatalf("Incognito suggestion created journal: %v", err)
	}
}

func TestSuggestionMetricsKeepEligibilityAndOutcomesSeparate(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	path := filepath.Join(home, "events.jsonl")
	journal := Journal{Path: path, MaxLines: 100}
	now := time.Date(2026, 9, 28, 12, 0, 0, 0, time.UTC)
	appendEvent := func(envelope SuggestionEnvelope, stage string, observation SuggestionObservation) {
		t.Helper()
		observation.Stage = stage
		observation.ObservedAt = now
		if ok, err := AppendSuggestion(journal, envelope, observation); err != nil || !ok {
			t.Fatalf("append %s=(%v,%v)", stage, ok, err)
		}
	}

	request1 := suggestionFixture("imp-1", "", "starter", "history_retrieval", 0)
	request1.CandidateCount, request1.LatencyMS = 2, 100
	request1.CacheState, request1.InputTokens, request1.OutputTokens, request1.CostMicros = "hit", 10, 5, 12
	request1.TokensKnown, request1.CostKnown = true, true
	appendEvent(request1, "eligible", SuggestionObservation{})
	appendEvent(request1, "generated", SuggestionObservation{Outcome: "success"})
	first := request1
	first.SuggestionID, first.Rank = "s-1", 1
	second := request1
	second.SuggestionID, second.Rank = "s-2", 2
	for _, stage := range []string{"impressed", "inserted"} {
		appendEvent(first, stage, SuggestionObservation{})
	}
	appendEvent(first, "edited", SuggestionObservation{EditBucket: "small"})
	appendEvent(first, "sent", SuggestionObservation{})
	appendEvent(first, "rated", SuggestionObservation{Rating: "useful"})
	appendEvent(second, "impressed", SuggestionObservation{})
	appendEvent(second, "abandoned", SuggestionObservation{})

	request2 := suggestionFixture("imp-2", "", "smart_reply", "generated_model", 0)
	request2.CandidateCount, request2.LatencyMS, request2.CacheState, request2.CostMicros = 1, 300, "miss", 18
	request2.CostKnown = true
	appendEvent(request2, "eligible", SuggestionObservation{})
	appendEvent(request2, "generated", SuggestionObservation{Outcome: "success"})
	third := request2
	third.SuggestionID, third.Rank = "s-3", 1
	appendEvent(third, "impressed", SuggestionObservation{})
	appendEvent(third, "dismissed", SuggestionObservation{})

	report := BuildReport([]string{path}, now.Add(time.Second), "suggestion")
	m := report.Suggestions
	if m == nil {
		t.Fatal("suggestion metrics missing")
	}
	if m.EligibleRequests != 2 || m.GeneratedRequests != 2 || m.GeneratedCandidates != 3 || m.Impressions != 3 || m.Insertions != 1 || m.Sent != 1 || m.Abandoned != 1 || m.Dismissed != 1 {
		t.Fatalf("funnel=%+v", m.SuggestionFunnel)
	}
	if m.ImpressionToSendRate != 1.0/3.0 || m.InsertionToSendRate != 1 || m.GenerationLatencyP50MS != 100 || m.GenerationLatencyP95MS != 300 {
		t.Fatalf("rates/latency=%+v", m.SuggestionFunnel)
	}
	if m.CacheKnown != 2 || m.CacheHits != 1 || m.CacheHitRate != 0.5 || m.CostCoverage != 1 || m.KnownCostMicros != 30 || m.KnownCostPerSentMicros != 12 || m.SentWithKnownCost != 1 {
		t.Fatalf("cost/cache=%+v", m.SuggestionFunnel)
	}
	if m.EditDistanceDistribution["small"] != 1 || m.Ratings["useful"] != 1 || len(m.Groups) != 2 {
		t.Fatalf("groups=%+v funnel=%+v", m.Groups, m.SuggestionFunnel)
	}
}

func TestSuggestionCandidateRowsDoNotDeduplicateWithinOneImpression(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	path := filepath.Join(home, "events.jsonl")
	journal := Journal{Path: path, MaxLines: 20}
	for rank, id := range []string{"s-1", "s-2"} {
		envelope := suggestionFixture("imp-1", id, "starter", "history_retrieval", rank+1)
		if ok, err := AppendSuggestion(journal, envelope, SuggestionObservation{Stage: "impressed"}); err != nil || !ok {
			t.Fatal(ok, err)
		}
	}
	events, stats := Read(path)
	if len(events) != 2 || stats.Duplicates != 0 {
		t.Fatalf("events=%+v stats=%+v", events, stats)
	}
}

func TestSuggestionIdentifiersArePseudonymizedInDiagnosticExport(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	path := filepath.Join(home, "events.jsonl")
	envelope := suggestionFixture("private-impression", "private-suggestion", "starter", "history_retrieval", 1)
	if ok, err := AppendSuggestion(Journal{Path: path, MaxLines: 20}, envelope, SuggestionObservation{Stage: "impressed"}); err != nil || !ok {
		t.Fatal(ok, err)
	}
	bundle, err := BuildDiagnosticBundle([]string{path}, time.Now(), "suggestion", 20)
	if err != nil || len(bundle.Events) != 1 {
		t.Fatalf("bundle=%+v err=%v", bundle, err)
	}
	encoded, _ := json.Marshal(bundle.Events[0])
	text := string(encoded)
	for _, raw := range []string{"private-impression", "private-suggestion", "evidence-1"} {
		if strings.Contains(text, raw) {
			t.Fatalf("diagnostic retained %q: %s", raw, text)
		}
	}
	if !strings.Contains(text, `"suggestion_id":"xid-`) || !strings.Contains(text, `"impression_id":"xid-`) {
		t.Fatalf("diagnostic lost pseudonymous joins: %s", text)
	}
}
