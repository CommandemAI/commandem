package interactionevents

import (
	"errors"
	"fmt"
	"sort"
	"time"
)

const SuggestionSchemaVersion = 1

var (
	SuggestionFamilies = []string{
		"starter", "generated_prompt", "smart_reply", "model_effort",
		"prompt_quality", "matrix_context", "transition",
	}
	SuggestionStages = []string{
		"eligible", "generated", "impressed", "inserted", "edited",
		"sent", "dismissed", "abandoned", "rated",
	}
	SuggestionGenerationPaths = []string{
		"history_retrieval", "generated_model", "deterministic", "policy",
		"matrix", "transition_plan", "unknown",
	}
)

var (
	suggestionFamilySet = stringSet(SuggestionFamilies)
	suggestionStageSet  = stringSet(SuggestionStages)
	suggestionPathSet   = stringSet(SuggestionGenerationPaths)
	privacyModeSet      = stringSet([]string{"standard", "strict", "incognito", "unknown"})
	cacheStateSet       = stringSet([]string{"none", "hit", "miss", "stale", "unknown"})
	editBucketSet       = stringSet([]string{"none", "tiny", "small", "medium", "large"})
	ratingSet           = stringSet([]string{"useful", "distracting", "stale"})
)

func stringSet(values []string) map[string]bool {
	out := make(map[string]bool, len(values))
	for _, value := range values {
		out[value] = true
	}
	return out
}

// SuggestionEnvelope is the content-free identity and generation context for
// one suggestion impression. Display text is deliberately absent: it stays in
// the transient UI or provider transcript and cannot enter aggregate metrics.
// eligible/generated events are request-level and may omit SuggestionID/Rank;
// candidate-level stages bind both fields to the exact displayed candidate.
type SuggestionEnvelope struct {
	SchemaVersion  int
	ImpressionID   string
	SuggestionID   string
	Family         string
	Source         string
	SourceSession  string
	EvidenceID     string
	ProjectID      string
	Provider       string
	Account        string
	Model          string
	Rank           int
	Reason         string
	Scorer         string
	ScorerVersion  string
	TransitionID   string
	GenerationPath string
	CacheState     string
	CandidateCount int
	LatencyMS      int64
	InputTokens    int64
	OutputTokens   int64
	CostMicros     int64
	TokensKnown    bool
	CostKnown      bool
	PrivacyMode    string
	Surface        string
	Producer       string
}

// SuggestionObservation adds one categorical funnel result. It has no generic
// attribute bag, prompt, draft, response, path, or error text field.
type SuggestionObservation struct {
	Stage        string
	Outcome      string
	FailureClass string
	EditBucket   string
	Rating       string
	ObservedAt   time.Time
	Attempt      int
}

func (e SuggestionEnvelope) validate(stage string) error {
	if e.SchemaVersion == 0 {
		e.SchemaVersion = SuggestionSchemaVersion
	}
	if e.SchemaVersion != SuggestionSchemaVersion {
		return fmt.Errorf("unsupported suggestion schema_version %d", e.SchemaVersion)
	}
	if e.ImpressionID == "" || e.Family == "" || e.Source == "" || e.GenerationPath == "" || e.PrivacyMode == "" || e.Surface == "" || e.Producer == "" {
		return errors.New("impression_id, family, source, generation_path, privacy_mode, surface, and producer are required")
	}
	if !suggestionFamilySet[e.Family] {
		return fmt.Errorf("unknown suggestion family %q", e.Family)
	}
	if !suggestionPathSet[e.GenerationPath] {
		return fmt.Errorf("unknown suggestion generation_path %q", e.GenerationPath)
	}
	if !privacyModeSet[e.PrivacyMode] {
		return fmt.Errorf("unknown suggestion privacy_mode %q", e.PrivacyMode)
	}
	if e.CacheState != "" && !cacheStateSet[e.CacheState] {
		return fmt.Errorf("unknown suggestion cache_state %q", e.CacheState)
	}
	if e.Rank < 0 || e.CandidateCount < 0 || e.LatencyMS < 0 || e.InputTokens < 0 || e.OutputTokens < 0 || e.CostMicros < 0 {
		return errors.New("suggestion numeric fields cannot be negative")
	}
	if !e.TokensKnown && (e.InputTokens != 0 || e.OutputTokens != 0) {
		return errors.New("token counts require tokens_known")
	}
	if !e.CostKnown && e.CostMicros != 0 {
		return errors.New("cost_micros requires cost_known")
	}
	if stage != "eligible" && stage != "generated" && (e.SuggestionID == "" || e.Rank == 0) {
		return errors.New("candidate suggestion stages require suggestion_id and one-based rank")
	}
	return nil
}

