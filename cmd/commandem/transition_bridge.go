package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/continuationrelay"
	"github.com/CommandemAI/commandem/internal/privacygate"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
	"github.com/CommandemAI/commandem/internal/sources/claude"
	"github.com/CommandemAI/commandem/internal/sources/codex"
	"github.com/CommandemAI/commandem/internal/sources/gemini"
	"github.com/CommandemAI/commandem/internal/transitionplan"
)

const bridgeVisibleTurns = 24

const handbackEvidencePrefix = "quota-handback:"

type transitionPreviewResult struct {
	SchemaVersion int                          `json:"schema_version"`
	Plan          transitionplan.Plan          `json:"plan"`
	Preview       transitionplan.BridgePreview `json:"preview"`
}

type transitionReviewEvidence struct {
	Plan    transitionplan.Plan                  `json:"plan"`
	Preview transitionplan.BridgePreview         `json:"preview"`
	Review  transitionplan.BridgeReview          `json:"review"`
	Current transitionplan.CurrentBridgeEvidence `json:"current"`
}

type transitionReviewResult struct {
	SchemaVersion int                           `json:"schema_version"`
	Evidence      transitionReviewEvidence      `json:"evidence"`
	Reviewed      transitionplan.ReviewedBridge `json:"reviewed"`
	Armed         *transitionRelayArmSummary    `json:"armed,omitempty"`
}

type transitionDeliveryInput struct {
	SchemaVersion int                                     `json:"schema_version"`
	Review        transitionReviewResult                  `json:"review"`
	Acceptance    transitionplan.BridgeDeliveryAcceptance `json:"acceptance"`
}

type transitionDeliveryResult struct {
	SchemaVersion int    `json:"schema_version"`
	TransitionID  string `json:"transition_id"`
	ManifestID    string `json:"manifest_id"`
	OwnerID       string `json:"owner_id"`
	SessionID     string `json:"session_id"`
	TurnID        string `json:"turn_id"`
	TurnSequence  int    `json:"turn_sequence"`
	Duplicate     bool   `json:"duplicate"`
}

type transitionRelayArmSummary struct {
	RunID             string `json:"run_id"`
	ReviewRevision    string `json:"review_revision"`
	LimitRuleRevision string `json:"limit_rule_revision"`
	Status            string `json:"status"`
}

func cmdTransitionReview(cmd *cobra.Command, jsonOut, acknowledged bool) int {
	path, _ := cmd.Flags().GetString("preview-file")
	selected, _ := cmd.Flags().GetStringSlice("select")
	startClean, _ := cmd.Flags().GetBool("start-clean")
	armRun, _ := cmd.Flags().GetString("arm-run")
	if strings.TrimSpace(path) == "" {
		return transitionReviewInputError(jsonOut, "preview_file_required")
	}
	if startClean && len(selected) > 0 {
		return transitionReviewInputError(jsonOut, "start_clean_with_selection")
	}
	if !startClean && len(selected) == 0 {
		return transitionReviewInputError(jsonOut, "selection_required")
	}
	preview, err := readTransitionPreview(path)
	if err != nil {
		return transitionReviewInputError(jsonOut, "preview_invalid")
	}
	current, err := currentBridgeEvidence(preview.Plan, preview.Preview, acknowledged)
	if err != nil {
		if jsonOut {
			_ = emitJSON(map[string]any{"schema_version": transitionplan.BridgeSchemaVersion,
				"error": map[string]any{"code": "review_revalidation_failed", "message": "current Matrix or privacy evidence could not be revalidated"}})
		} else {
			fmt.Fprintln(os.Stderr, "commandem: transition review:", err)
		}
		return 1
	}
	review := transitionplan.BridgeReview{SchemaVersion: transitionplan.BridgeSchemaVersion,
		TransitionID: preview.Plan.TransitionID, PlanRevision: preview.Plan.PlanRevision,
		PreviewRevision: preview.Preview.PreviewRevision, SelectedIDs: append([]string(nil), selected...),
		StartClean: startClean}
	reviewed := transitionplan.RenderReviewedBridge(preview.Plan, preview.Preview, review, current)
	result := transitionReviewResult{SchemaVersion: transitionplan.BridgeSchemaVersion,
		Evidence: transitionReviewEvidence{Plan: preview.Plan, Preview: preview.Preview, Review: review, Current: current},
		Reviewed: reviewed}
	if strings.TrimSpace(armRun) != "" {
		if reviewed.Status != "ready" {
			return emitTransitionRelayArmError(jsonOut, "review_not_ready", "the reviewed bridge is not ready")
		}
		if startClean || reviewed.Payload == "" {
			return emitTransitionRelayArmError(jsonOut, "review_payload_required", "Start clean cannot arm a Matrix quota relay")
		}
		armed, armErr := armReviewedQuotaRelay(strings.TrimSpace(armRun), result.Evidence, reviewed)
		if armErr != nil {
			return emitTransitionRelayArmError(jsonOut, "relay_arm_failed", armErr.Error())
		}
		result.Armed = &transitionRelayArmSummary{RunID: armed.RunID, ReviewRevision: armed.ReviewRevision,
			LimitRuleRevision: armed.LimitRuleRevision, Status: armed.Status}
	}
	captureOutput := reviewed.Status == "ready"
	if jsonOut {
		if emitJSON(result) != 0 {
			captureOutput = false
		}
	} else if reviewed.Status == "ready" {
		if startClean {
			fmt.Printf("Transition %s reviewed · Start clean (no Matrix payload)\n", preview.Plan.TransitionID)
		} else {
			fmt.Printf("Transition %s reviewed · %d bytes · ~%d tokens · %s\n",
				preview.Plan.TransitionID, reviewed.PayloadBytes, reviewed.TokenEstimate, reviewed.PayloadRevision)
		}
		if result.Armed != nil {
			fmt.Printf("  Armed one reviewed quota relay for run %s · %s\n", result.Armed.RunID, result.Armed.ReviewRevision)
		}
	} else if reviewed.Error != nil {
		fmt.Fprintf(os.Stderr, "commandem: transition review: %s\n", reviewed.Error.Code)
	}
	if reviewed.Status != "ready" {
		return 1
	}
	if captureOutput {
		matrixLearningAfterOutput(func(ctx context.Context) { matrixLearningReview(ctx, result) })
	}
	return 0
}

