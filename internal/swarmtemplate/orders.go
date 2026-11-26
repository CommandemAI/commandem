package swarmtemplate

import (
	"strings"

	"github.com/CommandemAI/commandem/internal/teambrief"
)

// OrdersInput carries what a template Plan cannot know by itself.
type OrdersInput struct {
	// ReadOnly comes from the worker's resolved Loadout mode, never authored.
	ReadOnly bool
	// Verify is the effective check for this worker (worker verify, else
	// caps verify); VerifySource says which ("worker_verify" or "caps_verify").
	Verify       string
	VerifySource string
}

// teammateRelation says what the TEAMMATE is to the recipient: "lead" leads
// me, "report" reports to me, "reviewer" reviews my work, "reviewed_by" is
// reviewed by me, "feeds" hands work to me, "fed_by" receives work from me.
func (p *Plan) edgeTeam(recipient string, roleOf func(string) string) (team []teambrief.Teammate, lead string) {
	seen := map[string]int{}
	add := func(id, relation, ask string) {
		if id == recipient || id == "" {
			return
		}
		if i, ok := seen[id]; ok {
			if team[i].Ask == "" {
				team[i].Ask = ask
			}
			return
		}
		seen[id] = len(team)
		team = append(team, teambrief.Teammate{ID: id, Role: roleOf(id), Relation: relation, Ask: ask})
	}
	for _, e := range p.EffectiveEdges() {
		switch e.Kind {
		case EdgeReportsTo:
			if e.From == recipient {
				lead = e.To
				add(e.To, "lead", e.Label)
			} else if e.To == recipient {
				add(e.From, "report", e.Label)
			}
		case EdgeHandsWork:
			if e.From == recipient {
				add(e.To, "fed_by", e.Label)
			} else if e.To == recipient {
				add(e.From, "feeds", e.Label)
			}
		case EdgeReviews: // From is the reviewed worker, To the reviewer
			if e.From == recipient {
				add(e.To, "reviewer", e.Label)
			} else if e.To == recipient {
				add(e.From, "reviewed_by", e.Label)
			}
		case EdgeAsks:
			if e.From == recipient || e.To == recipient {
				other := e.To
				if e.To == recipient {
					other = e.From
				}
				add(other, "peer", e.Label)
			}
		}
	}
	return team, lead
}

// splitTask turns hand-written task text into the objective and context
// fields. A task that fits the objective cap is the objective; a longer one
// splits at its first blank line (first paragraph is the objective, the rest
// the context). Nothing is dropped; a split that does not fit the caps is
// left for Render to refuse with the field named.
func splitTask(task string) (objective, context string) {
	task = strings.TrimSpace(task)
	if len([]rune(task)) <= teambrief.MaxObjective {
		return task, ""
	}
	if i := strings.Index(task, "\n\n"); i > 0 {
		return strings.TrimSpace(task[:i]), strings.TrimSpace(task[i+2:])
	}
	return task, ""
}

// Orders builds worker i's Orders from the Plan: identity, lead, team, gates
// and comms are computed; only objective, context and scope text come from
// the hand-written task. i is the worker index; a plan without workers (a
// fan-out over projects) uses i = -1 and gets no team. The task is the
// rendered task text for that worker.
func (p *Plan) Orders(i int, task string, in OrdersInput) teambrief.Brief {
	obj, ctx := splitTask(task)
	b := teambrief.Brief{
		SchemaVersion: teambrief.SchemaVersion,
		Author:        teambrief.Author{Kind: "squadron_launch", ID: p.Name},
		Objective:     obj,
		Details:       teambrief.Details{Context: ctx},
		Scope:         teambrief.Scope{ReadOnly: in.ReadOnly},
		Comms:         teambrief.Comms{Format: teambrief.ReportFormat, When: []string{"on_blocked", "on_done"}},
		Provenance: map[string]string{
			"identity": "computed", "team": "computed", "gates": "computed", "comms": "computed",
			"objective": "authored", "instruction_details": "authored",
		},
	}
	b.Identity = teambrief.Identity{Role: "worker", Tier: ""}
	b.Comms.To, b.Comms.Channel = "the chat that launched this template", "swarm_report"
	cls := VerifyDeliver
	if in.ReadOnly {
		cls = VerifyInvariant
	}
	if i >= 0 && i < len(p.Workers) {
		w := p.Workers[i]
		id := p.workerIDAt(i)
		b.Identity.MemberID = id
		b.Identity.Role = id
		if w.Leader {
			b.Identity.Role = "squad leader " + id
		}
		for _, t := range teambrief.Tiers {
			if w.Role == t {
				b.Identity.Tier = t
			}
		}
		roleOf := func(other string) string {
			for j := range p.Workers {
				if p.workerIDAt(j) == other {
					if p.Workers[j].Leader {
						return "squad leader"
					}
					return p.Workers[j].Role
				}
			}
			return ""
		}
		team, lead := p.edgeTeam(id, roleOf)
		if w.Leader {
			// The leader sees every member, whatever the edges say.
			have := map[string]bool{}
			for _, t := range team {
				have[t.ID] = true
			}
			for j := range p.Workers {
				if oid := p.workerIDAt(j); oid != id && !have[oid] {
					team = append(team, teambrief.Teammate{ID: oid, Role: roleOf(oid), Relation: "peer"})
				}
			}
		}
		for k := range team {
			for j := range p.Workers {
				if p.workerIDAt(j) == team[k].ID {
					team[k].Agent = p.Workers[j].Agent
				}
			}
		}
		b.Team = team
		if lead != "" {
			b.Identity.Lead = &teambrief.Lead{ID: lead, Role: roleOf(lead), Channel: "squadron_beat"}
			b.Comms.To, b.Comms.Channel = lead, "squadron_beat"
		}
		if !in.ReadOnly || w.VerifyClass != "" {
			cls = p.EffectiveVerifyClass(i)
		}
	}
	if v := strings.TrimSpace(in.Verify); v != "" {
		g := teambrief.Gate{ID: "g1", Command: v, Class: cls, BaseFail: "unknown", Source: in.VerifySource}
		if cls == VerifyInvariant {
			g.BaseFail = "not_applicable"
		}
		b.Gates = []teambrief.Gate{g}
	}
	return b
}

func (p *Plan) workerIDAt(i int) string { return workerID(p.Workers, i) }
