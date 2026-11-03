package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/CommandemAI/commandem/internal/agentdef"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/swarmtemplate"
)

// Preview-only wiring for per-worker Agent Builder definitions
// (docs/design-swarm-agent-teams.md section 3.2, unit U4). Nothing here
// executes: a resolved definition makes execution unavailable in this release
// and swarmTemplateExecute refuses before any run record or worktree exists.
// Every new JSON field is omitempty, so a template without a definition keeps
// its exact preview bytes.

// swarmTemplateApplied is what the worker would run as after the definition is
// projected onto its engine. It is a declaration, not a provider probe.
type swarmTemplateApplied struct {
	Engine string `json:"engine,omitempty"`
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
}

type swarmTemplateWorkerDefinition struct {
	Pin        agentdef.DefinitionPin
	Applied    swarmTemplateApplied
	Honoured   []string
	Unhonoured []agentdef.UnhonouredField
}

// swarmTemplateResolveDefinition resolves one worker's definition read-only
// and projects it. ref is the worker's own definition, else the template
// default; "" means the worker has none.
func swarmTemplateResolveDefinition(index int, ref string, c registry.ProjectConfig, route swarmtemplate.Routing) (*swarmTemplateWorkerDefinition, error) {
	if ref == "" {
		return nil, nil
	}
	parsed, err := agentdef.ParseRef(ref)
	if err != nil {
		return nil, fmt.Errorf("template worker %d (%s): %w", index+1, c.Name, err)
	}
	snap, err := agentdef.ResolveReadOnly(parsed, c.WorkingDir)
	if err != nil {
		return nil, fmt.Errorf("template worker %d (%s) definition %s: %w", index+1, c.Name, ref, err)
	}
	engine := strings.TrimSpace(route.Agent)
	if engine == "" {
		engine = string(snap.Definition.Routing.Engine)
	}
	if engine == "" {
		engine = "claude"
	}
	applied := agentdef.Project(snap.Definition, engine, agentdef.ProjectContext{ExplicitAgent: route.Agent, ExplicitModel: route.Model, ExplicitEffort: route.Effort})
	if applied.Conflict != "" {
		return nil, fmt.Errorf("template worker %d (%s) definition %s conflicts with the declared routing (declared agent %q, definition engine %q): %s", index+1, c.Name, ref, route.Agent, string(snap.Definition.Routing.Engine), applied.Conflict)
	}
	return &swarmTemplateWorkerDefinition{Pin: snap.Pin, Applied: swarmTemplateApplied{Engine: applied.Engine, Model: applied.Model, Effort: applied.Effort}, Honoured: applied.Honoured, Unhonoured: applied.Unhonoured}, nil
}

const swarmTemplateDefinitionNotBuilt = "definition execution is not built yet"

// swarmTemplateFinishDefinitions fills the plan-level fields once every worker
// has been compiled. No-op without a definition (byte-identical preview).
func swarmTemplateFinishDefinitions(r *swarmTemplatePreview) {
	any := false
	var blockers []string
	for i, w := range r.Workers {
		if w.Definition == nil {
			continue
		}
		any = true
		for _, u := range w.Unhonoured {
			if u.Class == agentdef.ClassSafety {
				blockers = append(blockers, fmt.Sprintf("worker %d %s: %s", i+1, u.Field, u.Reason))
			}
		}
	}
	if !any {
		return
	}
	r.ExecutionAvailable = false
	r.ExecutionBoundary = swarmTemplateDefinitionNotBuilt
	r.ExecutionBlockers = blockers
	r.PlanRevision = swarmTemplatePlanRevision(r)
}

// swarmTemplatePlanRevision hashes everything a reviewer sees: the template
// ref, rendered params, caps, and per worker the task, routing, definition
// pin and honoured/unhonoured lists. Struct and sorted-map JSON is canonical.
func swarmTemplatePlanRevision(r *swarmTemplatePreview) string {
	type worker struct {
		Project    string                     `json:"project"`
		Task       string                     `json:"task"`
		Routing    swarmtemplate.Routing      `json:"routing"`
		Verify     string                     `json:"verify"`
		Definition *agentdef.DefinitionPin    `json:"definition"`
		Applied    *swarmTemplateApplied      `json:"applied"`
		Honoured   []string                   `json:"honoured"`
		Unhonoured []agentdef.UnhonouredField `json:"unhonoured"`
	}
	body := struct {
		Source  any                        `json:"source"`
		Params  map[string]string          `json:"parameters"`
		Caps    swarmtemplate.RenderedCaps `json:"caps"`
		Routing swarmtemplate.Routing      `json:"routing"`
		Workers []worker                   `json:"workers"`
	}{r.Source, r.Parameters, r.Caps, r.Routing, nil}
	for _, w := range r.Workers {
		body.Workers = append(body.Workers, worker{w.Project, w.Task, w.Routing, w.Verify, w.Definition, w.Applied, w.Honoured, w.Unhonoured})
	}
	raw, _ := json.Marshal(body)
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}

func swarmTemplateHasDefinition(r swarmTemplatePreview) bool {
	for _, w := range r.Workers {
		if w.Definition != nil {
			return true
		}
	}
	return false
}

// swarmTemplatePrintDefinition renders the per-worker definition lines (human
// form) under the worker's existing line.
func swarmTemplatePrintDefinition(out io.Writer, w swarmTemplatePreviewWorker) {
	if w.Definition == nil {
		return
	}
	kind := "mutable file; pinned by digest"
	if w.Definition.Source == string(agentdef.RefLibrary) {
		kind = "immutable library version"
	}
	fmt.Fprintf(out, "   definition  %s  sha256 %s  (%s)\n", w.Definition.Ref, w.Definition.SHA256, kind)
	if a := w.Applied; a != nil {
		fmt.Fprintf(out, "   applied     engine=%s model=%s effort=%s\n", a.Engine, a.Model, a.Effort)
	}
	if len(w.Honoured) > 0 {
		fmt.Fprintf(out, "   honoured    %s\n", strings.Join(w.Honoured, ", "))
	}
	for _, u := range w.Unhonoured {
		label := "quality, will proceed"
		if u.Class == agentdef.ClassSafety {
			label = "SAFETY, execution refused"
		}
		fmt.Fprintf(out, "   UNHONOURED (%s): %s: %s\n", label, u.Field, u.Reason)
	}
}