// SuggestionEvent validates the suggestion-specific contract and projects it
// into the shared content-free interaction journal schema.
func SuggestionEvent(envelope SuggestionEnvelope, observation SuggestionObservation) (Event, error) {
	if !suggestionStageSet[observation.Stage] {
		return Event{}, fmt.Errorf("unknown suggestion stage %q", observation.Stage)
	}
	if err := envelope.validate(observation.Stage); err != nil {
		return Event{}, err
	}
	if observation.EditBucket != "" {
		if observation.Stage != "edited" || !editBucketSet[observation.EditBucket] {
			return Event{}, errors.New("edit_distance_bucket is valid only for edited and must be none, tiny, small, medium, or large")
		}
	}
	if observation.Stage == "edited" && observation.EditBucket == "" {
		return Event{}, errors.New("edited suggestion event requires edit_distance_bucket")
	}
	if observation.Rating != "" {
		if observation.Stage != "rated" || !ratingSet[observation.Rating] {
			return Event{}, errors.New("rating is valid only for rated and must be useful, distracting, or stale")
		}
	}
	if observation.Stage == "rated" && observation.Rating == "" {
		return Event{}, errors.New("rated suggestion event requires rating")
	}
	accountID := ""
	accountKind := ""
	if envelope.Account != "" {
		var err error
		accountID, err = PseudonymizeAccount(envelope.Account)
		if err != nil {
			return Event{}, fmt.Errorf("pseudonymize suggestion account: %w", err)
		}
		accountKind = "hmac-sha256-v1"
	}
	event := Event{
		SchemaVersion: SchemaVersion, ID: envelope.ImpressionID, Family: "suggestion",
		Stage: observation.Stage, Outcome: observation.Outcome, FailureClass: observation.FailureClass,
		ObservedAt: observation.ObservedAt, Attempt: observation.Attempt,
		ProjectID: envelope.ProjectID, SessionID: envelope.SourceSession,
		TransitionID: envelope.TransitionID, SuggestionID: envelope.SuggestionID,
		ImpressionID: envelope.ImpressionID, EvidenceID: envelope.EvidenceID,
		Provider: envelope.Provider, AccountID: accountID, AccountIDKind: accountKind,
		Model: envelope.Model, Surface: envelope.Surface, Source: envelope.Source,
		Reason: envelope.Reason, PrivacyMode: envelope.PrivacyMode, SuggestionKind: envelope.Family,
		GenerationPath: envelope.GenerationPath, CacheState: envelope.CacheState,
		Scorer: envelope.Scorer, ScorerVersion: envelope.ScorerVersion,
		EditBucket: observation.EditBucket, Rating: observation.Rating,
		ElapsedMS: envelope.LatencyMS, Rank: envelope.Rank, CandidateCount: envelope.CandidateCount,
		InputTokens: envelope.InputTokens, OutputTokens: envelope.OutputTokens, CostMicros: envelope.CostMicros,
		TokensKnown: envelope.TokensKnown, CostKnown: envelope.CostKnown,
		Producer: envelope.Producer, Redaction: "content-free",
	}
	if event.ObservedAt.IsZero() {
		event.ObservedAt = time.Now().UTC()
	}
	if err := event.Validate(); err != nil {
		return Event{}, err
	}
	return event, nil
}

// AppendSuggestion is the shared producer seam. Incognito validates the event
// but creates no journal and returns persisted=false.
func AppendSuggestion(journal Journal, envelope SuggestionEnvelope, observation SuggestionObservation) (bool, error) {
	event, err := SuggestionEvent(envelope, observation)
	if err != nil {
		return false, err
	}
	return journal.Append(event, envelope.PrivacyMode == "incognito")
}