// cmdTransitionDeliver is the Task 5 request-boundary seal. The app invokes
// it only after its proxy-stdin write succeeds and a fresh provider session id
// is known. The command recomputes current Matrix/privacy evidence, rerenders
// the reviewed payload, and atomically records one delivered manifest. It does
// not launch a provider or resend any bytes.
func cmdTransitionDeliver(cmd *cobra.Command, jsonOut bool) int {
	path, _ := cmd.Flags().GetString("delivery-file")
	if strings.TrimSpace(path) == "" {
		return transitionDeliveryError(jsonOut, 2, "delivery_file_required")
	}
	input, err := readTransitionDelivery(path)
	if err != nil {
		return transitionDeliveryError(jsonOut, 2, "delivery_invalid")
	}
	evidence := input.Review.Evidence
	acknowledged := evidence.Current.DestinationPrivacy.Acknowledged
	current, err := currentBridgeEvidence(evidence.Plan, evidence.Preview, acknowledged)
	if err != nil {
		return transitionDeliveryError(jsonOut, 1, "delivery_revalidation_failed")
	}
	manifest, manifestID, duplicate, err := transitionplan.WriteBridgeDelivery(
		evidence.Plan, evidence.Preview, evidence.Review, current,
		input.Review.Reviewed, input.Acceptance)
	if err != nil {
		return transitionDeliveryError(jsonOut, 1, "delivery_not_proven")
	}
	result := transitionDeliveryResult{SchemaVersion: transitionplan.BridgeSchemaVersion,
		TransitionID: evidence.Plan.TransitionID, ManifestID: manifestID,
		OwnerID: manifest.RunID, SessionID: manifest.SessionID, TurnID: manifest.TurnID,
		TurnSequence: manifest.TurnSeq, Duplicate: duplicate}
	return matrixLearningFinishDelivery(result, jsonOut, func(ctx context.Context) {
		matrixLearningDelivery(ctx, input.Review, manifest, manifestID)
	})
}

func transitionDeliveryError(jsonOut bool, exit int, code string) int {
	if jsonOut {
		_ = emitJSON(map[string]any{"schema_version": transitionplan.BridgeSchemaVersion,
			"error": map[string]any{"code": code, "message": "reviewed Matrix delivery could not be proven"}})
	} else {
		fmt.Fprintln(os.Stderr, "commandem: transition deliver:", code)
	}
	return exit
}

