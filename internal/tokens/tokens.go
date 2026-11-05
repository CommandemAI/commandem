// Package tokens is the token-usage analytics engine: it parses Claude
// transcripts into per-turn usage (input/output/cache tokens + model), and
// aggregates them by project, by session (i.e. by task), by model, and
// overall, with cache-aware per-model cost.
//
// This is the correct-numbers home the older flat-Sonnet `cost` estimate
// lacked: Opus is priced ~1.7x Sonnet, and cache reads are ~0.1x fresh input,
// so a flat rate both understated Opus-heavy work and overstated cache-heavy
// work. On a Max (flat-rate) plan the dollar figure is an estimate against
// list pricing, not an invoice -- the value is the relative analysis (which
// project/task/model burns the most, and how cache-efficient it is).
package tokens

import (
	"bufio"
	"encoding/json"
	"os"
	"sort"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/CommandemAI/commandem/internal/secrets"
	"github.com/CommandemAI/commandem/internal/sources"
	"github.com/CommandemAI/commandem/internal/sources/claude"
	"github.com/CommandemAI/commandem/internal/wiretime"
)

// Pricing is per-1M-token USD list pricing for a model family, cache-aware.
// CacheCreate is the (more expensive) cost of writing context into the cache;
// CacheRead is the (much cheaper) cost of reading it back.
type Pricing struct {
	Input       float64 `json:"input"`
	Output      float64 `json:"output"`
	CacheCreate float64 `json:"cache_create"`
	CacheRead   float64 `json:"cache_read"`
}

// pricing is the published per-1M list pricing per family. Cache multipliers
// follow Anthropic's model: cache_creation ~= 1.25x fresh input, cache_read
// ~= 0.1x fresh input. Update when Anthropic publishes new rates.
var pricing = map[string]Pricing{
	"Opus":   {Input: 5, Output: 25, CacheCreate: 6.25, CacheRead: 0.5},
	"Sonnet": {Input: 3, Output: 15, CacheCreate: 3.75, CacheRead: 0.3},
	"Haiku":  {Input: 1, Output: 5, CacheCreate: 1.25, CacheRead: 0.1},
}

// modelPricing overrides the family rate for a specific model id whose list
// price differs from its family's. Opus 5.5 (released 2026-09-22) is $4/$20 in,
// out with $0.20 cache reads and $5 cache writes, 20% below the Opus 5 rates the
// family row carries, so pricing it as family "Opus" overstated its cost by 20%
// (anthropic.com/claude-opus-5-5, read 2026-09-23). Matched by prefix so a
// dated snapshot id ("claude-opus-5-5-20260922") prices the same.
var modelPricing = map[string]Pricing{
	"claude-opus-5-5": {Input: 4, Output: 20, CacheCreate: 5, CacheRead: 0.2},
}

// PricingForModel returns the pricing for a raw model id: an exact-model
// override when one exists, else its family's rate.
func PricingForModel(model string) Pricing {
	m := strings.ToLower(model)
	for id, p := range modelPricing {
		if strings.HasPrefix(m, id) {
			return p
		}
	}
	return PricingFor(ModelFamily(model))
}

// Unknown/other model ids are priced as Sonnet (a reasonable middle) so cost
// is directional rather than zero; the family label stays "Other" so the
// approximation is visible in a by-model view.
var otherPricing = pricing["Sonnet"]

// ModelFamily classifies a raw model id (e.g. "claude-opus-4-8") into
// Opus/Sonnet/Haiku, or "Other" for anything unrecognized (test/synthetic
// models, or a family shipped after this table was written).
func ModelFamily(model string) string {
	m := strings.ToLower(model)
	switch {
	case strings.Contains(m, "opus"):
		return "Opus"
	case strings.Contains(m, "sonnet"):
		return "Sonnet"
	case strings.Contains(m, "haiku"):
		return "Haiku"
	default:
		return "Other"
	}
}

// PricingFor returns the cache-aware pricing for a family name.
func PricingFor(family string) Pricing {
	if p, ok := pricing[family]; ok {
		return p
	}
	return otherPricing
}

// Usage is a bucket of token counts.
type Usage struct {
	Input       int64 `json:"input_tokens"`
	Output      int64 `json:"output_tokens"`
	CacheCreate int64 `json:"cache_create_tokens"`
	CacheRead   int64 `json:"cache_read_tokens"`
}

