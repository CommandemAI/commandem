package tokens

// All-agents archive analysis: what a project REALLY used, across every agent
// whose local archive commandem can read (Claude main + subagent transcripts,
// every registered Codex home, Gemini), windowed by EVENT timestamp, attributed
// to a project by recorded working directory, de-duplicated by real identity.
//
// Trigger (2026-11-05): `tokens Commandem --period 30d` reported 14.4B Claude
// tokens and nothing else while the owner's Codex accounts, used mostly on this
// repository, registered far higher. The legacy report (Build) reads one
// transcript directory per profile, ignores subagent transcripts, ignores every
// other agent. (It also summed every streamed line of a message; that was
// corrected at the root on 2026-11-05, with the --json shape unchanged.) This
// analysis is additive under `all_agents`.

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/wiretime"
)

// ArchiveSchema is the version of the all_agents JSON object. Additive changes
// do not bump it.
const ArchiveSchema = 1

// ArchiveNotRead names a known agent that has no reader and why.
type ArchiveNotRead struct{ Name, Reason string }

// ArchiveRoot is one provider home to read: a Claude config dir (projects/**),
// a Codex home (sessions/**), a Gemini replacement-home (.gemini/tmp/**) or
// the local-chat store (<support>/localchat/*/*.jsonl).
type ArchiveRoot struct {
	Provider string // claude | codex | gemini | local
	Profile  string
	Home     string
}

// ArchiveOptions configures BuildArchive.
type ArchiveOptions struct {
	Projects  []ArchiveProject
	Roots     []ArchiveRoot
	Scope     string // project name; empty = every project
	Since     time.Time
	Period    string
	CacheDir  string           // empty = <support>/cache/tokenarchive
	CacheOnly bool             // never read a transcript: validate by stat and use sidecars only
	NotRead   []ArchiveNotRead // known agents that have no token reader (reported "not_read")
	// InventoryGaps are provider homes the caller could not even list (for
	// example an unreadable account registry); they surface as unknown coverage.
	InventoryGaps []ArchiveCoverage
	Parallel      int
	// Location sets the calendar the daily series is cut in; nil = the
	// machine's local time zone (a day is the user's day, not UTC's).
	Location *time.Location
}

// ArchiveUsage is a usage bucket plus its derived headline numbers.
type ArchiveUsage struct {
	Usage
	Tokens         int64   `json:"tokens"`
	CacheReadShare float64 `json:"cache_read_share"`
}

func newArchiveUsage(u Usage) ArchiveUsage {
	a := ArchiveUsage{Usage: u, Tokens: u.Total()}
	if a.Tokens > 0 {
		a.CacheReadShare = float64(u.CacheRead) / float64(a.Tokens)
	}
	return a
}

// ArchiveDayAgent is one agent's share of one day.
type ArchiveDayAgent struct {
	Provider  string `json:"provider"`
	Tokens    int64  `json:"tokens"`
	CacheRead int64  `json:"cache_read_tokens"`
}

// ArchiveDay is one calendar day of counted usage, split by agent (provider).
// Only days with usage appear; a day that is absent had none in the archives
// that were read. ByAgent is sorted by provider name so the order is stable.
type ArchiveDay struct {
	Day       string            `json:"day"` // YYYY-MM-DD in daily_tz
	Tokens    int64             `json:"tokens"`
	CacheRead int64             `json:"cache_read_tokens"`
	ByAgent   []ArchiveDayAgent `json:"by_agent"`
}

// ArchiveModelRow is one provider/model pair. Model is empty when the
// transcript never recorded one (reported as such, never guessed).
type ArchiveModelRow struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Events   int    `json:"events"`
	ArchiveUsage
	EstCostUSD   *float64   `json:"est_cost_usd"`
	CostEvidence string     `json:"cost_evidence"` // estimated | unknown
	LastActivity *time.Time `json:"last_activity,omitempty"`
}

// ArchiveAccountRow is one agent Profile (account), main and subagent
// streams together.
type ArchiveAccountRow struct {
	Provider    string `json:"provider"`
	Profile     string `json:"profile"`
	Transcripts int    `json:"transcripts"`
	Events      int    `json:"events"`
	ArchiveUsage
	EstCostUSD   *float64   `json:"est_cost_usd"`
	CostEvidence string     `json:"cost_evidence"`
	LastActivity *time.Time `json:"last_activity,omitempty"`
}

// ArchiveAgentRow is one agent/profile/stream.
type ArchiveAgentRow struct {
	Provider    string `json:"provider"`
	Profile     string `json:"profile"`
	Stream      string `json:"stream"` // main | subagent (Claude); main otherwise
	Transcripts int    `json:"transcripts"`
	Events      int    `json:"events"`
	ArchiveUsage
	// EstCostUSD is a list-price estimate and exists only where the repository
	// has a sanctioned price table (Claude). Null means UNKNOWN, never zero.
	EstCostUSD   *float64   `json:"est_cost_usd"`
	CostEvidence string     `json:"cost_evidence"` // estimated | unknown
	LastActivity *time.Time `json:"last_activity,omitempty"`
}

