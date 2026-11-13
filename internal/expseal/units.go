package expseal

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type planCell struct {
	ID, Arm, Kind, Repo, BaseCommit, Model string
}

type planDoc struct {
	Model   string
	Ceiling any
}

// loadPlan reads plan.json for the denominator. A missing or unparseable
// plan means the denominator comes from the directory and is recorded as the
// weaker source.
func (p *plan) loadPlan() {
	p.planSrc = "directory"
	b, err := os.ReadFile(filepath.Join(p.root, "plan.json"))
	if err != nil {
		return
	}
	var raw struct {
		Model   any   `json:"model"`
		Ceiling any   `json:"study_ceiling_usd"`
		Cells   []any `json:"cells"`
	}
	if json.Unmarshal(b, &raw) != nil {
		p.notes = append(p.notes, "plan.json is not parseable: denominator taken from the directory (weaker)")
		return
	}
	doc := &planDoc{Ceiling: raw.Ceiling}
	if s, ok := raw.Model.(string); ok {
		doc.Model = s
	}
	var cells []planCell
	for _, c := range raw.Cells {
		switch v := c.(type) {
		case string:
			cells = append(cells, planCell{ID: v})
		case map[string]any:
			cell := planCell{ID: str(v["id"]), Arm: str(v["arm"]), Kind: str(v["kind"]), Repo: str(v["repo"]), BaseCommit: str(v["base_commit"]), Model: str(v["model"])}
			if cell.ID != "" {
				cells = append(cells, cell)
			}
		}
	}
	if len(cells) == 0 {
		return
	}
	p.planDoc, p.planCells, p.planSrc = doc, cells, "plan"
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

var infraRE = regexp.MustCompile(`^result\.infra-(\d+)\.json$`)
var infraNameRE = regexp.MustCompile(`\.infra-(\d+)(\.|$)`)

var nonUnitTop = map[string]bool{"commandem-home": true, "labels": true, "scores": true, "reds": true, "proofs": true, "source": true}

func (p *plan) buildUnits() {
	cellByID := map[string]planCell{}
	for _, c := range p.planCells {
		cellByID[c.ID] = c
	}
	byDir := map[string][]fileEnt{}
	var allSessions []string
	for _, f := range p.kept {
		if f.Checkout {
			continue
		}
		d := path.Dir(f.Rel)
		byDir[d] = append(byDir[d], f)
		if b := path.Base(f.Rel); strings.HasPrefix(b, "session") && strings.HasSuffix(b, ".jsonl") {
			allSessions = append(allSessions, f.Rel)
		}
	}
	var rels []string
	for _, f := range p.kept {
		if !f.Checkout {
			rels = append(rels, f.Rel)
		}
	}
	accepted := unitDirsFromRels(rels)
	found := map[string]bool{}
	var rows []UnitRow
	for _, u := range accepted {
		found[u] = true
		rows = append(rows, p.unitRows(u, byDir[u], allSessions, cellByID)...)
	}
	for _, c := range p.planCells {
		if found[c.ID] {
			continue
		}
		rows = append(rows, UnitRow{
			Schema: SchemaVersion, Study: p.id, Unit: c.ID, Final: true, Planned: true,
			Arm: orUnknown(c.Arm), Control: strings.Contains(c.Kind, "control"), State: "not_started",
			Outcome: Outcome{Status: "not_started"}, ModelDeclared: p.declaredModel(c), ModelResolved: "unknown",
			CostUSD: "unknown", Started: "unknown", Ended: "unknown", TimeSource: "none",
			Evidence: []Evidence{}, Transcript: TranscriptState{State: "missing", LookedIn: []string{"study tree"}},
		})
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].Unit != rows[j].Unit {
			return rows[i].Unit < rows[j].Unit
		}
		return rows[i].Attempt < rows[j].Attempt
	})
	p.units = rows
	p.census = census(rows, p.planSrc)
}

func orUnknown(s string) string {
	if s == "" {
		return "unknown"
	}
	return s
}

