package main

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/loadout"
	"github.com/CommandemAI/commandem/internal/modelpool"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/swarmtemplate"
)

// swarmTemplatePoolInputs supplies the usage facts a tier pick depends on:
// fleet usage rows from the caches alone (no provider call, nothing written)
// and the bound accounts per agent. Tests replace it with fixture rows.
var swarmTemplatePoolInputs = func(now time.Time) modelpool.Inputs {
	accounts := map[string][]string{}
	for _, agent := range []string{"claude", "codex", "gemini"} {
		for _, p := range usageProfiles(agent) {
			accounts[agent] = append(accounts[agent], p.Name)
		}
	}
	catalogs := map[string][]string{}
	for _, p := range usageProfiles("antigravity") {
		if models := modelpool.ReadAntigravityTierCatalog(p, now); len(models) > 0 {
			catalogs[p.Name] = models
		}
	}
	return modelpool.Inputs{Accounts: accounts, Rows: readFleetUsageNoProbe(now).Rows, Now: now, AntigravityCatalogs: catalogs}
}

func usageProfiles(agent string) []agentaccount.Profile {
	profiles, err := agentaccount.List(agent)
	if err != nil {
		return nil
	}
	return profiles
}

// swarmTemplateTiers resolves tier picks for one compile. Pools and usage are
// read once, lazily, and only when a template names a tier. Each pick counts
// as a live lane for the next, so a roster spreads across equal accounts.
type swarmTemplateTiers struct {
	loaded bool
	in     modelpool.Inputs
	note   string
	err    error
}

func (s *swarmTemplateTiers) pick(tier string) (modelpool.Choice, error) {
	if !s.loaded {
		s.loaded = true
		now := time.Now().UTC()
		s.in = swarmTemplatePoolInputs(now)
		s.in.Pools, s.note, s.err = modelpool.Load(support.Path(modelpool.File))
		s.in.LiveLanes = map[string]int{}
	}
	if s.err != nil {
		return modelpool.Choice{}, fmt.Errorf("read model pools: %w", s.err)
	}
	ch := modelpool.Pick(tier, s.in)
	if ch.Picked {
		s.in.LiveLanes[modelpool.LaneKey(ch.Agent, ch.Account)]++
	}
	return ch, nil
}

// swarmTemplateTierDecide says which tier, if any, supplies a worker's route.
// Precedence, highest first: worker fields, worker Loadout, worker tier,
// routing fields, routing Loadout, routing tier. A layer that fixes the agent
// leaves every tier below it unconsulted: a pool only fills what nothing above
// it set.
func swarmTemplateTierDecide(l *swarmTemplateLoadouts, routing swarmtemplate.Routing, w *swarmtemplate.Worker) (tier, source string) {
	names := func(ref string) bool {
		if strings.TrimSpace(ref) == "" {
			return false
		}
		lo, err := l.resolve(strings.TrimSpace(ref))
		return err == nil && lo.Settings().Agent != ""
	}
	if w != nil {
		if w.Agent != "" || names(w.Loadout) {
			return "", ""
		}
		if w.Tier != "" {
			return w.Tier, "worker"
		}
	}
	if routing.Agent != "" || names(routing.Loadout) {
		return "", ""
	}
	if routing.Tier != "" {
		return routing.Tier, "routing"
	}
	return "", ""
}

// swarmTemplateApplyTier folds a tier pick into the squadron-wide routing the
// Loadout layering starts from. A worker tier replaces the routing fields (it
// outranks them); a routing tier only fills fields that are still empty.
func swarmTemplateApplyTier(routing swarmtemplate.Routing, source string, ch modelpool.Choice) swarmtemplate.Routing {
	account := ch.Account
	if account == agentaccount.DefaultName {
		account = ""
	}
	if source == "worker" {
		routing.Agent, routing.Model, routing.Effort, routing.Account = ch.Agent, ch.Model, ch.Effort, account
		return routing
	}
	routing.Agent = ch.Agent
	for _, f := range []struct {
		dst *string
		src string
	}{{&routing.Model, ch.Model}, {&routing.Effort, ch.Effort}, {&routing.Account, account}} {
		if *f.dst == "" {
			*f.dst = f.src
		}
	}
	return routing
}

// swarmTemplateApplyRouting resolves one worker's route: the tier pick first
// (when one applies), then the Loadout layering over it.
func swarmTemplateApplyRouting(l *swarmTemplateLoadouts, t *swarmTemplateTiers, routing swarmtemplate.Routing, w *swarmtemplate.Worker, n int) (route swarmtemplate.Routing, view *swarmTemplateLoadoutView, mode loadout.Mode, lerr error, choice *swarmTemplatePoolChoice, err error) {
	if tier, source := swarmTemplateTierDecide(l, routing, w); tier != "" {
		ch, perr := t.pick(tier)
		if perr != nil {
			return routing, nil, mode, nil, nil, fmt.Errorf("template worker %d: %w", n, perr)
		}
		if ch.Refused || !ch.Picked {
			return routing, nil, mode, nil, nil, fmt.Errorf("template worker %d: %s", n, ch.Reason)
		}
		routing = swarmTemplateApplyTier(routing, source, ch)
		choice = &swarmTemplatePoolChoice{Choice: ch, Source: source}
	}
	route, view, mode, lerr = swarmTemplateApplyLoadout(l, routing, w)
	return route, view, mode, lerr, choice, nil
}

// swarmTemplatePoolChoice is the preview's account of a tier pick: the pool's
// own choice (agent, model, account, reason, every candidate considered) plus
// which template layer named the tier (worker or routing).
type swarmTemplatePoolChoice struct {
	modelpool.Choice
	Source string `json:"source"`
}

func swarmTemplatePrintTier(out io.Writer, w swarmTemplatePreviewWorker) {
	c := w.PoolChoice
	if c == nil {
		return
	}
	fmt.Fprintf(out, "   Tier %s (from %s): %s\n", c.Tier, c.Source, swarmTemplateChoiceLabel(*c))
	fmt.Fprintf(out, "   Tier reason: %s\n", c.Reason)
	fmt.Fprintf(out, "   considered:\n")
	for _, line := range swarmTemplateConsideredLines(*c) {
		fmt.Fprintf(out, "     %s\n", line)
	}
}

func swarmTemplateChoiceLabel(c swarmTemplatePoolChoice) string {
	s := c.Agent
	if c.Model != "" {
		s += " " + c.Model
	}
	if c.Account != "" {
		s += " on " + c.Account
	}
	if c.HeadroomUnknown {
		s += " (headroom unknown)"
	}
	return s
}

func swarmTemplateConsideredLines(c swarmTemplatePoolChoice) []string {
	var lines []string
	for _, x := range c.Considered {
		line := x.Candidate.Agent
		if x.Candidate.Model != "" {
			line += " " + x.Candidate.Model
		}
		if x.Candidate.Account != "" {
			line += " on " + x.Candidate.Account
		}
		line += ": " + x.State
		if x.Windows != "" {
			line += " (" + x.Windows + ")"
		}
		if x.WhyNot != "" {
			line += ", " + x.WhyNot
		}
		lines = append(lines, line)
	}
	return lines
}