// ArchiveProjectRow is one attributed project (unscoped reports only).
type ArchiveProjectRow struct {
	Project     string `json:"project"`
	Transcripts int    `json:"transcripts"`
	ArchiveUsage
	ClaudeEstCostUSD float64    `json:"claude_est_cost_usd"`
	Events           int        `json:"events"`
	LastActivity     *time.Time `json:"last_activity,omitempty"`
}

type ArchiveMethod struct {
	Method string `json:"method"`
	Tokens int64  `json:"tokens"`
}

// ArchiveReason and ArchiveCwd break unattributed usage down.
type ArchiveReason struct {
	Reason string `json:"reason"`
	Tokens int64  `json:"tokens"`
}

type ArchiveCwd struct {
	Cwd    string `json:"cwd"`
	Reason string `json:"reason"`
	Tokens int64  `json:"tokens"`
}

// ArchiveUnattributed is usage in the window that no project owns. It is
// global: it is NOT part of any project's total, scoped or not.
type ArchiveUnattributed struct {
	Transcripts int `json:"transcripts"`
	ArchiveUsage
	ByReason []ArchiveReason `json:"by_reason"`
	TopCwds  []ArchiveCwd    `json:"top_cwds"`
}

// ArchiveCoverage grades one source.
type ArchiveCoverage struct {
	Provider string `json:"provider"`
	Profile  string `json:"profile,omitempty"`
	// Evidence: reported (archive read), none_found (no archive directory),
	// unknown (could not be read), not_read (known agent, no reader exists).
	Evidence        string `json:"evidence"`
	Files           int    `json:"files"`
	FilesRead       int    `json:"files_read"`
	FilesCached     int    `json:"files_cached"`
	FilesPending    int    `json:"files_pending"`
	FilesUnreadable int    `json:"files_unreadable"`
	FilesBeforeWin  int    `json:"files_before_window"`
	// LinesSkipped counts lines that looked like usage records but failed to
	// parse (format drift): a nonzero value means the totals may be low.
	LinesSkipped int      `json:"lines_skipped"`
	Partial      bool     `json:"partial,omitempty"`
	Gaps         []string `json:"gaps,omitempty"`
}

// ArchiveDedupe sizes each double-counting effect measured over the counted
// events (the same population as the total).
type ArchiveDedupe struct {
	Claude struct {
		StreamedLinesMerged     int   `json:"streamed_lines_merged"`
		StreamedOvercountTokens int64 `json:"streamed_lines_overcount_tokens"`
		CrossFileDuplicates     int   `json:"cross_file_duplicate_messages"`
		CrossFileOvercount      int64 `json:"cross_file_overcount_tokens"`
	} `json:"claude"`
	Codex struct {
		ForkedTranscripts       int   `json:"forked_transcripts"`
		InheritedBaselineTokens int64 `json:"inherited_baseline_tokens"`
		InheritedEventsSkipped  int   `json:"inherited_events_skipped"`
		CounterResets           int   `json:"counter_resets"`
		ZeroDeltaRepeatEvents   int   `json:"zero_delta_repeat_events"`
		RepeatOvercountTokens   int64 `json:"repeat_events_overcount_tokens"`
	} `json:"codex"`
	Gemini struct {
		SnapshotRepeatsMerged int   `json:"snapshot_repeats_merged"`
		SnapshotOvercount     int64 `json:"snapshot_overcount_tokens"`
		TotalFieldMismatches  int   `json:"total_field_mismatches"`
	} `json:"gemini"`
	UndatedExcluded int `json:"undated_events_excluded"`
}

// ArchiveCacheInfo says how the read was served.
type ArchiveCacheInfo struct {
	CacheOnly      bool  `json:"cache_only"`
	Cold           bool  `json:"cold"` // at least one transcript had to be parsed
	FilesTotal     int   `json:"files_total"`
	FilesParsed    int   `json:"files_parsed"`
	FilesFromCache int   `json:"files_from_cache"`
	FilesPending   int   `json:"files_pending"`
	FilesSkipped   int   `json:"files_before_window"`
	BytesParsed    int64 `json:"bytes_parsed"`
	ElapsedMS      int64 `json:"elapsed_ms"`
}

// ArchiveReport is the additive `all_agents` object.
type ArchiveReport struct {
	Schema int        `json:"schema"`
	Scope  string     `json:"scope,omitempty"`
	Period string     `json:"period,omitempty"`
	Since  *time.Time `json:"since,omitempty"`
	Window string     `json:"window"`
	Total  struct {
		ArchiveUsage
		Transcripts int `json:"transcripts"`
		Events      int `json:"events"`
	} `json:"total"`
	OtherProjects *ArchiveUsage `json:"other_projects,omitempty"`
	// EstCostUSD sums only agents that have a price table (Claude); CostNote
	// says which usage it does not cover. There is no blended all-agent dollar.
	EstCostUSD *float64            `json:"est_cost_usd"`
	CostNote   string              `json:"cost_note"`
	ByAgent    []ArchiveAgentRow   `json:"by_agent"`
	ByProject  []ArchiveProjectRow `json:"by_project,omitempty"`
	// Daily, ByModel and ByAccount are additive (2026-11-05): the same counted
	// population as Total, cut by calendar day (per agent), by provider/model
	// and by Profile. Model/account cuts add up to Total; Daily only includes
	// dated events. Notes discloses undated usage omitted from that chart.
	Daily        []ArchiveDay        `json:"daily"`
	DailyTZ      string              `json:"daily_tz"`
	ByModel      []ArchiveModelRow   `json:"by_model"`
	ByAccount    []ArchiveAccountRow `json:"by_account"`
	Unattributed ArchiveUnattributed `json:"unattributed"`
	// AttributedBy sizes each attribution rule over ALL attributed usage in the
	// window (every project, ignoring scope), so a reader can see how much
	// depends on the pruned-workbench naming rule.
	AttributedBy []ArchiveMethod   `json:"attributed_by"`
	Coverage     []ArchiveCoverage `json:"coverage"`
	Dedupe       ArchiveDedupe     `json:"dedupe"`
	Cache        ArchiveCacheInfo  `json:"cache"`
	Evidence     string            `json:"evidence"` // reported | partial | unknown
	Notes        []string          `json:"notes"`
}

