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
// (the swarm agent teams design note (internal) section 3.2, unit U4). Nothing here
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
	// Role and Account are shown because an account chosen by definition
	// content selects spend (design 4.1).
	Role    string `json:"role,omitempty"`
	Account string `json:"account,omitempty"`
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
func swarmTemplateResolveDefinition(index int, ref string, c registry.ProjectConfig, route, explicit swarmtemplate.Routing) (*swarmTemplateWorkerDefinition, error) {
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
	// Real dispatch resolves an unnamed engine through role and preference
	// logic that preview does not run, so nothing is guessed here.
	engine := strings.TrimSpace(route.Agent)
	if engine == "" {
		engine = string(snap.Definition.Routing.Engine)
	}
	out := &swarmTemplateWorkerDefinition{Pin: snap.Pin}
	if engine == "" {
		out.Applied = swarmTemplateApplied{Role: first(explicit.Role, snap.Definition.Routing.Role, route.Role), Account: first(explicit.Account, snap.Definition.Routing.Account, route.Account)}
		out.Unhonoured = []agentdef.UnhonouredField{{Field: "routing.engine", Class: agentdef.ClassSafety, Reason: "engine not determined: set the worker's agent or the definition's routing.engine; preview does not guess, so per-engine honouring was not evaluated"}}
		return out, nil
	}
	applied := agentdef.Project(snap.Definition, engine, agentdef.ProjectContext{ExplicitAgent: route.Agent, ExplicitModel: route.Model, ExplicitEffort: route.Effort})
	if applied.Conflict != "" {
		return nil, fmt.Errorf("template worker %d (%s) definition %s conflicts with the declared routing (declared agent %q, definition engine %q): %s", index+1, c.Name, ref, route.Agent, string(snap.Definition.Routing.Engine), applied.Conflict)
	}
	out.Applied = swarmTemplateApplied{Engine: applied.Engine, Model: applied.Model, Effort: applied.Effort, Role: first(explicit.Role, applied.Role, route.Role), Account: first(explicit.Account, applied.Account, route.Account)}
	out.Honoured, out.Unhonoured = applied.Honoured, applied.Unhonoured
	// The worker's own value outranks the definition's; say so in the list.
	for i, h := range out.Honoured {
		switch {
		case h == "routing.account" && explicit.Account != "":
			out.Honoured[i] = "routing.account (overridden by worker account)"
		case h == "routing.role" && explicit.Role != "":
			out.Honoured[i] = "routing.role (overridden by worker role)"
		}
	}
	return out, nil
}

// first returns the first non-empty value: worker's own field, then the
// definition's, then the template routing default (design 4.1).
func first(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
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
		parts := []string{"engine not determined"}
		if a.Engine != "" {
			parts = []string{"engine=" + a.Engine}
		}
		for _, kv := range [][2]string{{"model", a.Model}, {"effort", a.Effort}, {"role", a.Role}, {"account", a.Account}} {
			if kv[1] != "" {
				parts = append(parts, kv[0]+"="+kv[1])
			}
		}
		fmt.Fprintf(out, "   would apply (not executable in this release): %s\n", strings.Join(parts, " "))
	}
	if len(w.Honoured) > 0 {
		fmt.Fprintf(out, "   would honour  %s\n", strings.Join(w.Honoured, ", "))
	}
	for _, u := range w.Unhonoured {
		label := "quality"
		if u.Class == agentdef.ClassSafety {
			label = "SAFETY, would refuse execution"
		}
		fmt.Fprintf(out, "   UNHONOURED (%s): %s: %s\n", label, u.Field, u.Reason)
	}
}
