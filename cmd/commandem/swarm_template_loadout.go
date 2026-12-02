package main

import (
	"fmt"
	"io"
	"strings"

	"github.com/CommandemAI/commandem/internal/loadout"
	"github.com/CommandemAI/commandem/internal/swarmtemplate"
)

// swarmTemplateLoadoutView is the preview's account of how one worker's
// Loadout was applied: which Loadout, where the reference came from, which
// route fields it supplied, and how its permission mode is honored.
type swarmTemplateLoadoutView struct {
	Ref         string   `json:"ref"`
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Source      string   `json:"source"` // worker | routing
	FromLoadout []string `json:"from_loadout,omitempty"`
	Skipped     string   `json:"skipped,omitempty"`
	// NotApplied lists Loadout settings that are not exported or not used for
	// an unattended worker, so nothing is dropped silently.
	NotApplied   []string `json:"not_applied,omitempty"`
	Mode         string   `json:"mode"`
	ReadOnly     bool     `json:"read_only,omitempty"`
	ModeNote     string   `json:"mode_note"`
	Privacy      string   `json:"privacy,omitempty"`
	Integrations []string `json:"integrations,omitempty"`
}

// swarmTemplateLoadouts lazily reads the app-exported Loadout file once per
// compile, and only when a template actually references a Loadout.
type swarmTemplateLoadouts struct {
	loaded bool
	file   loadout.File
	err    error
}

func (s *swarmTemplateLoadouts) resolve(ref string) (loadout.Loadout, error) {
	if !s.loaded {
		s.file, s.err = loadout.Load()
		s.loaded = true
	}
	if s.err != nil {
		return loadout.Loadout{}, fmt.Errorf("read Loadouts: %w", s.err)
	}
	l, err := s.file.Resolve(ref)
	if err != nil {
		return loadout.Loadout{}, err
	}
	return l, nil
}