func (p *plan) declaredModel(c planCell) string {
	if c.Model != "" {
		return c.Model
	}
	if p.planDoc != nil && p.planDoc.Model != "" {
		return p.planDoc.Model
	}
	return "unknown"
}

func (p *plan) unitRows(u string, files []fileEnt, sessions []string, cells map[string]planCell) []UnitRow {
	cell, planned := cells[u]
	byName := map[string]fileEnt{}
	for _, f := range files {
		byName[path.Base(f.Rel)] = f
	}
	type infra struct {
		n    int
		name string
	}
	var infras []infra
	for name := range byName {
		if m := infraRE.FindStringSubmatch(name); m != nil {
			n, _ := strconv.Atoi(m[1])
			infras = append(infras, infra{n, name})
		}
	}
	sort.Slice(infras, func(i, j int) bool { return infras[i].n < infras[j].n })

	evidenceFor := func(match func(name string) bool) []Evidence {
		ev := []Evidence{}
		names := make([]string, 0)
		for n := range byName {
			if match(n) {
				names = append(names, n)
			}
		}
		sort.Strings(names)
		for _, n := range names {
			ev = append(ev, Evidence{Path: "kept/" + byName[n].Rel})
		}
		return ev
	}
	hasSession := func(ev []Evidence, deep bool) bool {
		for _, e := range ev {
			if b := path.Base(e.Path); strings.HasPrefix(b, "session") && strings.HasSuffix(b, ".jsonl") {
				return true
			}
		}
		if deep {
			for _, s := range sessions {
				if strings.HasPrefix(s, u+"/") {
					return true
				}
			}
		}
		return false
	}
	base := func() UnitRow {
		return UnitRow{
			Schema: SchemaVersion, Study: p.id, Unit: u, Planned: planned,
			Arm: orUnknown(cell.Arm), Control: strings.Contains(cell.Kind, "control"),
			ModelDeclared: p.declaredModel(cell), ModelResolved: "unknown", CostUSD: "unknown",
			Started: "unknown", Ended: "unknown", TimeSource: "file mtime",
		}
	}
	apply := func(row *UnitRow, resultName string) {
		f, ok := byName[resultName]
		if !ok {
			return
		}
		row.Ended = f.ModTime.UTC().Format("2006-01-02T15:04:05Z")
		b, err := os.ReadFile(filepath.Join(p.root, filepath.FromSlash(f.Rel)))
		var m map[string]any
		if err != nil || len(b) > 32<<20 || json.Unmarshal(b, &m) != nil {
			row.State, row.Outcome = "unrecognized", Outcome{Status: "unparseable"}
			return
		}
		if v, ok := m["claimed"]; ok {
			row.Outcome.Claimed = v
		}
		if v, ok := m["error"]; ok {
			row.Outcome.Error = v
		}
		if v, ok := m["cost_usd"].(float64); ok {
			row.CostUSD = v
		}
		if a := str(m["arm"]); a != "" && row.Arm == "unknown" {
			row.Arm = a
		}
		st := str(m["status"])
		row.Outcome.Status = st
		switch st {
		case "observed", "failed", "infrastructure_failure", "aborted", "no_result", "not_started", "excluded":
			row.State = st
		default:
			row.State = "unrecognized"
		}
	}
	var rows []UnitRow
	for i, in := range infras {
		row := base()
		row.Attempt = i
		row.State = "infrastructure_failure"
		row.Outcome = Outcome{Status: "infrastructure_failure"}
		n := in.n
		row.Evidence = evidenceFor(func(name string) bool {
			m := infraNameRE.FindStringSubmatch(name)
			if m == nil {
				return false
			}
			k, _ := strconv.Atoi(m[1])
			return k == n
		})
		apply(&row, in.name)
		if row.State == "unrecognized" || row.State == "observed" {
			// a failed-attempt file is an infrastructure failure by name unless it says otherwise
			if row.State == "observed" {
				row.State = "infrastructure_failure"
			}
		}
		row.Transcript = transcript(hasSession(row.Evidence, false))
		if c := p.checkoutFor(u, "repo.infra-"+strconv.Itoa(n)); c != "" {
			row.Checkout = c
		}
		rows = append(rows, row)
	}
	final := base()
	final.Attempt = len(infras)
	final.Final = true
	final.Evidence = evidenceFor(func(name string) bool { return !infraNameRE.MatchString(name) })
	_, hasResult := byName["result.json"]
	_, hasStarted := byName["started.json"]
	switch {
	case hasResult:
		apply(&final, "result.json")
	case hasStarted:
		final.State, final.Outcome = "no_result", Outcome{Status: "no_result"}
	case len(infras) > 0:
		// no final result and no start marker: the last failed attempt is the final one
		last := rows[len(rows)-1]
		rows = rows[:len(rows)-1]
		last.Final = true
		rows = append(rows, last)
		return rows
	default:
		final.State, final.Outcome = "no_result", Outcome{Status: "no_result"}
	}
	if f, ok := byName["started.json"]; ok {
		final.Started = f.ModTime.UTC().Format("2006-01-02T15:04:05Z")
	}
	final.Transcript = transcript(hasSession(final.Evidence, true))
	if c := p.checkoutFor(u, "repo"); c != "" {
		final.Checkout = c
	}
	return append(rows, final)
}

