package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/privacygate"
	providercfg "github.com/CommandemAI/commandem/internal/provider"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
	"github.com/CommandemAI/commandem/internal/transitionplan"
	"github.com/CommandemAI/commandem/internal/workbench"
)

func cmdTransition(cmd *cobra.Command, args []string) int {
	if len(args) > 1 || len(args) == 1 && args[0] != "plan" && args[0] != "preview" && args[0] != "review" && args[0] != "deliver" && args[0] != "handback" && args[0] != "feedback" && args[0] != "feedback-status" {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem transition [plan|preview|review|deliver|handback|feedback|feedback-status] [flags]")
		return 2
	}
	action := "plan"
	if len(args) == 1 {
		action = args[0]
	}
	jsonOut, _ := cmd.Flags().GetBool("json")
	privacyAcknowledged, _ := cmd.Flags().GetBool("acknowledge-privacy")
	if action == "feedback" || action == "feedback-status" {
		return cmdTransitionFeedback(cmd, action == "feedback-status", jsonOut)
	}
	if action == "handback" {
		return cmdTransitionHandback(cmd, jsonOut, privacyAcknowledged)
	}
	if action == "review" {
		return cmdTransitionReview(cmd, jsonOut, privacyAcknowledged)
	}
	if action == "deliver" {
		return cmdTransitionDeliver(cmd, jsonOut)
	}
	requestPath, _ := cmd.Flags().GetString("request")
	var request transitionplan.Request
	if requestPath != "" {
		if err := readTransitionRequest(requestPath, &request); err != nil {
			return transitionInputError(jsonOut, &transitionplan.ValidationError{Code: "invalid_request", Field: "/", Message: err.Error()})
		}
		if request.SchemaVersion == 0 {
			return transitionInputError(jsonOut, &transitionplan.ValidationError{Code: "unsupported_schema", Field: "/schema_version", Message: "schema_version is required"})
		}
	} else {
		request = transitionRequestFromFlags(cmd)
	}
	if request.TransitionID == "" {
		generated, idErr := newTransitionID()
		if idErr != nil {
			if jsonOut {
				_ = emitJSON(map[string]any{"schema_version": transitionplan.SchemaVersion, "error": map[string]any{"code": "identity_failed", "message": "could not generate transition identity"}})
			}
			return 1
		}
		request.TransitionID = generated
	}
	snapshot, err := transitionSnapshot(request, privacyAcknowledged)
	if err != nil {
		if jsonOut {
			_ = emitJSON(map[string]any{"schema_version": transitionplan.SchemaVersion, "error": map[string]any{"code": "snapshot_failed", "message": "could not build authoritative transition snapshot"}})
		} else {
			fmt.Fprintln(os.Stderr, "commandem: transition:", err)
		}
		return 1
	}
	plan, err := transitionplan.Resolve(request, snapshot)
	if err != nil {
		var validation *transitionplan.ValidationError
		if errors.As(err, &validation) {
			return transitionInputError(jsonOut, validation)
		}
		if jsonOut {
			_ = emitJSON(map[string]any{"schema_version": transitionplan.SchemaVersion, "error": map[string]any{"code": "resolve_failed", "message": err.Error()}})
		} else {
			fmt.Fprintln(os.Stderr, "commandem: transition:", err)
		}
		return 1
	}
	if action == "preview" {
		if plan.Status != "needs_review" || plan.Policy != transitionplan.PolicyMatrixBridge {
			if jsonOut {
				return emitJSON(transitionPreviewResult{SchemaVersion: transitionplan.BridgeSchemaVersion, Plan: plan})
			}
			fmt.Printf("Transition %s · %s\n", plan.TransitionID, plan.Status)
			fmt.Printf("  No Matrix bridge preview: %s\n", strings.Join(plan.Decision.ReasonCodes, ", "))
			return 0
		}
		plan, preview, capture, previewErr := buildTransitionPreviewWithCapture(plan, privacyAcknowledged)
		if previewErr != nil {
			if jsonOut {
				_ = emitJSON(map[string]any{"schema_version": transitionplan.BridgeSchemaVersion,
					"error": map[string]any{"code": "preview_failed", "message": previewErr.Error()}, "plan": plan})
			} else {
				fmt.Fprintln(os.Stderr, "commandem: transition preview:", previewErr)
			}
			return 1
		}
		if jsonOut {
			code := emitJSON(transitionPreviewResult{SchemaVersion: transitionplan.BridgeSchemaVersion, Plan: plan, Preview: preview})
			if code == 0 {
				matrixLearningAfterOutput(capture)
			}
			return code
		}
		fmt.Printf("Transition %s · review %d Matrix sources\n", plan.TransitionID, len(preview.Items))
		for _, item := range preview.Items {
			state := item.State
			if item.Exclusion != "" {
				state += ": " + item.Exclusion
			}
			fmt.Printf("  %d. %s · %s/%s · %s\n", item.Rank, item.Title, item.Source.Provider, item.Source.Account, state)
			if item.DisplayText != "" {
				fmt.Printf("     %s\n", strings.ReplaceAll(item.DisplayText, "\n", "\n     "))
			}
		}
		fmt.Println("  Review required before any context is delivered; Start clean remains available.")
		matrixLearningAfterOutput(capture)
		return 0
	}
	if jsonOut {
		return emitJSON(plan)
	}
	fmt.Printf("Transition %s · %s\n", plan.TransitionID, plan.Status)
	fmt.Printf("  %s/%s/%s -> %s/%s/%s\n",
		identityProject(plan.Source), identityProvider(plan.Source), identityAccount(plan.Source),
		plan.Destination.ProjectID, plan.Destination.Provider, plan.Destination.Account)
	fmt.Printf("  %s · %s\n", plan.Policy, strings.Join(plan.Decision.ReasonCodes, ", "))
	for _, problem := range plan.Errors {
		fmt.Printf("  blocked: %s (%s)\n", problem.Detail, problem.Code)
	}
	return 0
}