func (u Usage) add(o Usage) Usage {
	return Usage{
		Input:       u.Input + o.Input,
		Output:      u.Output + o.Output,
		CacheCreate: u.CacheCreate + o.CacheCreate,
		CacheRead:   u.CacheRead + o.CacheRead,
	}
}

// Total is every token this usage touched (fresh input + cache writes + cache
// reads + output) -- the "how big was this" figure, distinct from billed cost.
func (u Usage) Total() int64 {
	return u.Input + u.Output + u.CacheCreate + u.CacheRead
}

// Cost returns the cache-aware USD cost of this usage under a family's pricing.
func Cost(u Usage, family string) float64 {
	return costAt(u, PricingFor(family))
}

// CostForModel prices usage at its exact model's rate (see modelPricing).
func CostForModel(u Usage, model string) float64 {
	return costAt(u, PricingForModel(model))
}

func costAt(u Usage, p Pricing) float64 {
	return (float64(u.Input)*p.Input +
		float64(u.CacheCreate)*p.CacheCreate +
		float64(u.CacheRead)*p.CacheRead +
		float64(u.Output)*p.Output) / 1e6
}

// Row is one aggregation bucket: a project, a session (task), or a model.
type Row struct {
	Key          string    `json:"key"`
	Label        string    `json:"label"`
	Project      string    `json:"project,omitempty"`
	Provider     string    `json:"provider,omitempty"`
	Profile      string    `json:"profile,omitempty"`
	Model        string    `json:"model,omitempty"`
	Sessions     int       `json:"sessions,omitempty"`
	Turns        int       `json:"turns"`
	Usage        Usage     `json:"usage"`
	CostUSD      float64   `json:"est_cost_usd"`
	LastActivity time.Time `json:"last_activity,omitempty"`
}

// MarshalJSON omits LastActivity when zero -- the struct tag already said
// `,omitempty`, which never fires for a plain time.Time field.
func (r Row) MarshalJSON() ([]byte, error) {
	type wire Row
	return json.Marshal(struct {
		wire
		LastActivity *time.Time `json:"last_activity,omitempty"`
	}{
		wire:         wire(r),
		LastActivity: wiretime.Ptr(r.LastActivity),
	})
}

// CacheHitRate is cache_read / (fresh input + cache_create + cache_read): the
// share of context that came cheaply from cache rather than being (re)billed
// at fresh-input rates. Higher is more efficient. Output is excluded.
func (r Row) CacheHitRate() float64 {
	ctx := r.Usage.Input + r.Usage.CacheCreate + r.Usage.CacheRead
	if ctx == 0 {
		return 0
	}
	return float64(r.Usage.CacheRead) / float64(ctx)
}

// Report bundles the aggregations produced by Build.
type Report struct {
	Period    string    `json:"period,omitempty"`
	Since     time.Time `json:"since,omitempty"`
	ByProject []Row     `json:"by_project"`
	BySession []Row     `json:"by_session"`
	ByModel   []Row     `json:"by_model"`
	Total     Row       `json:"total"`
	Sources   []Source  `json:"sources,omitempty"`
}

// NOTE: deliberately NOT given a MarshalJSON that omits Since when zero,
// unlike Row's identical field above. Report is anonymously embedded in
// cmd/commandem/tokens.go's tokenCLIReport (the ACTUAL `commandem tokens
// --json` output type, via emitJSON(tokenCLIReport{Report: rep, ...})) to
// add Providers/Analysis -- a method on Report would get PROMOTED to
// tokenCLIReport too, silently dropping both (the same hazard confirmed on
// project.Project/agents.AgentRun/swarm.Outcome/recipehub.PluginVersion;
// see their matching notes). tokenCLIReport carries its own shadow
// MarshalJSON for Since instead -- see cmd/commandem/tokens.go.

// Source grades the archive read behind a token analysis. Reported means the
// provider archive inventory was opened (including an observed empty archive);
// unknown means it could not be read. Partial names skipped transcript files.
type Source struct {
	Project  string `json:"project"`
	Provider string `json:"provider"`
	Profile  string `json:"profile"`
	Evidence string `json:"evidence"`
	Partial  bool   `json:"partial,omitempty"`
	Gap      string `json:"gap,omitempty"`
}

// Project is one registered project to scan: its display name and working dir.
type Project struct {
	Name       string
	WorkingDir string
	Provider   string
	Profile    string
	Home       string
}

// turnRec is one assistant turn's usage + model, parsed from a transcript line.
type turnRec struct {
	model string
	usage Usage
	ts    time.Time
}