type SuggestionFunnel struct {
	EligibleRequests         int            `json:"eligible_requests"`
	GeneratedRequests        int            `json:"generated_requests"`
	GeneratedCandidates      int            `json:"generated_candidates"`
	GenerationFailures       int            `json:"generation_failures"`
	Impressions              int            `json:"impressions"`
	Insertions               int            `json:"insertions"`
	Edits                    int            `json:"edits"`
	Sent                     int            `json:"sent"`
	Dismissed                int            `json:"dismissed"`
	Abandoned                int            `json:"abandoned"`
	Rated                    int            `json:"rated"`
	ImpressionToSendRate     float64        `json:"impression_to_send_rate"`
	InsertionToSendRate      float64        `json:"insertion_to_send_rate"`
	GenerationLatencyP50MS   int64          `json:"generation_latency_p50_ms"`
	GenerationLatencyP95MS   int64          `json:"generation_latency_p95_ms"`
	CacheKnown               int            `json:"cache_known"`
	CacheHits                int            `json:"cache_hits"`
	CacheHitRate             float64        `json:"cache_hit_rate"`
	CostedGenerations        int            `json:"costed_generations"`
	TokenMeasuredGenerations int            `json:"token_measured_generations"`
	CostCoverage             float64        `json:"cost_coverage"`
	KnownCostMicros          int64          `json:"known_cost_micros"`
	KnownInputTokens         int64          `json:"known_input_tokens"`
	KnownOutputTokens        int64          `json:"known_output_tokens"`
	KnownCostPerSentMicros   float64        `json:"known_cost_per_sent_micros"`
	SentWithKnownCost        int            `json:"sent_with_known_cost"`
	EditDistanceDistribution map[string]int `json:"edit_distance_distribution"`
	Ratings                  map[string]int `json:"ratings"`
}

type SuggestionGroupMetrics struct {
	Family         string `json:"family"`
	GenerationPath string `json:"generation_path"`
	SuggestionFunnel
}

type SuggestionMetrics struct {
	SuggestionFunnel
	Groups []SuggestionGroupMetrics `json:"groups"`
}

type suggestionAccumulator struct {
	funnel           SuggestionFunnel
	seen             map[string]bool
	latencies        []int64
	costKnown        map[string]bool
	costByImpression map[string]int64
	sentByImpression map[string]int
}

func newSuggestionAccumulator() *suggestionAccumulator {
	return &suggestionAccumulator{
		funnel: SuggestionFunnel{
			EditDistanceDistribution: map[string]int{}, Ratings: map[string]int{},
		},
		seen:             map[string]bool{},
		costKnown:        map[string]bool{},
		costByImpression: map[string]int64{},
		sentByImpression: map[string]int{},
	}
}

func (a *suggestionAccumulator) add(event Event) {
	candidate := event.SuggestionID
	key := event.Stage + "\x00" + event.ImpressionID + "\x00" + candidate
	if a.seen[key] {
		return
	}
	a.seen[key] = true
	switch event.Stage {
	case "eligible":
		a.funnel.EligibleRequests++
	case "generated":
		a.funnel.GeneratedRequests++
		a.funnel.GeneratedCandidates += event.CandidateCount
		if event.FailureClass != "" || event.Outcome == "failed" {
			a.funnel.GenerationFailures++
		}
		a.latencies = append(a.latencies, event.ElapsedMS)
		if event.CacheState == "hit" || event.CacheState == "miss" {
			a.funnel.CacheKnown++
			if event.CacheState == "hit" {
				a.funnel.CacheHits++
			}
		}
		if event.CostKnown {
			a.funnel.CostedGenerations++
			a.costKnown[event.ImpressionID] = true
			a.costByImpression[event.ImpressionID] = event.CostMicros
		}
		if event.TokensKnown {
			a.funnel.TokenMeasuredGenerations++
		}
		a.funnel.KnownCostMicros += event.CostMicros
		a.funnel.KnownInputTokens += event.InputTokens
		a.funnel.KnownOutputTokens += event.OutputTokens
	case "impressed":
		a.funnel.Impressions++
	case "inserted":
		a.funnel.Insertions++
	case "edited":
		a.funnel.Edits++
		a.funnel.EditDistanceDistribution[event.EditBucket]++
	case "sent":
		a.funnel.Sent++
		a.sentByImpression[event.ImpressionID]++
	case "dismissed":
		a.funnel.Dismissed++
	case "abandoned":
		a.funnel.Abandoned++
	case "rated":
		a.funnel.Rated++
		a.funnel.Ratings[event.Rating]++
	}
}