func transitionRequestFromFlags(cmd *cobra.Command) transitionplan.Request {
	get := func(name string) string { value, _ := cmd.Flags().GetString(name); return value }
	getInt := func(name string) int { value, _ := cmd.Flags().GetInt(name); return value }
	fromWorkbench, toWorkbench := get("from-workbench"), get("to-workbench")
	fromKind, toKind := "main", "main"
	if fromWorkbench != "" {
		fromKind = "workbench"
	}
	if toWorkbench != "" {
		toKind = "workbench"
	}
	sourceProject, destinationProject := get("from-project"), get("to-project")
	fromWorkspace, toWorkspace := sourceProject, destinationProject
	if fromWorkbench != "" {
		fromWorkspace = fromWorkbench
	}
	if toWorkbench != "" {
		toWorkspace = toWorkbench
	}
	var source *transitionplan.Identity
	if sourceProject != "" || get("from-provider") != "" || get("from-session") != "" {
		value := transitionplan.Identity{ProjectID: sourceProject, Provider: get("from-provider"), Account: get("from-account"),
			Workspace:      transitionplan.Workspace{Kind: fromKind, ID: fromWorkspace},
			RequestedModel: get("from-model"), RequestedEffort: get("from-effort"), PaneID: get("from-pane"),
			Session: transitionplan.SessionIdentity{Kind: "native", MatrixNodeID: get("from-node"), NativeSessionID: get("from-session")}}
		source = &value
	}
	return transitionplan.Request{SchemaVersion: transitionplan.SchemaVersion,
		Reason: get("reason"), Intent: get("intent"), RequestedPolicy: get("policy"), Source: source,
		Destination: transitionplan.Identity{ProjectID: destinationProject, Provider: get("to-provider"), Account: get("to-account"),
			Workspace:      transitionplan.Workspace{Kind: toKind, ID: toWorkspace},
			RequestedModel: get("to-model"), RequestedEffort: get("to-effort"), PaneID: get("to-pane"),
			Session: transitionplan.SessionIdentity{MatrixNodeID: get("to-node"), NativeSessionID: get("to-session")}},
		Privacy:    transitionplan.Privacy{Mode: get("privacy")},
		Preference: transitionplan.Preference{FreshPolicy: get("fresh-policy")},
		Budget:     transitionplan.Budget{MaxItems: getInt("max-items"), MaxBytes: getInt("max-bytes"), MaxTokens: getInt("max-tokens"), MaxItemBytes: getInt("max-item-bytes")},
	}
}

func readTransitionRequest(path string, request *transitionplan.Request) error {
	var reader io.Reader
	if path == "-" {
		reader = os.Stdin
	} else {
		file, err := os.Open(path)
		if err != nil {
			return errors.New("cannot open transition request")
		}
		defer file.Close()
		reader = file
	}
	decoder := json.NewDecoder(io.LimitReader(reader, 1<<20))
	if err := decoder.Decode(request); err != nil {
		return errors.New("cannot decode transition request")
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return errors.New("request must contain exactly one JSON object")
	}
	return nil
}