func readTransitionDelivery(path string) (transitionDeliveryInput, error) {
	var reader io.Reader
	if path == "-" {
		reader = os.Stdin
	} else {
		file, err := os.Open(path)
		if err != nil {
			return transitionDeliveryInput{}, err
		}
		defer file.Close()
		reader = file
	}
	decoder := json.NewDecoder(io.LimitReader(reader, 8<<20))
	var input transitionDeliveryInput
	if err := decoder.Decode(&input); err != nil {
		return transitionDeliveryInput{}, err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return transitionDeliveryInput{}, errors.New("delivery must contain exactly one JSON object")
	}
	if input.SchemaVersion != transitionplan.BridgeSchemaVersion ||
		input.Review.SchemaVersion != transitionplan.BridgeSchemaVersion ||
		input.Review.Evidence.Plan.TransitionID == "" ||
		input.Acceptance.SchemaVersion != transitionplan.BridgeSchemaVersion {
		return transitionDeliveryInput{}, errors.New("delivery schema or transition identity is invalid")
	}
	return input, nil
}

func armReviewedQuotaRelay(runID string, evidence transitionReviewEvidence, reviewed transitionplan.ReviewedBridge) (continuationrelay.ReviewedRelay, error) {
	store, err := agents.LoadStore()
	if err != nil {
		return continuationrelay.ReviewedRelay{}, fmt.Errorf("load run store: %w", err)
	}
	run := store.GetRun(runID)
	if run == nil {
		return continuationrelay.ReviewedRelay{}, errors.New("run does not exist")
	}
	near := run.NearLimitRoute
	if near == nil || near.State != "prepared" && near.State != "ready_to_failover" {
		return continuationrelay.ReviewedRelay{}, errors.New("run has no prepared quota route")
	}
	if run.LimitRuleRevision == "" || near.RuleRevision != run.LimitRuleRevision {
		return continuationrelay.ReviewedRelay{}, errors.New("prepared quota route does not match the run's limit rule")
	}
	if evidence.Plan.Source == nil {
		return continuationrelay.ReviewedRelay{}, errors.New("review has no exact source identity")
	}
	source, destination := *evidence.Plan.Source, evidence.Plan.Destination
	if run.Project != source.ProjectID || run.Project != destination.ProjectID || source.Workspace != destination.Workspace {
		return continuationrelay.ReviewedRelay{}, errors.New("review does not stay within the run's project and workspace")
	}
	if run.SessionID == "" || source.Session.Kind != "native" || source.Session.NativeSessionID != run.SessionID {
		return continuationrelay.ReviewedRelay{}, errors.New("review does not bind the run's current native session")
	}
	if destination.Session.Kind != "fresh" || destination.Session.NativeSessionID != "" || destination.Session.MatrixNodeID != "" {
		return continuationrelay.ReviewedRelay{}, errors.New("review destination is not a fresh session")
	}
	if identityDispatchName(source) != near.SourceIdentity || identityDispatchName(destination) != near.DestinationIdentity {
		return continuationrelay.ReviewedRelay{}, errors.New("review identities do not match the prepared quota route")
	}
	if identityDispatchName(source) != failoverIdentity(roleRow{Agent: run.Agent, Account: run.Account, Model: run.Model}) {
		return continuationrelay.ReviewedRelay{}, errors.New("review source does not match the run's active provider identity")
	}
	record := continuationrelay.ReviewedRelay{SchemaVersion: continuationrelay.SchemaVersion,
		RunID: run.RunID, LimitRuleRevision: run.LimitRuleRevision,
		SourceSignalRevision: near.SourceSignalRevision, DestinationSignalRevision: near.DestinationSignalRevision,
		Evidence: continuationrelay.BridgeEvidence{Plan: evidence.Plan, Preview: evidence.Preview,
			Review: evidence.Review, Current: evidence.Current},
		Reviewed: reviewed, Status: continuationrelay.ReviewedRelayArmed, ArmedAt: time.Now().UTC()}
	return continuationrelay.WriteReviewedRelay(record)
}

func identityDispatchName(identity transitionplan.Identity) string {
	model := identity.RequestedModel
	if model == "" {
		model = identity.ResolvedModel
	}
	return failoverIdentity(roleRow{Agent: identity.Provider, Account: identity.Account, Model: model})
}

func emitTransitionRelayArmError(jsonOut bool, code, message string) int {
	if jsonOut {
		_ = emitJSON(map[string]any{"schema_version": transitionplan.BridgeSchemaVersion,
			"error": map[string]any{"code": code, "message": message}})
	} else {
		fmt.Fprintln(os.Stderr, "commandem: transition review:", message)
	}
	return 1
}