// modelAgg accumulates one model family's usage within a session.
type modelAgg struct {
	turns int
	usage Usage
	cost  float64 // summed per turn at each turn's exact model rate
}

// sessionScan is one session's fully-aggregated row plus its per-model mix (so
// the by-model view stays exact even when a single session spans models).
type sessionScan struct {
	row    Row
	models map[string]*modelAgg
}

type projectScan struct {
	sessions []sessionScan
	source   Source
}

// Build scans every project's transcripts (in parallel) and folds the per-turn
// usage into by-project, by-session, by-model, and overall aggregations. A
// non-zero `since` filters to turns at or after that time (by transcript
// timestamp). Sessions with no billable turns in-window are omitted.
func Build(projects []Project, since time.Time) Report {
	scans := make([]projectScan, len(projects))
	var g errgroup.Group
	g.SetLimit(sources.FanoutLimit)
	for i, p := range projects {
		i, p := i, p
		g.Go(func() error {
			scans[i] = scanProject(p, since)
			return nil
		})
	}
	_ = g.Wait()

	report := Report{Since: since}
	byProject := map[string]*Row{}
	byModel := map[string]*Row{}
	total := Row{Key: "total", Label: "Total"}

	for _, scan := range scans {
		report.Sources = append(report.Sources, scan.source)
		for _, s := range scan.sessions {
			report.BySession = append(report.BySession, s.row)

			pr := byProject[s.row.Project]
			if pr == nil {
				pr = &Row{Key: s.row.Project, Label: s.row.Project, Project: s.row.Project}
				byProject[s.row.Project] = pr
			}
			pr.Sessions++
			pr.Turns += s.row.Turns
			pr.Usage = pr.Usage.add(s.row.Usage)
			pr.CostUSD += s.row.CostUSD
			if s.row.LastActivity.After(pr.LastActivity) {
				pr.LastActivity = s.row.LastActivity
			}

			for fam, ma := range s.models {
				mr := byModel[fam]
				if mr == nil {
					mr = &Row{Key: fam, Label: fam, Model: fam}
					byModel[fam] = mr
				}
				mr.Turns += ma.turns
				mr.Usage = mr.Usage.add(ma.usage)
				mr.CostUSD += ma.cost
			}

			total.Sessions++
			total.Turns += s.row.Turns
			total.Usage = total.Usage.add(s.row.Usage)
			total.CostUSD += s.row.CostUSD
		}
	}

	report.ByProject = mapRows(byProject)
	report.ByModel = mapRows(byModel)
	report.Total = total
	sortByCost(report.ByProject)
	sortByCost(report.ByModel)
	sortByCost(report.BySession)
	return report
}

// scanProject reads every session for one project and aggregates each into a
// sessionScan. Errors (missing dir, unreadable file) yield fewer rows, never a
// failure -- token analytics is best-effort observation.
func scanProject(p Project, since time.Time) projectScan {
	source := Source{Project: p.Name, Provider: p.Provider, Profile: p.Profile, Evidence: "reported"}
	sessions, err := claude.SessionsAt(p.Home, p.WorkingDir)
	if err != nil {
		source.Evidence = "unknown"
		source.Gap = "archive inventory unavailable: " + err.Error()
		return projectScan{source: source}
	}
	var out []sessionScan
	for _, s := range sessions {
		turns, err := scanSession(s.Path, since)
		if err != nil {
			source.Partial = true
			source.Gap = "one or more transcript files were unreadable"
			continue
		}
		if len(turns) == 0 {
			continue
		}
		key := p.Name + ":" + s.ID
		if p.Profile != "" {
			key = p.Name + ":" + p.Profile + ":" + s.ID
		}
		row := Row{
			Key:          key,
			Label:        sessionLabel(s),
			Project:      p.Name,
			Provider:     p.Provider,
			Profile:      p.Profile,
			Sessions:     1,
			LastActivity: s.LastActivity,
		}
		models := map[string]*modelAgg{}
		famBytes := map[string]int64{}
		for _, t := range turns {
			fam := ModelFamily(t.model)
			row.Turns++
			row.Usage = row.Usage.add(t.usage)
			cost := CostForModel(t.usage, t.model)
			row.CostUSD += cost
			ma := models[fam]
			if ma == nil {
				ma = &modelAgg{}
				models[fam] = ma
			}
			ma.cost += cost
			ma.turns++
			ma.usage = ma.usage.add(t.usage)
			famBytes[fam] += t.usage.Total()
			if !t.ts.IsZero() && t.ts.After(row.LastActivity) {
				row.LastActivity = t.ts
			}
		}
		row.Model = dominant(famBytes)
		out = append(out, sessionScan{row: row, models: models})
	}
	return projectScan{sessions: out, source: source}
}