func transitionInputError(jsonOut bool, validation *transitionplan.ValidationError) int {
	if jsonOut {
		_ = emitJSON(map[string]any{"schema_version": transitionplan.SchemaVersion, "error": validation})
	} else {
		fmt.Fprintln(os.Stderr, "commandem: transition:", validation.Message)
	}
	return 2
}

func transitionSnapshot(request transitionplan.Request, privacyAcknowledged bool) (transitionplan.Snapshot, error) {
	configs, err := registry.Load()
	if err != nil {
		return transitionplan.Snapshot{}, err
	}
	profiles := map[string][]agentaccount.Profile{}
	for _, provider := range []string{"claude", "codex", "gemini"} {
		profiles[provider] = sessionProfiles(provider)
	}
	apiProfiles, err := providercfg.List()
	if err != nil {
		return transitionplan.Snapshot{}, fmt.Errorf("load API Profiles: %w", err)
	}
	_, projectIdentity := matrixProjects(configs)
	registryID := matrixInventoryIdentity(projectIdentity, profiles)
	index, indexFile := loadMatrixIndexStatus(matrixIndexPath())
	now := time.Now().UTC()
	availability := matrixIndexAvailability(index, indexFile, registryID, now)
	state, reason := availability.State, availability.Reason
	if state == "cached" && reason == matrixReasonCachedSnapshot {
		// Stat-only freshness pass; a stale index is still served, labeled,
		// while a detached refresh starts under the refresh lock.
		if fresh := ensureMatrixFresh(matrixOriginPlanner, index, configs, matrixFreshBudget); !fresh.Fresh {
			reason = matrixReasonStale
		}
	} else if state == "cached" {
		ensureMatrixFresh(matrixOriginPlanner, index, configs, matrixFreshBudget)
	}
	revision := ""
	if state != "unavailable" {
		revision = matrixIndexRevision(index)
	}
	snapshot := transitionplan.Snapshot{Now: now, MatrixRevision: revision,
		MatrixState: state, MatrixReason: reason, MatrixUpdatedAt: availability.UpdatedAt,
		MatrixAgeSeconds:   int64(availability.Age / time.Second),
		MatrixMissingRoots: matrixMissingRootsIfUsable(state, index, configs, profiles),
		Capabilities:       transitionCapabilities(apiProfiles), Profiles: transitionProfiles(profiles, apiProfiles), Projects: transitionProjectRoutes(configs),
		Sessions: []transitionplan.SessionRecord{}}
	if proof, proofErr := transitionPrivacyProof(request, configs, privacyAcknowledged); proofErr != nil {
		return transitionplan.Snapshot{}, proofErr
	} else {
		snapshot.Privacy = proof
	}
	if state == "unavailable" {
		return snapshot, nil
	}
	if index.Projection != nil && index.Projection.IndexUpdatedAt.Equal(index.UpdatedAt) {
		snapshot.ScorerKind, snapshot.ScorerVersion, snapshot.DeterministicFallback = transitionScorer(index.Projection.Graph)
		snapshot.SimilarityObservation = transitionSimilarityObservation(index.Projection.Graph)
	}
	entries := make([]matrixIndexEntry, 0, len(index.Entries))
	for _, entry := range index.Entries {
		entries = append(entries, entry)
	}
	sort.Slice(entries, func(i, j int) bool {
		return strings.Join([]string{entries[i].Provider, entries[i].Account, entries[i].Data.ID, entries[i].Path}, "\x00") <
			strings.Join([]string{entries[j].Provider, entries[j].Account, entries[j].Data.ID, entries[j].Path}, "\x00")
	})
	for _, entry := range entries {
		if !entry.Valid || !matrixEntryAdmitted(entry, profiles) {
			continue
		}
		project, workspace, ok := transitionWorkspace(entry.CWD, configs)
		if !ok {
			continue
		}
		snapshot.Sessions = append(snapshot.Sessions, transitionplan.SessionRecord{
			MatrixNodeID:    sessiongraph.MatrixNodeID(entry.Provider, entry.Account, entry.Data.ID),
			NativeSessionID: entry.Data.ID, ProjectID: project, Provider: entry.Provider,
			Account: entry.Account, Workspace: workspace, Revision: entry.Digest,
			Bytes: entry.Size, LastActivity: entry.Activity,
		})
	}
	return snapshot, nil
}