func transitionReviewInputError(jsonOut bool, code string) int {
	if jsonOut {
		_ = emitJSON(map[string]any{"schema_version": transitionplan.BridgeSchemaVersion,
			"error": map[string]any{"code": code, "message": "transition review input is incomplete or invalid"}})
	} else {
		fmt.Fprintln(os.Stderr, "commandem: transition review: input is incomplete or invalid ("+code+")")
	}
	return 2
}

func readTransitionPreview(path string) (transitionPreviewResult, error) {
	var reader io.Reader
	if path == "-" {
		reader = os.Stdin
	} else {
		file, err := os.Open(path)
		if err != nil {
			return transitionPreviewResult{}, err
		}
		defer file.Close()
		reader = file
	}
	decoder := json.NewDecoder(io.LimitReader(reader, 4<<20))
	var preview transitionPreviewResult
	if err := decoder.Decode(&preview); err != nil {
		return transitionPreviewResult{}, err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return transitionPreviewResult{}, errors.New("preview must contain exactly one JSON object")
	}
	if preview.SchemaVersion != transitionplan.BridgeSchemaVersion || preview.Plan.TransitionID == "" ||
		preview.Preview.TransitionID != preview.Plan.TransitionID {
		return transitionPreviewResult{}, errors.New("preview schema or transition identity is invalid")
	}
	return preview, nil
}

func currentBridgeEvidence(plan transitionplan.Plan, preview transitionplan.BridgePreview, acknowledged bool) (transitionplan.CurrentBridgeEvidence, error) {
	configs, err := registry.Load()
	if err != nil {
		return transitionplan.CurrentBridgeEvidence{}, err
	}
	idx := loadMatrixIndex(matrixIndexPath())
	ensureMatrixFresh(matrixOriginBridge, idx, configs, matrixFreshBudget)
	current := transitionplan.CurrentBridgeEvidence{MatrixRevision: matrixIndexRevision(idx),
		Candidates: map[string]transitionplan.Candidate{}, PrivacyProofs: map[string]transitionplan.BridgePrivacyProof{}}
	request := transitionplan.Request{SchemaVersion: transitionplan.SchemaVersion, Destination: plan.Destination,
		Privacy: transitionplan.Privacy{Mode: plan.Privacy.Mode}}
	current.DestinationPrivacy, err = transitionPrivacyProof(request, configs, acknowledged)
	if err != nil {
		return transitionplan.CurrentBridgeEvidence{}, err
	}
	items := make(map[string]transitionplan.BridgePreviewItem, len(preview.Items))
	for _, item := range preview.Items {
		items[item.CandidateID] = item
	}
	entries := bridgeEntriesByNode(idx, configs)
	sources := make([]transitionplan.BridgeSource, 0, len(plan.Bridge.Candidates))
	for _, candidate := range plan.Bridge.Candidates {
		item, itemExists := items[candidate.ID]
		if !itemExists {
			sources = append(sources, transitionplan.BridgeSource{Candidate: candidate})
			continue
		}
		if candidate.State == "excluded" || candidate.ExclusionReason != "" {
			current.Candidates[candidate.ID] = candidate
			current.PrivacyProofs[candidate.ID] = item.Privacy
			sources = append(sources, transitionplan.BridgeSource{Candidate: candidate})
			continue
		}
		entry, unique := exactBridgeEntry(entries[candidate.Source.Session.MatrixNodeID], candidate.Source, "", configs)
		if !unique {
			sources = append(sources, transitionplan.BridgeSource{Candidate: candidate})
			continue
		}
		digest, digestErr := matrixDigest(entry.Path)
		if digestErr != nil {
			sources = append(sources, transitionplan.BridgeSource{Candidate: candidate})
			continue
		}
		observed := candidate
		observed.Revision = digest
		if info, statErr := os.Stat(entry.Path); statErr == nil {
			if size := info.Size(); int64(int(size)) == size {
				observed.Bytes = int(size)
			}
		}
		current.Candidates[candidate.ID] = observed
		text, textErr := bridgeVisibleTextForCandidate(entry, candidate)
		if textErr != nil {
			sources = append(sources, transitionplan.BridgeSource{Candidate: candidate})
			continue
		}
		proof, proofErr := bridgePrivacyProof(plan, candidate.Source, entry.CWD, text, acknowledged)
		if proofErr != nil {
			sources = append(sources, transitionplan.BridgeSource{Candidate: candidate})
			continue
		}
		current.PrivacyProofs[candidate.ID] = proof
		sources = append(sources, transitionplan.BridgeSource{Candidate: candidate,
			Title: entry.Data.Title, VisibleText: text, Privacy: proof})
	}
	rebuilt, rebuildErr := transitionplan.BuildBridgePreview(plan, sources)
	if rebuildErr != nil {
		return transitionplan.CurrentBridgeEvidence{}, rebuildErr
	}
	if !reflect.DeepEqual(rebuilt, preview) {
		return transitionplan.CurrentBridgeEvidence{}, errors.New("saved preview no longer matches exact local source evidence")
	}
	return current, nil
}