type archRef struct {
	provider, profile, stream, path, gemRoot string
	size, modNS                              int64
	ino                                      uint64
	cov                                      int // index into coverage
}

type archLoaded struct {
	ref   archRef
	file  archFile
	state string // hit | parsed | pending | stale | unreadable
}

type aggRow struct {
	u        Usage
	events   int
	files    map[int]struct{}
	cost     float64
	last     int64
	fallback int64
}

func (a *aggRow) add(fi int, ev archEvent, u Usage) {
	a.u = a.u.add(u)
	if u.Total() > 0 {
		a.events++
	}
	if a.files == nil {
		a.files = map[int]struct{}{}
	}
	a.files[fi] = struct{}{}
	if ev.TS > a.last {
		a.last = ev.TS
	}
}

// BuildArchive reads the configured archives and returns the all_agents report.
func BuildArchive(opt ArchiveOptions) ArchiveReport {
	started := time.Now()
	rep := ArchiveReport{Schema: ArchiveSchema, Scope: opt.Scope, Period: opt.Period, Window: "event timestamp"}
	rep.Since = wiretime.Ptr(opt.Since)
	if opt.Since.IsZero() {
		rep.Window = "event timestamp (all time)"
	}
	res := newAttrResolver(opt.Projects)
	scope := ""
	if opt.Scope != "" {
		scope = res.normalize(opt.Scope)
		rep.Scope = scope
	}
	cacheDir := archiveCacheDir(opt.CacheDir)

	// 1. Inventory.
	var refs []archRef
	stores := map[string]string{}
	for _, root := range opt.Roots {
		cov := ArchiveCoverage{Provider: root.Provider, Profile: root.Profile, Evidence: "reported"}
		rep.Coverage = append(rep.Coverage, cov)
		ci := len(rep.Coverage) - 1
		if key := storeKey(root); key != "" {
			if first, dup := stores[key]; dup {
				rep.Coverage[ci].Gaps = append(rep.Coverage[ci].Gaps, "same store as profile "+first+": read once, not counted twice")
				continue
			}
			stores[key] = root.Profile
		}
		got, err := enumerateArchive(root, ci)
		c := &rep.Coverage[ci]
		switch {
		case errors.Is(err, fs.ErrNotExist):
			c.Evidence = "none_found"
			c.Gaps = append(c.Gaps, "no archive directory for this home")
		case err != nil:
			c.Evidence = "unknown"
			c.Partial = true
			c.Gaps = append(c.Gaps, "archive inventory incomplete: "+err.Error())
		}
		refs = append(refs, got...)
	}
	sort.Slice(refs, func(i, j int) bool {
		if refs[i].provider != refs[j].provider {
			return refs[i].provider < refs[j].provider
		}
		if refs[i].profile != refs[j].profile {
			return refs[i].profile < refs[j].profile
		}
		return refs[i].path < refs[j].path
	})
	for i := range refs {
		rep.Coverage[refs[i].cov].Files++
	}

	// 2. Load: cache hit, parse, or (cache-only) pending. A file last written
	// before the window cannot hold an in-window event, so it is not read; that
	// is a prune, not the windowing rule (events are windowed by their own time).
	loaded := make([]archLoaded, len(refs))
	par := opt.Parallel
	if par <= 0 {
		par = runtime.NumCPU()
		if par > 8 {
			par = 8
		}
	}
	// A cold scan parses gigabytes. Concurrent scans of one store (three cold
	// runs measured 37.5s against 16.7s for one) would each parse everything,
	// so serialize the load phase across processes on a lock in the cache
	// dir: a waiter then finds the sidecars written and takes cache hits.
	releaseScan := func() {}
	if !opt.CacheOnly && cacheDir != "" {
		lockPath := filepath.Join(cacheDir, "scan")
		// Create the lock file private first: the cache dir holds only 0600 files.
		if f, err := os.OpenFile(lockPath+".lck", os.O_CREATE|os.O_RDWR, 0o600); err == nil {
			_ = f.Close()
		}
		if release, err := store.Lock(lockPath); err == nil {
			releaseScan = release
		}
	}
	var g errgroup.Group
	g.SetLimit(par)
	for i := range refs {
		i := i
		ref := refs[i]
		loaded[i].ref = ref
		if !opt.Since.IsZero() && time.Unix(0, ref.modNS).Before(opt.Since) {
			loaded[i].state = "before"
			continue
		}
		g.Go(func() error {
			cached, fresh, found := loadArchiveSidecar(cacheDir, ref.path, ref.size, ref.modNS, ref.ino)
			switch {
			case found && fresh:
				loaded[i].file, loaded[i].state = cached, "hit"
			case opt.CacheOnly:
				if found {
					loaded[i].file, loaded[i].state = cached, "stale"
				} else {
					loaded[i].state = "pending"
				}
			default:
				f, err := parseArchiveFile(ref)
				if err != nil {
					loaded[i].state = "unreadable"
					return nil
				}
				f.Size, f.ModNS, f.Ino = ref.size, ref.modNS, ref.ino
				saveArchiveSidecar(cacheDir, f)
				loaded[i].file, loaded[i].state = f, "parsed"
			}
			return nil
		})
	}
	_ = g.Wait()
	releaseScan()

	rep.Cache = ArchiveCacheInfo{CacheOnly: opt.CacheOnly, FilesTotal: len(refs)}
	for _, l := range loaded {
		c := &rep.Coverage[l.ref.cov]
		switch l.state {
		case "before":
			c.FilesBeforeWin++
			rep.Cache.FilesSkipped++
		case "hit":
			c.FilesCached++
			rep.Cache.FilesFromCache++
		case "parsed":
			c.FilesRead++
			rep.Cache.FilesParsed++
			rep.Cache.BytesParsed += l.ref.size
		case "stale":
			c.FilesPending++
			c.Partial = true
			rep.Cache.FilesPending++
		case "pending":
			c.FilesPending++
			c.Partial = true
			rep.Cache.FilesPending++
		case "unreadable":
			c.FilesUnreadable++
			c.Partial = true
		}
		if l.file.OversizeLines > 0 {
			c.Partial = true
		}
		if l.file.Skipped > 0 {
			c.LinesSkipped += l.file.Skipped
			c.Partial = true
		}
	}
	for i := range rep.Coverage {
		if c := &rep.Coverage[i]; c.LinesSkipped > 0 {
			c.Gaps = append(c.Gaps, strconv.Itoa(c.LinesSkipped)+" usage-looking line(s) could not be parsed (possible format drift): the total may be low")
		}
	}
	rep.Cache.Cold = rep.Cache.FilesParsed > 0

	// 3. Cross-file identity (Claude): one message may appear in a resumed
	// session's replay or a copied transcript. Keep one occurrence, with the
	// field-wise max usage, and remember how much the extra copies would add.
	type keyInfo struct {
		file, ev int
		max      Usage
		occ      int
		occTotal int64
	}
	keys := map[uint64]*keyInfo{}
	for fi := range loaded {
		for ei, e := range loaded[fi].file.Events {
			if e.Key == 0 {
				continue
			}
			ki := keys[e.Key]
			if ki == nil {
				keys[e.Key] = &keyInfo{file: fi, ev: ei, max: e.Usage, occ: 1, occTotal: e.Usage.Total()}
				continue
			}
			ki.max = maxUsage(ki.max, e.Usage)
			ki.occ++
			ki.occTotal += e.Usage.Total()
		}
	}

	// 4. Aggregate.
	var undatedIncluded int
	var undatedTokens int64
	sinceMS := int64(0)
	if !opt.Since.IsZero() {
		sinceMS = opt.Since.UnixMilli()
	}
	byAgent := map[string]*aggRow{}
	agentKey := func(provider, profile, stream string) string { return provider + "\x00" + profile + "\x00" + stream }
	byProject := map[string]*aggRow{}
	var other Usage
	unattr := &aggRow{}
	unReason := map[string]int64{}
	unCwd := map[[2]string]int64{}
	byMethod := map[string]int64{}
	total := &aggRow{}
	loc := opt.Location
	if loc == nil {
		loc = time.Local
	}
	type dayAcc struct {
		tokens, cacheRead int64
		byAgent           map[string]*ArchiveDayAgent
	}
	byDay := map[string]*dayAcc{}
	byModel := map[string]*aggRow{}
	byAccount := map[string]*aggRow{}
	var claudeCost float64
	var claudeTokens, fallbackTokens int64
	fileCounted := map[int]bool{}
	gemDirs := newGeminiDirMap(opt.Projects)
	for fi := range loaded {
		l := &loaded[fi]
		f := &l.file
		for ei := range f.Events {
			ev := f.Events[ei]
			if ev.Key != 0 {
				ki := keys[ev.Key]
				if ki.file != fi || ki.ev != ei {
					continue
				}
				ev.Usage = ki.max
			}
			if sinceMS != 0 && ev.TS == 0 {
				rep.Dedupe.UndatedExcluded++
				continue
			}
			if sinceMS != 0 && ev.TS < sinceMS {
				continue
			}
			u := ev.Usage
			cwd := ""
			if int(ev.Cwd) < len(f.Cwds) {
				cwd = f.Cwds[ev.Cwd]
			}
			var ar attrResult
			if l.ref.provider == "gemini" {
				ar = gemDirs.resolve(res, l.ref.gemRoot, f.Origin)
			} else {
				ar = res.resolve(cwd)
				if ar.Project == "" && l.ref.provider == "claude" {
					if d := res.resolveTranscriptDir(f.Origin); d.Project != "" {
						ar = d
					}
				}
			}
			if ar.Project == "" {
				unattr.add(fi, ev, u)
				unReason[ar.Reason] += u.Total()
				unCwd[[2]string{cwd, ar.Reason}] += u.Total()
				continue
			}
			byMethod[ar.Method] += u.Total()
			if scope != "" && ar.Project != scope {
				other = other.add(u)
				continue
			}
			total.add(fi, ev, u)
			if ev.TS <= 0 {
				undatedIncluded++
				undatedTokens += u.Total()
			}
			ak := agentKey(l.ref.provider, l.ref.profile, l.ref.stream)
			row := byAgent[ak]
			if row == nil {
				row = &aggRow{}
				byAgent[ak] = row
			}
			row.add(fi, ev, u)
			if ev.TS > 0 {
				dk := time.UnixMilli(ev.TS).In(loc).Format("2006-01-02")
				d := byDay[dk]
				if d == nil {
					d = &dayAcc{byAgent: map[string]*ArchiveDayAgent{}}
					byDay[dk] = d
				}
				da := d.byAgent[l.ref.provider]
				if da == nil {
					da = &ArchiveDayAgent{Provider: l.ref.provider}
					d.byAgent[l.ref.provider] = da
				}
				da.Tokens += u.Total()
				da.CacheRead += u.CacheRead
				d.tokens += u.Total()
				d.cacheRead += u.CacheRead
			}
			{
				mdl := ""
				if int(ev.Model) < len(f.Models) {
					mdl = f.Models[ev.Model]
				}
				mk := l.ref.provider + "\x00" + mdl
				mr := byModel[mk]
				if mr == nil {
					mr = &aggRow{}
					byModel[mk] = mr
				}
				mr.add(fi, ev, u)
				ck := l.ref.provider + "\x00" + l.ref.profile
				ar2 := byAccount[ck]
				if ar2 == nil {
					ar2 = &aggRow{}
					byAccount[ck] = ar2
				}
				ar2.add(fi, ev, u)
				if l.ref.provider == "claude" {
					c := CostForModel(u, mdl)
					mr.cost += c
					ar2.cost += c
				}
			}
			pr := byProject[ar.Project]
			if pr == nil {
				pr = &aggRow{}
				byProject[ar.Project] = pr
			}
			pr.add(fi, ev, u)
			if l.ref.provider == "claude" {
				model := ""
				if int(ev.Model) < len(f.Models) {
					model = f.Models[ev.Model]
				}
				c := CostForModel(u, model)
				row.cost += c
				pr.cost += c
				claudeCost += c
				claudeTokens += u.Total()
				if ModelFamily(model) == "Other" {
					fallbackTokens += u.Total()
				}
			}
			fileCounted[fi] = true
			// Double-counting effects, over the counted population only.
			if ev.Lines > 1 || ev.RawTotal > u.Total() {
				extra := ev.RawTotal - u.Total()
				switch l.ref.provider {
				case "claude":
					rep.Dedupe.Claude.StreamedLinesMerged += int(ev.Lines) - 1
					if extra > 0 {
						rep.Dedupe.Claude.StreamedOvercountTokens += extra
					}
				case "gemini":
					rep.Dedupe.Gemini.SnapshotRepeatsMerged += int(ev.Lines) - 1
					if extra > 0 {
						rep.Dedupe.Gemini.SnapshotOvercount += extra
					}
				case "codex":
					if extra > 0 {
						rep.Dedupe.Codex.RepeatOvercountTokens += extra
					}
				}
			}
			if l.ref.provider == "codex" && u.Total() == 0 && ev.RawTotal > 0 {
				rep.Dedupe.Codex.ZeroDeltaRepeatEvents++
			}
			if ev.Key != 0 {
				if ki := keys[ev.Key]; ki.occ > 1 {
					rep.Dedupe.Claude.CrossFileDuplicates += ki.occ - 1
					if over := ki.occTotal - u.Total(); over > 0 {
						rep.Dedupe.Claude.CrossFileOvercount += over
					}
				}
			}
		}
	}
	for fi := range fileCounted {
		f := loaded[fi].file
		switch loaded[fi].ref.provider {
		case "codex":
			if f.CodexForked {
				rep.Dedupe.Codex.ForkedTranscripts++
			}
			rep.Dedupe.Codex.InheritedBaselineTokens += f.CodexBaseline
			rep.Dedupe.Codex.InheritedEventsSkipped += f.CodexInherited
			rep.Dedupe.Codex.CounterResets += f.CodexResets
		case "gemini":
			rep.Dedupe.Gemini.TotalFieldMismatches += f.GeminiTotalMiss
		}
	}

	// 5. Assemble.
	rep.Total.ArchiveUsage = newArchiveUsage(total.u)
	rep.Total.Transcripts = len(total.files)
	rep.Total.Events = total.events
	if scope != "" {
		o := newArchiveUsage(other)
		rep.OtherProjects = &o
	}
	for _, ak := range sortedAgentKeys(byAgent) {
		parts := strings.Split(ak, "\x00")
		a := byAgent[ak]
		row := ArchiveAgentRow{
			Provider: parts[0], Profile: parts[1], Stream: parts[2], Transcripts: len(a.files), Events: a.events,
			ArchiveUsage: newArchiveUsage(a.u), CostEvidence: "unknown",
			LastActivity: wiretime.Ptr(msTime(a.last)),
		}
		if parts[0] == "claude" {
			c := a.cost
			row.EstCostUSD, row.CostEvidence = &c, "estimated"
		}
		rep.ByAgent = append(rep.ByAgent, row)
	}
	rep.DailyTZ = loc.String()
	days := make([]string, 0, len(byDay))
	for dk := range byDay {
		days = append(days, dk)
	}
	sort.Strings(days)
	rep.Daily = []ArchiveDay{}
	for _, dk := range days {
		d := byDay[dk]
		row := ArchiveDay{Day: dk, Tokens: d.tokens, CacheRead: d.cacheRead, ByAgent: []ArchiveDayAgent{}}
		for _, a := range d.byAgent {
			row.ByAgent = append(row.ByAgent, *a)
		}
		sort.Slice(row.ByAgent, func(i, j int) bool { return row.ByAgent[i].Provider < row.ByAgent[j].Provider })
		rep.Daily = append(rep.Daily, row)
	}
	rep.ByModel = []ArchiveModelRow{}
	for k, m := range byModel {
		parts := strings.SplitN(k, "\x00", 2)
		row := ArchiveModelRow{
			Provider: parts[0], Model: parts[1], Events: m.events, ArchiveUsage: newArchiveUsage(m.u),
			CostEvidence: "unknown", LastActivity: wiretime.Ptr(msTime(m.last)),
		}
		if parts[0] == "claude" {
			c := m.cost
			row.EstCostUSD, row.CostEvidence = &c, "estimated"
		}
		rep.ByModel = append(rep.ByModel, row)
	}
	sort.Slice(rep.ByModel, func(i, j int) bool {
		a, b := rep.ByModel[i], rep.ByModel[j]
		if a.Tokens != b.Tokens {
			return a.Tokens > b.Tokens
		}
		if a.Provider != b.Provider {
			return a.Provider < b.Provider
		}
		return a.Model < b.Model
	})
	rep.ByAccount = []ArchiveAccountRow{}
	for k, a := range byAccount {
		parts := strings.SplitN(k, "\x00", 2)
		row := ArchiveAccountRow{
			Provider: parts[0], Profile: parts[1], Transcripts: len(a.files), Events: a.events,
			ArchiveUsage: newArchiveUsage(a.u), CostEvidence: "unknown", LastActivity: wiretime.Ptr(msTime(a.last)),
		}
		if parts[0] == "claude" {
			c := a.cost
			row.EstCostUSD, row.CostEvidence = &c, "estimated"
		}
		rep.ByAccount = append(rep.ByAccount, row)
	}
	sort.Slice(rep.ByAccount, func(i, j int) bool {
		a, b := rep.ByAccount[i], rep.ByAccount[j]
		if a.Tokens != b.Tokens {
			return a.Tokens > b.Tokens
		}
		if a.Provider != b.Provider {
			return a.Provider < b.Provider
		}
		return a.Profile < b.Profile
	})
	if opt.Scope == "" {
		for name, p := range byProject {
			rep.ByProject = append(rep.ByProject, ArchiveProjectRow{
				Project: name, Transcripts: len(p.files), ArchiveUsage: newArchiveUsage(p.u), ClaudeEstCostUSD: p.cost,
				Events: p.events, LastActivity: wiretime.Ptr(msTime(p.last)),
			})
		}
		sort.Slice(rep.ByProject, func(i, j int) bool {
			if rep.ByProject[i].Tokens != rep.ByProject[j].Tokens {
				return rep.ByProject[i].Tokens > rep.ByProject[j].Tokens
			}
			return rep.ByProject[i].Project < rep.ByProject[j].Project
		})
	}
	rep.Unattributed = ArchiveUnattributed{Transcripts: len(unattr.files), ArchiveUsage: newArchiveUsage(unattr.u)}
	for reason, n := range unReason {
		rep.Unattributed.ByReason = append(rep.Unattributed.ByReason, ArchiveReason{Reason: reason, Tokens: n})
	}
	sort.Slice(rep.Unattributed.ByReason, func(i, j int) bool {
		a, b := rep.Unattributed.ByReason[i], rep.Unattributed.ByReason[j]
		if a.Tokens != b.Tokens {
			return a.Tokens > b.Tokens
		}
		return a.Reason < b.Reason
	})
	for k, n := range unCwd {
		rep.Unattributed.TopCwds = append(rep.Unattributed.TopCwds, ArchiveCwd{Cwd: k[0], Reason: k[1], Tokens: n})
	}
	sort.Slice(rep.Unattributed.TopCwds, func(i, j int) bool {
		a, b := rep.Unattributed.TopCwds[i], rep.Unattributed.TopCwds[j]
		if a.Tokens != b.Tokens {
			return a.Tokens > b.Tokens
		}
		return a.Cwd < b.Cwd
	})
	if len(rep.Unattributed.TopCwds) > 10 {
		rep.Unattributed.TopCwds = rep.Unattributed.TopCwds[:10]
	}
	for m, n := range byMethod {
		rep.AttributedBy = append(rep.AttributedBy, ArchiveMethod{Method: m, Tokens: n})
	}
	sort.Slice(rep.AttributedBy, func(i, j int) bool { return rep.AttributedBy[i].Tokens > rep.AttributedBy[j].Tokens })
	if rep.AttributedBy == nil {
		rep.AttributedBy = []ArchiveMethod{}
	}
	if rep.ByAgent == nil {
		rep.ByAgent = []ArchiveAgentRow{}
	}
	if rep.Unattributed.ByReason == nil {
		rep.Unattributed.ByReason = []ArchiveReason{}
	}
	if rep.Unattributed.TopCwds == nil {
		rep.Unattributed.TopCwds = []ArchiveCwd{}
	}
	rep.Coverage = append(rep.Coverage, opt.InventoryGaps...)
	for _, nr := range opt.NotRead {
		reason := nr.Reason
		if reason == "" {
			reason = "no local token record commandem reads"
		}
		rep.Coverage = append(rep.Coverage, ArchiveCoverage{
			Provider: nr.Name, Evidence: "not_read", Partial: true,
			Gaps: []string{reason + ": its usage is not included, and is unknown rather than zero"},
		})
	}
	sort.SliceStable(rep.Coverage, func(i, j int) bool {
		a, b := rep.Coverage[i], rep.Coverage[j]
		if a.Provider != b.Provider {
			return a.Provider < b.Provider
		}
		return a.Profile < b.Profile
	})

	if claudeTokens > 0 || hasProvider(rep.ByAgent, "claude") {
		c := claudeCost
		rep.EstCostUSD = &c
	}
	rep.CostNote = "Dollar estimate covers Claude only (list price from the repository's price table). " +
		"Codex and Gemini have no sanctioned price table here, so their dollars are unknown, not zero; no blended total is given."
	if fallbackTokens > 0 {
		rep.CostNote += " Claude tokens on unrecognised model ids (priced as Sonnet): " + strconv.FormatInt(fallbackTokens, 10) + "."
	}

	rep.Evidence = "reported"
	anyRead := false
	for _, c := range rep.Coverage {
		if c.Evidence == "reported" || c.Evidence == "none_found" {
			anyRead = true
		}
		if c.Partial {
			rep.Evidence = "partial"
		}
	}
	if !anyRead && len(rep.Coverage) > 0 {
		rep.Evidence = "unknown"
	}
	rep.Notes = archiveNotes(opt, &rep)
	if undatedIncluded > 0 {
		word := "events"
		if undatedIncluded == 1 {
			word = "event"
		}
		rep.Notes = append(rep.Notes, fmt.Sprintf("Totals include %d undated %s (%d tokens), omitted from daily bars. Project, model and account totals still include this usage; no date is invented.", undatedIncluded, word, undatedTokens))
	}
	rep.Cache.ElapsedMS = time.Since(started).Milliseconds()
	return rep
}