func matrixMissingRootsIfUsable(state string, index MatrixIndex, configs []registry.ProjectConfig, profiles map[string][]agentaccount.Profile) []string {
	if state == "unavailable" {
		return nil
	}
	return matrixMissingRoots(index, configs, profiles)
}

func matrixIndexRevision(index MatrixIndex) string {
	if !index.present {
		return ""
	}
	sum := sha256.Sum256([]byte(index.Registry + "\x00" + index.UpdatedAt.UTC().Format(time.RFC3339Nano)))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func transitionScorer(graph sessiongraph.Graph) (kind, version, fallback string) {
	kind, version, fallback = "deterministic", "matrix-deterministic-v1", "matrix-deterministic-v1"
	for _, edge := range graph.Edges {
		if strings.HasPrefix(edge.ScoreSource, "learned:") {
			return "learned", strings.TrimPrefix(edge.ScoreSource, "learned:"), fallback
		}
	}
	return kind, version, fallback
}

func transitionProfiles(profiles map[string][]agentaccount.Profile, apiProfiles []providercfg.Profile) []transitionplan.ProviderProfile {
	var out []transitionplan.ProviderProfile
	for provider, providerProfiles := range profiles {
		for _, profile := range providerProfiles {
			out = append(out, transitionplan.ProviderProfile{Provider: provider, Account: profile.Name})
		}
	}
	for _, provider := range []string{"antigravity", "goose", "local"} {
		out = append(out, transitionplan.ProviderProfile{Provider: provider, Account: "default"})
	}
	for _, profile := range apiProfiles {
		out = append(out, transitionplan.ProviderProfile{Provider: "api:" + profile.Name, Account: "default"})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Provider+"\x00"+out[i].Account < out[j].Provider+"\x00"+out[j].Account
	})
	return out
}

func transitionProjectRoutes(configs []registry.ProjectConfig) []transitionplan.ProjectRoute {
	canonical := canonicalMatrixProjects(configs)
	var routes []transitionplan.ProjectRoute
	for _, config := range configs {
		project := canonical[config.Name]
		if project == "" {
			continue
		}
		kind, agent := "main", ""
		for _, tag := range config.Tags {
			if tag == workbench.Tag {
				kind = "workbench"
				if strings.HasPrefix(config.Name, project+"-") {
					agent = strings.TrimPrefix(config.Name, project+"-")
				}
			}
		}
		routes = append(routes, transitionplan.ProjectRoute{ProjectID: project,
			Workspace: transitionplan.Workspace{Kind: kind, ID: config.Name, WorkbenchAgent: agent}})
	}
	sort.Slice(routes, func(i, j int) bool {
		return routes[i].ProjectID+"\x00"+routes[i].Workspace.ID < routes[j].ProjectID+"\x00"+routes[j].Workspace.ID
	})
	return routes
}

func transitionWorkspace(cwd string, configs []registry.ProjectConfig) (string, transitionplan.Workspace, bool) {
	target := matrixCanonicalPath(cwd)
	canonical := canonicalMatrixProjects(configs)
	type match struct {
		config registry.ProjectConfig
		exact  bool
	}
	var matches []match
	for _, config := range configs {
		project := canonical[config.Name]
		if project == "" {
			continue
		}
		path := matrixCanonicalPath(config.WorkingDir)
		if path == target {
			matches = append(matches, match{config: config, exact: true})
			continue
		}
		moved := false
		for _, old := range config.PreviousPaths {
			if matrixCanonicalPath(old) == target {
				moved = true
			}
		}
		if moved {
			matches = append(matches, match{config: config})
			continue
		}
		a, aErr := os.Stat(path)
		b, bErr := os.Stat(target)
		if aErr == nil && bErr == nil && os.SameFile(a, b) {
			matches = append(matches, match{config: config})
		}
	}
	if len(matches) == 0 {
		return "", transitionplan.Workspace{}, false
	}
	sort.Slice(matches, func(i, j int) bool {
		if matches[i].exact != matches[j].exact {
			return matches[i].exact
		}
		return matches[i].config.Name < matches[j].config.Name
	})
	config := matches[0].config
	kind, agent := "main", ""
	for _, tag := range config.Tags {
		if tag == workbench.Tag {
			kind = "workbench"
			if project := canonical[config.Name]; strings.HasPrefix(config.Name, project+"-") {
				agent = strings.TrimPrefix(config.Name, project+"-")
			}
		}
	}
	return canonical[config.Name], transitionplan.Workspace{Kind: kind, ID: config.Name, WorkbenchAgent: agent}, true
}