func (p *plan) checkoutFor(unit, name string) string {
	want := unit + "/" + name
	for _, c := range p.checks {
		if c.Rel == want {
			return c.Rel
		}
	}
	return ""
}

func transcript(present bool) TranscriptState {
	if present {
		return TranscriptState{State: "present"}
	}
	return TranscriptState{State: "missing", LookedIn: []string{"study tree"}}
}

func census(rows []UnitRow, src string) Census {
	c := Census{DenominatorSource: src, ByState: map[string]int{}}
	planned := map[string]bool{}
	for _, r := range rows {
		c.Attempts++
		c.ByState[r.State]++
		if r.Planned {
			planned[r.Unit] = true
		}
		if r.Transcript.State == "present" {
			c.TranscriptsPresent++
		} else {
			c.TranscriptsMissing++
		}
	}
	if src == "directory" {
		for _, r := range rows {
			planned[r.Unit] = true
		}
	}
	c.Planned = len(planned)
	if len(rows) == 0 {
		c.DenominatorSource = "none"
	}
	return c
}

// plannedIDsSHA hashes the sorted distinct unit ids a seal counts as
// planned. With a plan that is the plan's ids; without one, every unit id
// found on disk.
func plannedIDsSHA(rows []UnitRow, src string) string {
	set := map[string]bool{}
	for _, r := range rows {
		if r.Planned || src == "directory" {
			set[r.Unit] = true
		}
	}
	ids := make([]string, 0, len(set))
	for id := range set {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	sum := sha256.Sum256([]byte(strings.Join(ids, "\n")))
	return hex.EncodeToString(sum[:])
}

// unitDirsFromRels finds unit directories: a directory at most two levels
// deep, outside the known non-unit trees, that directly holds a request,
// result, started, response or sample file. Directories nested under an
// accepted unit are not units. Seal and verify share this rule.
func unitDirsFromRels(rels []string) []string {
	set := map[string]bool{}
	for _, rel := range rels {
		d := path.Dir(rel)
		if d == "." || nonUnitTop[strings.Split(d, "/")[0]] || strings.Count(d, "/") > 1 {
			continue
		}
		if b := path.Base(rel); isUnitEvidenceKind(b) || b == "sample.json" {
			set[d] = true
		}
	}
	dirs := make([]string, 0, len(set))
	for d := range set {
		dirs = append(dirs, d)
	}
	sort.Strings(dirs)
	var accepted []string
	for _, d := range dirs {
		nested := false
		for _, a := range accepted {
			if strings.HasPrefix(d, a+"/") {
				nested = true
			}
		}
		if !nested {
			accepted = append(accepted, d)
		}
	}
	return accepted
}