func archiveNotes(opt ArchiveOptions, rep *ArchiveReport) []string {
	notes := []string{
		"Tokens = fresh input + cache writes + cache reads + output for every agent (Codex input includes its cached subset; Gemini output includes thoughts and tool tokens).",
		"Events are windowed by their own timestamp; Codex cumulative totals are converted to per-event deltas first, so a transcript that straddles the window start counts only its in-window part.",
		"Claude subagent transcripts are included (stream=subagent); the legacy total does not read them.",
		"Provider run rows in `providers` count queued runs only and are a subset of this archive usage; do not add them.",
		"unattributed is global (no project owns it) and is not part of any project total.",
		"Claude events whose cwd matches no project fall back to the transcript directory's project (method transcript_dir); a directory launched from /tmp or from an unregistered path stays unattributed.",
		"The legacy per-project and per-session figures now count each streamed Claude message once, like this analysis (until 2026-11-05 they summed every streamed line, about 1.5x to 1.7x too high); they still read only one transcript directory per Profile and no subagent transcripts, so they remain a subset of this total.",
	}
	if opt.CacheOnly {
		notes = append(notes, "cache_only: no transcript was read. Files with no fresh cache entry are listed as pending and contribute their stale cached value or nothing, so the totals are a lower bound until a refresh run completes.")
	}
	if rep.Cache.FilesSkipped > 0 {
		notes = append(notes, "Transcripts last written before the window start were not opened (they cannot hold in-window events).")
	}
	return notes
}