func transitionCapabilities(apiProfiles []providercfg.Profile) []transitionplan.Capability {
	out := []transitionplan.Capability{
		{Provider: "claude", SelectModel: true, SelectEffort: true, NativeResume: true, ResumeModelChange: true, ResumeEffortChange: true, AcceptsBridge: true, EphemeralRetention: true},
		{Provider: "codex", SelectModel: true, SelectEffort: true, NativeResume: true, ResumeModelChange: true, ResumeEffortChange: true, AcceptsBridge: true},
		{Provider: "gemini", SelectModel: true, NativeResume: true, ResumeModelChange: true, AcceptsBridge: true},
		{Provider: "antigravity", SelectModel: true, SelectEffort: true, NativeResume: true, ResumeModelChange: true, ResumeEffortChange: true, AcceptsBridge: true},
		{Provider: "goose", SelectModel: true, NativeResume: true, ResumeModelChange: true, AcceptsBridge: true},
		{Provider: "local", SelectModel: true, NativeResume: true, ResumeModelChange: true, AcceptsBridge: true},
	}
	for _, profile := range apiProfiles {
		out = append(out, transitionplan.Capability{Provider: "api:" + profile.Name, SelectModel: true, AcceptsBridge: true})
	}
	return out
}

func newTransitionID() (string, error) {
	var nonce [12]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return "", err
	}
	return "transition:" + hex.EncodeToString(nonce[:]), nil
}

func transitionPrivacyProof(request transitionplan.Request, configs []registry.ProjectConfig, acknowledged bool) (transitionplan.PrivacyProof, error) {
	mode := strings.ToLower(strings.TrimSpace(request.Privacy.Mode))
	if mode == "" || mode == "normal" {
		mode = transitionplan.PrivacyStandard
	}
	account := strings.TrimSpace(request.Destination.Account)
	if account == "" {
		account = agentaccount.DefaultName
	}
	workingDir := ""
	for _, config := range configs {
		if config.Name == request.Destination.Workspace.ID {
			workingDir = config.WorkingDir
			break
		}
	}
	if workingDir == "" {
		return transitionplan.PrivacyProof{Mode: mode}, nil
	}
	preflightRequest := privacygate.Request{Project: request.Destination.ProjectID,
		WorkingDir: workingDir, Provider: request.Destination.Provider, Account: account,
		PrivacyMode: mode, OpaqueWorkspace: true}
	result, err := privacygate.Decide(preflightRequest)
	if err != nil {
		return transitionplan.PrivacyProof{}, fmt.Errorf("privacy preflight: %w", err)
	}
	acknowledgedResult := false
	if acknowledged && string(result.Decision.Decision) == "require_ack" {
		preflightRequest.Acknowledged = true
		checked, checkErr := privacygate.Check(preflightRequest)
		if checkErr != nil {
			return transitionplan.PrivacyProof{}, fmt.Errorf("privacy acknowledgement: %w", checkErr)
		}
		result = checked
		acknowledgedResult = true
	}
	b, err := json.Marshal(struct {
		Result       privacygate.Result `json:"result"`
		Acknowledged bool               `json:"acknowledged"`
	}{Result: result, Acknowledged: acknowledgedResult})
	if err != nil {
		return transitionplan.PrivacyProof{}, err
	}
	sum := sha256.Sum256(b)
	proofAccount := result.Account
	if _, ok := providercfg.AgentProfileName(request.Destination.Provider); ok {
		proofAccount = account
	}
	return transitionplan.PrivacyProof{Mode: mode, Decision: string(result.Decision.Decision),
		PreflightRef: "sha256:" + hex.EncodeToString(sum[:]), Provider: transitionProviderID(request.Destination.Provider),
		Account: proofAccount, Acknowledged: acknowledgedResult}, nil
}

func transitionProviderID(value string) string {
	if name, ok := providercfg.AgentProfileName(value); ok {
		return "api:" + name
	}
	return strings.ToLower(strings.TrimSpace(value))
}

func identityProject(identity *transitionplan.Identity) string {
	if identity == nil {
		return "fresh"
	}
	return identity.ProjectID
}
func identityProvider(identity *transitionplan.Identity) string {
	if identity == nil {
		return "none"
	}
	return identity.Provider
}
func identityAccount(identity *transitionplan.Identity) string {
	if identity == nil {
		return "none"
	}
	return identity.Account
}