func buildTransitionPreview(plan transitionplan.Plan, acknowledged bool) (transitionplan.Plan, transitionplan.BridgePreview, error) {
	plan, preview, _, err := buildTransitionPreviewWithCapture(plan, acknowledged)
	return plan, preview, err
}

func buildTransitionPreviewWithCapture(plan transitionplan.Plan, acknowledged bool) (transitionplan.Plan, transitionplan.BridgePreview, func(context.Context), error) {
	configs, err := registry.Load()
	if err != nil {
		return plan, transitionplan.BridgePreview{}, nil, err
	}
	idx := loadMatrixIndex(matrixIndexPath())
	ensureMatrixFresh(matrixOriginBridge, idx, configs, matrixFreshBudget)
	if !idx.present || matrixIndexRevision(idx) != plan.Matrix.Revision {
		return plan, transitionplan.BridgePreview{}, nil, errors.New("Matrix inventory changed; refresh and rebuild the transition plan")
	}
	if idx.Projection == nil || !idx.Projection.IndexUpdatedAt.Equal(idx.UpdatedAt) {
		return plan, transitionplan.BridgePreview{}, nil, errors.New("Matrix projection does not match the current inventory; refresh Matrix")
	}
	candidates, entries, err := bridgeCandidates(plan, idx, configs)
	if err != nil {
		return plan, transitionplan.BridgePreview{}, nil, err
	}
	plan, err = transitionplan.AttachBridgeCandidates(plan, candidates)
	if err != nil {
		return plan, transitionplan.BridgePreview{}, nil, err
	}
	sources := make([]transitionplan.BridgeSource, 0, len(plan.Bridge.Candidates))
	for _, candidate := range plan.Bridge.Candidates {
		entry, ok := entries[candidate.ID]
		if !ok || candidate.State == "excluded" {
			sources = append(sources, transitionplan.BridgeSource{Candidate: candidate})
			continue
		}
		digest, digestErr := matrixDigest(entry.Path)
		if digestErr != nil || digest != entry.Digest || digest != candidate.Revision {
			return plan, transitionplan.BridgePreview{}, nil, fmt.Errorf("source changed after Matrix indexing: %s", candidate.Source.Session.MatrixNodeID)
		}
		text, textErr := bridgeVisibleTextForCandidate(entry, candidate)
		if textErr != nil {
			return plan, transitionplan.BridgePreview{}, nil, errors.New("indexed Matrix source could not be parsed as a visible conversation")
		}
		proof, proofErr := bridgePrivacyProof(plan, candidate.Source, entry.CWD, text, acknowledged)
		if proofErr != nil {
			return plan, transitionplan.BridgePreview{}, nil, proofErr
		}
		sources = append(sources, transitionplan.BridgeSource{Candidate: candidate,
			Title: entry.Data.Title, VisibleText: text, Privacy: proof})
	}
	preview, err := transitionplan.BuildBridgePreview(plan, sources)
	if err != nil {
		return plan, preview, nil, err
	}
	// These command-private values came from the exact pre-output projection.
	// The recorder must not reload features after review/selection occurs.
	capture := func(ctx context.Context) { matrixLearningPrepare(ctx, plan, preview, idx, configs) }
	return plan, preview, capture, nil
}