func hasProvider(rows []ArchiveAgentRow, p string) bool {
	for _, r := range rows {
		if r.Provider == p {
			return true
		}
	}
	return false
}

func sortedAgentKeys(m map[string]*aggRow) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if m[keys[i]].u.Total() != m[keys[j]].u.Total() {
			return m[keys[i]].u.Total() > m[keys[j]].u.Total()
		}
		return keys[i] < keys[j]
	})
	return keys
}

func msTime(ms int64) time.Time {
	if ms == 0 {
		return time.Time{}
	}
	return time.UnixMilli(ms).UTC()
}

// enumerateArchive lists a root's transcripts with their cache identity.
func enumerateArchive(root ArchiveRoot, cov int) ([]archRef, error) {
	var refs []archRef
	add := func(path, stream, gemRoot string, info os.FileInfo) {
		refs = append(refs, archRef{
			provider: root.Provider, profile: root.Profile, stream: stream, path: path, gemRoot: gemRoot,
			size: info.Size(), modNS: info.ModTime().UnixNano(), ino: fileInode(info), cov: cov,
		})
	}
	walk := func(dir string, want func(name string) bool, stream func(path string) string) error {
		if _, err := os.Stat(dir); err != nil {
			return err
		}
		var firstErr error
		_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				return nil
			}
			if d.IsDir() || !want(d.Name()) {
				return nil
			}
			info, ierr := d.Info()
			if ierr != nil {
				if firstErr == nil {
					firstErr = ierr
				}
				return nil
			}
			add(path, stream(path), "", info)
			return nil
		})
		return firstErr
	}
	jsonl := func(n string) bool { return strings.HasSuffix(n, ".jsonl") }
	main := func(string) string { return "main" }
	switch root.Provider {
	case "claude":
		return refs, walk(filepath.Join(root.Home, "projects"), jsonl, func(p string) string {
			if strings.Contains(filepath.ToSlash(p), "/subagents/") {
				return "subagent"
			}
			return "main"
		})
	case "codex":
		err := walk(filepath.Join(root.Home, "sessions"), jsonl, main)
		if errors.Is(err, fs.ErrNotExist) {
			return refs, err
		}
		if aerr := walk(filepath.Join(root.Home, "archived_sessions"), jsonl, main); aerr != nil && !errors.Is(aerr, fs.ErrNotExist) && err == nil {
			err = aerr
		}
		return refs, err
	case "local":
		// Home is <support>/localchat: <encoded dir>/<session>.jsonl.
		return refs, walk(root.Home, jsonl, main)
	case "gemini":
		gem := filepath.Join(root.Home, ".gemini")
		if _, err := os.Stat(filepath.Join(gem, "tmp")); err != nil {
			return nil, err
		}
		matches, _ := filepath.Glob(filepath.Join(gem, "tmp", "*", "chats", "session-*"))
		for _, m := range matches {
			if !strings.HasSuffix(m, ".json") && !strings.HasSuffix(m, ".jsonl") {
				continue
			}
			if info, err := os.Stat(m); err == nil && !info.IsDir() {
				add(m, "main", gem, info)
			}
		}
		return refs, nil
	}
	return nil, errors.New("no token reader for provider " + root.Provider)
}