func (a *suggestionAccumulator) finish() SuggestionFunnel {
	if a.funnel.Impressions > 0 {
		a.funnel.ImpressionToSendRate = float64(a.funnel.Sent) / float64(a.funnel.Impressions)
	}
	if a.funnel.Insertions > 0 {
		a.funnel.InsertionToSendRate = float64(a.funnel.Sent) / float64(a.funnel.Insertions)
	}
	if a.funnel.CacheKnown > 0 {
		a.funnel.CacheHitRate = float64(a.funnel.CacheHits) / float64(a.funnel.CacheKnown)
	}
	if a.funnel.GeneratedRequests > 0 {
		a.funnel.CostCoverage = float64(a.funnel.CostedGenerations) / float64(a.funnel.GeneratedRequests)
	}
	var sentCost int64
	for impression, sent := range a.sentByImpression {
		if !a.costKnown[impression] {
			continue
		}
		a.funnel.SentWithKnownCost += sent
		sentCost += a.costByImpression[impression]
	}
	if a.funnel.SentWithKnownCost > 0 {
		a.funnel.KnownCostPerSentMicros = float64(sentCost) / float64(a.funnel.SentWithKnownCost)
	}
	sort.Slice(a.latencies, func(i, j int) bool { return a.latencies[i] < a.latencies[j] })
	a.funnel.GenerationLatencyP50MS = percentile(a.latencies, 50)
	a.funnel.GenerationLatencyP95MS = percentile(a.latencies, 95)
	return a.funnel
}

func buildSuggestionMetrics(events []Event) *SuggestionMetrics {
	if len(events) == 0 {
		return nil
	}
	total := newSuggestionAccumulator()
	groups := map[string]*suggestionAccumulator{}
	// The native request truthfully starts with an unknown upstream branch.
	// Resolve only its aggregate group after one exact, unambiguous generation;
	// retained events remain unchanged, and incomplete requests stay unknown.
	type requestKey struct {
		impression, family, project, provider, account, model, surface, source string
		attempt                                                                int
	}
	request := func(e Event) requestKey {
		return requestKey{e.ImpressionID, e.SuggestionKind, e.ProjectID, e.Provider,
			e.AccountID, e.Model, e.Surface, e.Source, e.Attempt}
	}
	resolved := map[requestKey]string{}
	ambiguous := map[requestKey]bool{}
	for _, event := range events {
		if event.SuggestionKind != "smart_reply" || event.Stage != "generated" ||
			event.GenerationPath == "unknown" || !suggestionPathSet[event.GenerationPath] {
			continue
		}
		key := request(event)
		if previous, ok := resolved[key]; ok && previous != event.GenerationPath {
			ambiguous[key] = true
		}
		resolved[key] = event.GenerationPath
	}
	for _, event := range events {
		if event.SuggestionKind == "" || event.GenerationPath == "" {
			continue
		}
		total.add(event)
		if event.SuggestionKind == "smart_reply" && event.Stage == "eligible" && event.GenerationPath == "unknown" {
			key := request(event)
			if path := resolved[key]; path != "" && !ambiguous[key] {
				event.GenerationPath = path
			}
		}
		key := event.SuggestionKind + "\x00" + event.GenerationPath
		group := groups[key]
		if group == nil {
			group = newSuggestionAccumulator()
			groups[key] = group
		}
		group.add(event)
	}
	if len(total.seen) == 0 {
		return nil
	}
	metrics := &SuggestionMetrics{SuggestionFunnel: total.finish()}
	keys := make([]string, 0, len(groups))
	for key := range groups {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		separator := 0
		for separator < len(key) && key[separator] != 0 {
			separator++
		}
		metrics.Groups = append(metrics.Groups, SuggestionGroupMetrics{
			Family: key[:separator], GenerationPath: key[separator+1:],
			SuggestionFunnel: groups[key].finish(),
		})
	}
	return metrics
}