func bridgeCandidates(plan transitionplan.Plan, idx MatrixIndex, configs []registry.ProjectConfig) ([]transitionplan.Candidate, map[string]matrixIndexEntry, error) {
	if plan.Source == nil {
		return nil, nil, errors.New("Matrix bridge source is missing")
	}
	graph := idx.Projection.Graph
	nodes := map[string]sessiongraph.Node{}
	for _, node := range graph.Nodes {
		nodes[node.ID] = node
	}
	sourceNode := plan.Source.Session.MatrixNodeID
	if _, ok := nodes[sourceNode]; !ok {
		return nil, nil, errors.New("exact source is absent from the matching Matrix projection")
	}
	byNode := bridgeEntriesByNode(idx, configs)
	sourceEntries := byNode[sourceNode]
	wantRevision := ""
	if len(plan.Validation.SourceRevisions) == 1 {
		wantRevision = plan.Validation.SourceRevisions[0]
	}
	sourceEntry, ok := exactBridgeEntry(sourceEntries, *plan.Source, wantRevision, configs)
	if !ok {
		return nil, nil, errors.New("exact source index tuple is missing or ambiguous")
	}
	entries := map[string]matrixIndexEntry{}
	current := bridgeCandidate(*plan.Source, sourceEntry, "session", true, nil, "", []string{"current_source"})
	entries[current.ID] = sourceEntry
	candidates := []transitionplan.Candidate{current}

	best := map[string]sessiongraph.Edge{}
	for _, edge := range graph.Edges {
		neighbor := ""
		if edge.Parent == sourceNode {
			neighbor = edge.Child
		} else if edge.Child == sourceNode {
			neighbor = edge.Parent
		}
		if neighbor == "" || neighbor == sourceNode {
			continue
		}
		if previous, exists := best[neighbor]; !exists || bridgeEdgeBetter(edge, previous) {
			best[neighbor] = edge
		}
	}
	neighborIDs := make([]string, 0, len(best))
	for id := range best {
		neighborIDs = append(neighborIDs, id)
	}
	sort.Strings(neighborIDs)
	for _, nodeID := range neighborIDs {
		node, exists := nodes[nodeID]
		if !exists {
			continue
		}
		identity := bridgeNodeIdentity(node, byNode[nodeID], configs)
		edge := best[nodeID]
		kind := edge.Kind
		if kind == "" {
			kind = "branch"
		}
		reasons := []string{"direct_neighbor", "edge_" + kind}
		if entry, unique := exactBridgeEntry(byNode[nodeID], identity, "", configs); unique {
			candidate := bridgeCandidate(identity, entry, kind, false, &edge.Weight, edge.ScoreSource, reasons)
			entries[candidate.ID] = entry
			candidates = append(candidates, candidate)
		} else {
			candidate := unresolvedBridgeCandidate(identity, kind, reasons)
			candidates = append(candidates, candidate)
		}
	}
	transitionplan.SortCandidates(candidates)
	if len(candidates) > transitionplan.MaxBridgeConsidered {
		candidates = candidates[:transitionplan.MaxBridgeConsidered]
	}
	return candidates, entries, nil
}

func bridgeEntriesByNode(idx MatrixIndex, configs []registry.ProjectConfig) map[string][]matrixIndexEntry {
	out := map[string][]matrixIndexEntry{}
	for _, entry := range idx.Entries {
		if !entry.Valid {
			continue
		}
		if _, _, ok := transitionWorkspace(entry.CWD, configs); !ok {
			continue
		}
		id := sessiongraph.MatrixNodeID(entry.Provider, entry.Account, entry.Data.ID)
		out[id] = append(out[id], entry)
	}
	return out
}

func exactBridgeEntry(entries []matrixIndexEntry, identity transitionplan.Identity, revision string, configs []registry.ProjectConfig) (matrixIndexEntry, bool) {
	var matches []matrixIndexEntry
	for _, entry := range entries {
		if entry.Provider != identity.Provider || entry.Account != identity.Account ||
			entry.Data.ID != identity.Session.NativeSessionID || (revision != "" && entry.Digest != revision) {
			continue
		}
		project, workspace, ok := transitionWorkspace(entry.CWD, configs)
		if !ok || project != identity.ProjectID || workspace != identity.Workspace {
			continue
		}
		matches = append(matches, entry)
	}
	if len(matches) != 1 {
		return matrixIndexEntry{}, false
	}
	return matches[0], true
}

func bridgeNodeIdentity(node sessiongraph.Node, entries []matrixIndexEntry, configs []registry.ProjectConfig) transitionplan.Identity {
	identity := transitionplan.Identity{ProjectID: node.Project, Provider: node.Source, Account: node.Account,
		ModelResolution: "unknown", EffortResolution: "unknown",
		Session: transitionplan.SessionIdentity{Kind: "native", MatrixNodeID: node.ID, NativeSessionID: node.ProviderSessionID()}}
	if len(entries) == 1 {
		if project, workspace, ok := transitionWorkspace(entries[0].CWD, configs); ok {
			identity.ProjectID, identity.Workspace = project, workspace
		}
	}
	return identity
}