func parseArchiveFile(ref archRef) (archFile, error) {
	var (
		f   archFile
		err error
	)
	switch ref.provider {
	case "claude":
		f, err = parseClaudeArchive(ref.path)
	case "codex":
		f, err = parseCodexArchive(ref.path)
	case "gemini":
		f, err = parseGeminiArchive(ref.path)
	case "local":
		f, err = parseLocalArchive(ref.path)
	default:
		err = errors.New("no parser for " + ref.provider)
	}
	return f, err
}

// geminiDirMap resolves a Gemini <tmp>/<name> directory to a project: first by
// its recorded .project_root, else by name == sha256(project working dir).
type geminiDirMap struct {
	hashes map[string]string // sha256(workingDir) -> working dir
	memo   map[string]attrResult
}

func newGeminiDirMap(projects []ArchiveProject) *geminiDirMap {
	m := &geminiDirMap{hashes: map[string]string{}, memo: map[string]attrResult{}}
	for _, p := range projects {
		if p.WorkingDir == "" {
			continue
		}
		sum := sha256.Sum256([]byte(filepath.Clean(p.WorkingDir)))
		m.hashes[hex.EncodeToString(sum[:])] = p.WorkingDir
	}
	return m
}

func (m *geminiDirMap) resolve(res *attrResolver, gemRoot, name string) attrResult {
	key := gemRoot + "\x00" + name
	if v, ok := m.memo[key]; ok {
		return v
	}
	out := attrResult{Reason: ReasonGeminiUnmapped}
	for _, base := range []string{"history", "tmp"} {
		if b, err := os.ReadFile(filepath.Join(gemRoot, base, name, ".project_root")); err == nil {
			if cwd := strings.TrimSpace(string(b)); cwd != "" {
				out = res.resolve(cwd)
				break
			}
		}
	}
	if out.Project == "" {
		if wd, ok := m.hashes[name]; ok {
			out = res.resolve(wd)
		}
	}
	if out.Project != "" {
		out.Method = MethodGeminiMapped
	}
	m.memo[key] = out
	return out
}

// storeKey identifies the directory a root reads, resolved through symlinks, so
// two profiles that point at one store are read (and counted) once. Empty when
// the store does not exist.
func storeKey(root ArchiveRoot) string {
	var dir string
	switch root.Provider {
	case "claude":
		dir = filepath.Join(root.Home, "projects")
	case "codex":
		dir = filepath.Join(root.Home, "sessions")
	case "gemini":
		dir = filepath.Join(root.Home, ".gemini", "tmp")
	case "local":
		dir = root.Home
	default:
		return ""
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return ""
	}
	return root.Provider + "\x00" + real
}