// transcriptLine is the subset of a JSONL transcript line we bill on.
type transcriptLine struct {
	Type    string `json:"type"`
	Message struct {
		ID    string `json:"id"`
		Model string `json:"model"`
		Usage struct {
			Input       int64 `json:"input_tokens"`
			Output      int64 `json:"output_tokens"`
			CacheCreate int64 `json:"cache_creation_input_tokens"`
			CacheRead   int64 `json:"cache_read_input_tokens"`
		} `json:"usage"`
	} `json:"message"`
	RequestID string `json:"requestId"`
	Timestamp string `json:"timestamp"`
}

// scanSession parses one transcript file into its billable assistant turns.
//
// Claude writes one assistant message as several JSONL lines (one per content
// block) that share message.id + requestId and repeat the same usage object;
// only output_tokens grows. Lines are therefore merged per message at the
// field-wise maximum (the same rule BuildArchive uses), so a message counts
// once. A line with no message id has no identity and is counted as it stands.
func scanSession(path string, since time.Time) ([]turnRec, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var turns []turnRec
	byKey := map[uint64]int{} // message identity -> index in turns; -1 = merged into an out-of-window message
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1024*1024), 16*1024*1024)
	for sc.Scan() {
		var ln transcriptLine
		if json.Unmarshal(sc.Bytes(), &ln) != nil || ln.Type != "assistant" {
			continue
		}
		u := Usage{
			Input:       ln.Message.Usage.Input,
			Output:      ln.Message.Usage.Output,
			CacheCreate: ln.Message.Usage.CacheCreate,
			CacheRead:   ln.Message.Usage.CacheRead,
		}
		if u.Total() == 0 {
			continue
		}
		var key uint64
		if ln.Message.ID != "" {
			key = hashKey(ln.Message.ID, ln.RequestID)
			if i, seen := byKey[key]; seen {
				if i >= 0 {
					turns[i].usage = maxUsage(turns[i].usage, u)
				}
				continue
			}
		}
		var ts time.Time
		if ln.Timestamp != "" {
			ts, _ = time.Parse(time.RFC3339Nano, ln.Timestamp)
		}
		if !since.IsZero() && !ts.IsZero() && ts.Before(since) {
			if key != 0 {
				byKey[key] = -1
			}
			continue
		}
		if key != 0 {
			byKey[key] = len(turns)
		}
		turns = append(turns, turnRec{model: ln.Message.Model, usage: u, ts: ts})
	}
	return turns, sc.Err()
}

// sessionLabel is the human "task" name for a session row: its title (derived
// from the opening message) when present, else a short session-id stub.
func sessionLabel(s claude.Session) string {
	if t := strings.TrimSpace(s.Title); t != "" {
		// The title is the opening user message -- redact it like every other
		// transcript-reading surface (log/diff/search), so a secret pasted into
		// a first prompt can't surface in a by-session row. Honors
		// COMMANDEM_NO_REDACT via secrets.Redact.
		r, _ := secrets.Redact(t)
		return r
	}
	if len(s.ID) > 8 {
		return s.ID[:8]
	}
	return s.ID
}

// dominant returns the family with the most bytes, "" if empty.
func dominant(byteCount map[string]int64) string {
	var best string
	var bestN int64 = -1
	for fam, n := range byteCount {
		if n > bestN {
			best, bestN = fam, n
		}
	}
	return best
}

func mapRows(m map[string]*Row) []Row {
	out := make([]Row, 0, len(m))
	for _, r := range m {
		out = append(out, *r)
	}
	return out
}

// sortByCost orders rows by estimated cost desc, then total tokens desc, then
// label -- a stable, deterministic "biggest first" ordering.
func sortByCost(rows []Row) {
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].CostUSD != rows[j].CostUSD {
			return rows[i].CostUSD > rows[j].CostUSD
		}
		if rows[i].Usage.Total() != rows[j].Usage.Total() {
			return rows[i].Usage.Total() > rows[j].Usage.Total()
		}
		return rows[i].Label < rows[j].Label
	})
}