func bridgeCandidate(identity transitionplan.Identity, entry matrixIndexEntry, kind string, current bool, score *float64, scoreSource string, reasons []string) transitionplan.Candidate {
	id := bridgeCandidateID(identity)
	confidence := "inferred"
	if current || kind == "branch" || kind == "handoff" {
		confidence = "observed"
	}
	if scoreSource == "" {
		scoreSource = "deterministic"
	}
	bytes := int(entry.Size)
	if int64(bytes) != entry.Size {
		bytes = int(^uint(0) >> 1)
	}
	return transitionplan.Candidate{ID: id, Kind: kind, Source: identity, Revision: entry.Digest,
		State: "eligible", CurrentSource: current, Score: score, ScoreSource: scoreSource,
		Confidence: confidence, LastActivity: entry.Activity, Bytes: bytes, TokenEstimate: (bytes + 3) / 4,
		ReasonCodes: reasons}
}

func unresolvedBridgeCandidate(identity transitionplan.Identity, kind string, reasons []string) transitionplan.Candidate {
	reasons = append(append([]string{}, reasons...), "source_identity_ambiguous")
	return transitionplan.Candidate{ID: bridgeCandidateID(identity), Kind: kind, Source: identity,
		Revision: "unresolved:" + bridgeHash(identity.Session.MatrixNodeID), State: "excluded",
		Confidence: "unknown", ReasonCodes: reasons, ExclusionReason: "source_identity_ambiguous"}
}

func bridgeCandidateID(identity transitionplan.Identity) string {
	b, _ := json.Marshal(identity)
	return "candidate:" + bridgeHash(string(b))
}

func bridgeHash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func bridgeEdgeBetter(a, b sessiongraph.Edge) bool {
	observed := func(kind string) bool { return kind == "" || kind == "branch" || kind == "handoff" }
	if observed(a.Kind) != observed(b.Kind) {
		return observed(a.Kind)
	}
	if a.Weight != b.Weight {
		return a.Weight > b.Weight
	}
	return strings.Join([]string{a.Kind, a.Parent, a.Child}, "\x00") < strings.Join([]string{b.Kind, b.Parent, b.Child}, "\x00")
}

func bridgeVisibleText(entry matrixIndexEntry) (string, error) {
	var turns []sessiongraph.ConvTurn
	switch entry.Provider {
	case "claude":
		values, err := claude.VisibleTranscript(entry.Path, bridgeVisibleTurns)
		if err != nil {
			return "", err
		}
		for _, turn := range values {
			turns = append(turns, sessiongraph.ConvTurn{Role: turn.Role, Text: turn.Text, TS: turn.TS, Model: turn.Model})
		}
	case "codex":
		conversation, ok := codex.ReadConversation(entry.Path)
		if !ok {
			return "", errors.New("Codex transcript has no visible conversation")
		}
		turns = conversation.Turns
	case "gemini":
		conversation, ok := gemini.ReadConversation(entry.Path)
		if !ok {
			return "", errors.New("Gemini transcript has no visible conversation")
		}
		turns = conversation.Turns
	default:
		return "", errors.New("unsupported Matrix transcript provider")
	}
	if len(turns) > bridgeVisibleTurns {
		turns = turns[len(turns)-bridgeVisibleTurns:]
	}
	var lines []string
	for _, turn := range turns {
		if turn.Role != "user" && turn.Role != "assistant" {
			continue
		}
		text := strings.TrimSpace(turn.Text)
		if text == "" {
			continue
		}
		lines = append(lines, turn.Role+": "+text)
	}
	return strings.Join(lines, "\n"), nil
}

func bridgeVisibleTextForCandidate(entry matrixIndexEntry, candidate transitionplan.Candidate) (string, error) {
	if !strings.HasPrefix(candidate.EvidenceID, handbackEvidencePrefix) {
		return bridgeVisibleText(entry)
	}
	forwardRelayID := strings.TrimPrefix(candidate.EvidenceID, handbackEvidencePrefix)
	delivery, err := continuationrelay.ReadDelivery(forwardRelayID)
	if err != nil || delivery.Route.DestinationSessionID != entry.Data.ID ||
		delivery.Route.Destination.Provider != entry.Provider || delivery.Route.Destination.Account != entry.Account {
		return "", errors.New("handback forward delivery evidence changed")
	}
	text, _, _, err := bridgeHandbackVisibleText(entry)
	return text, err
}