// swarmTemplateApplyLoadout layers one worker's route. Precedence, highest
// first: the worker's explicit fields, the worker's own Loadout, the
// squadron-wide explicit routing fields, the squadron-wide routing Loadout.
// A Loadout's model, effort and account belong to its own provider, so they
// are dropped when a higher layer picks a different agent.
func swarmTemplateApplyLoadout(l *swarmTemplateLoadouts, routing swarmtemplate.Routing, w *swarmtemplate.Worker) (swarmtemplate.Routing, *swarmTemplateLoadoutView, loadout.Mode, error) {
	route := routing
	ref, source := strings.TrimSpace(routing.Loadout), "routing"
	var worker swarmtemplate.Worker
	if w != nil {
		worker = *w
		if strings.TrimSpace(w.Loadout) != "" {
			ref, source = strings.TrimSpace(w.Loadout), "worker"
		}
	}
	explicit := func(r swarmtemplate.Routing, wk swarmtemplate.Worker) swarmtemplate.Routing {
		out := r
		for _, f := range []struct {
			dst *string
			src string
		}{{&out.Role, wk.Role}, {&out.Agent, wk.Agent}, {&out.Model, wk.Model}, {&out.Effort, wk.Effort}, {&out.Account, wk.Account}} {
			if f.src != "" {
				*f.dst = f.src
			}
		}
		return out
	}
	if ref == "" {
		return explicit(route, worker), nil, loadout.Mode{}, nil
	}
	lo, err := l.resolve(ref)
	if err != nil {
		return route, nil, loadout.Mode{}, err
	}
	set := lo.Settings()
	type fields struct{ agent, model, effort, account string }
	type layer struct {
		f         fields
		isLoadout bool
	}
	squad := layer{f: fields{routing.Agent, routing.Model, routing.Effort, routing.Account}}
	own := layer{f: fields{set.Agent, set.Model, set.Effort, set.Account}, isLoadout: true}
	var layers []layer
	if source == "worker" {
		layers = []layer{squad, own}
	} else {
		layers = []layer{own, squad}
	}
	layers = append(layers, layer{f: fields{worker.Agent, worker.Model, worker.Effort, worker.Account}})
	compute := func(skipLoadout bool) (fields, map[string]bool) {
		var cur fields
		origin := map[string]bool{}
		for _, ly := range layers {
			if skipLoadout && ly.isLoadout {
				continue
			}
			for _, f := range []struct {
				name string
				dst  *string
				src  string
			}{{"agent", &cur.agent, ly.f.agent}, {"model", &cur.model, ly.f.model}, {"effort", &cur.effort, ly.f.effort}, {"account", &cur.account, ly.f.account}} {
				if f.src != "" {
					*f.dst = f.src
					origin[f.name] = ly.isLoadout
				}
			}
		}
		return cur, origin
	}
	view := &swarmTemplateLoadoutView{Ref: ref, ID: lo.ID, Name: lo.Name, Source: source, Privacy: lo.PrivacyMode, Integrations: lo.Integrations}
	cur, origin := compute(false)
	if set.Agent == "" && (set.Model != "" || set.Effort != "" || set.Account != "") {
		// A Loadout that names no agent cannot say which provider its model,
		// effort and account belong to: apply none of them.
		view.Skipped = "the Loadout names no agent, so its model, effort and account are not applied"
		cur, origin = compute(true)
	} else if set.Agent != "" && cur.agent != "" && !strings.EqualFold(cur.agent, set.Agent) {
		// A different provider was chosen explicitly: the Loadout's model,
		// effort and account belong to its own provider, so none apply.
		view.Skipped = fmt.Sprintf("agent %s chosen explicitly; the Loadout's %s model, effort and account do not apply", cur.agent, set.Agent)
		cur, origin = compute(true)
	}
	route.Agent, route.Model, route.Effort, route.Account = cur.agent, cur.model, cur.effort, cur.account
	if worker.Role != "" {
		route.Role = worker.Role
	}
	route.Loadout = ref
	for _, n := range []string{"agent", "model", "effort", "account"} {
		if origin[n] {
			view.FromLoadout = append(view.FromLoadout, n)
		}
	}
	view.NotApplied = []string{"persona, autonomy, elevated/override flags, role bindings, per-provider accounts and app presentation settings are not exported and not applied"}
	if len(lo.Integrations) > 0 {
		view.NotApplied = append(view.NotApplied, fmt.Sprintf("integrations (%d listed) are not applied to unattended workers", len(lo.Integrations)))
	}
	mode, merr := loadout.ResolveMode(lo.PermissionMode)
	view.Mode, view.ModeNote, view.ReadOnly = mode.Declared, mode.Note, mode.ReadOnly
	if merr != nil {
		return route, view, mode, merr
	}
	if perr := lo.CheckPrivacy(); perr != nil {
		return route, view, mode, perr
	}
	// A worker's own Loadout supplies route fields but never relaxes the
	// squadron-wide Loadout's limits: that Loadout is always resolved (so an
	// unknown one is refused), its privacy is checked, and a read-only mode
	// stays read-only for every worker.
	if source == "worker" {
		if wide := strings.TrimSpace(routing.Loadout); wide != "" && wide != ref {
			wl, werr := l.resolve(wide)
			if werr != nil {
				// No view: an unknown squadron-wide Loadout is refused outright.
				return route, nil, mode, werr
			}
			wm, werr := loadout.ResolveMode(wl.PermissionMode)
			if werr != nil {
				return route, view, mode, fmt.Errorf("squadron-wide Loadout %q: %w", wl.Name, werr)
			}
			if perr := wl.CheckPrivacy(); perr != nil {
				return route, view, mode, perr
			}
			if wm.ReadOnly && !mode.ReadOnly {
				mode = wm
				view.Mode, view.ModeNote, view.ReadOnly = wm.Declared, "squadron-wide Loadout "+wl.Name+" keeps this worker read-only: "+wm.Note, true
			}
		}
	}
	return route, view, mode, nil
}

func swarmTemplatePrintLoadout(out io.Writer, w swarmTemplatePreviewWorker) {
	v := w.LoadoutApplied
	if v == nil {
		return
	}
	from := "nothing"
	if len(v.FromLoadout) > 0 {
		from = strings.Join(v.FromLoadout, ", ")
	}
	fmt.Fprintf(out, "   Loadout %q (from %s): supplies %s; agent=%s model=%s effort=%s account=%s\n", v.Name, v.Source, from, w.Routing.Agent, w.Routing.Model, w.Routing.Effort, w.Routing.Account)
	fmt.Fprintf(out, "   Loadout %s\n", v.ModeNote)
	if v.Skipped != "" {
		fmt.Fprintf(out, "   Loadout skipped fields: %s\n", v.Skipped)
	}
	for _, n := range v.NotApplied {
		fmt.Fprintf(out, "   Loadout not applied: %s\n", n)
	}
}