// bridgeHandbackVisibleText excludes the fresh fallback session's initial
// user request. That request contains the task and forward Matrix bridge the
// original provider already knew; only later fallback work is eligible for
// the reverse review.
func bridgeHandbackVisibleText(entry matrixIndexEntry) (string, int, string, error) {
	var turns []sessiongraph.ConvTurn
	switch entry.Provider {
	case "claude":
		values, err := claude.VisibleTranscript(entry.Path, 0)
		if err != nil {
			return "", 0, "", err
		}
		for _, turn := range values {
			turns = append(turns, sessiongraph.ConvTurn{Role: turn.Role, Text: turn.Text, TS: turn.TS, Model: turn.Model})
		}
	case "codex":
		conversation, ok := codex.ReadConversation(entry.Path)
		if !ok {
			return "", 0, "", errors.New("Codex transcript has no visible conversation")
		}
		turns = conversation.Turns
	case "gemini":
		conversation, ok := gemini.ReadConversation(entry.Path)
		if !ok {
			return "", 0, "", errors.New("Gemini transcript has no visible conversation")
		}
		turns = conversation.Turns
	default:
		return "", 0, "", errors.New("unsupported Matrix transcript provider")
	}
	boundary := -1
	for i, turn := range turns {
		if turn.Role == "user" && strings.TrimSpace(turn.Text) != "" {
			boundary = i
			break
		}
	}
	if boundary < 0 {
		return "", 0, "", errors.New("fallback initial request boundary is unavailable")
	}
	turns = turns[boundary+1:]
	if len(turns) > bridgeVisibleTurns {
		turns = turns[len(turns)-bridgeVisibleTurns:]
	}
	var lines []string
	for _, turn := range turns {
		if turn.Role != "user" && turn.Role != "assistant" {
			continue
		}
		value := strings.TrimSpace(turn.Text)
		if value != "" {
			lines = append(lines, turn.Role+": "+value)
		}
	}
	if len(lines) == 0 {
		return "", 0, "", errors.New("fallback session has no work after its initial request")
	}
	text := strings.Join(lines, "\n")
	sum := sha256.Sum256([]byte(text))
	return text, len(lines), "sha256:" + hex.EncodeToString(sum[:]), nil
}

func bridgePrivacyProof(plan transitionplan.Plan, source transitionplan.Identity, workingDir, prompt string, acknowledged bool) (transitionplan.BridgePrivacyProof, error) {
	req := privacygate.Request{Project: source.ProjectID, WorkingDir: workingDir,
		Provider: plan.Destination.Provider, Account: plan.Destination.Account, Prompt: prompt,
		PrivacyMode: plan.Privacy.Mode, OpaqueWorkspace: true}
	result, err := privacygate.Decide(req)
	if err != nil {
		return transitionplan.BridgePrivacyProof{}, fmt.Errorf("source privacy preflight failed for project %s", source.ProjectID)
	}
	acked := false
	if acknowledged && string(result.Decision.Decision) == "require_ack" {
		req.Acknowledged = true
		checked, checkErr := privacygate.Check(req)
		if checkErr != nil {
			return transitionplan.BridgePrivacyProof{}, fmt.Errorf("source privacy acknowledgement failed for project %s", source.ProjectID)
		}
		result, acked = checked, true
	}
	b, err := json.Marshal(struct {
		Origin       transitionplan.Identity `json:"origin"`
		Destination  transitionplan.Identity `json:"destination"`
		Result       any                     `json:"result"`
		Acknowledged bool                    `json:"acknowledged"`
	}{Origin: source, Destination: plan.Destination, Result: result, Acknowledged: acked})
	if err != nil {
		return transitionplan.BridgePrivacyProof{}, err
	}
	return transitionplan.BridgePrivacyProof{OriginProject: source.ProjectID, OriginWorkspace: source.Workspace,
		DestinationProvider: plan.Destination.Provider, DestinationAccount: plan.Destination.Account,
		Mode: plan.Privacy.Mode, PreflightRef: "sha256:" + bridgeHash(string(b)),
		Decision: string(result.Decision.Decision), Acknowledged: acked}, nil
}
