// Package experiment ingests declared binary experiment results without running hooks.
package experiment

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"

	"github.com/BurntSushi/toml"
	"github.com/CommandemAI/commandem/internal/ctxeval"
)

type Declaration struct {
	Name                  string            `toml:"name" json:"name"`
	Metric                string            `toml:"metric" json:"metric"`
	Arms                  []string          `toml:"arms" json:"arms"`
	Results               []string          `toml:"results" json:"results"`
	Paired                bool              `toml:"paired" json:"paired,omitempty"`
	Hypothesis            string            `toml:"hypothesis" json:"hypothesis,omitempty"`
	Decision              string            `toml:"decision" json:"decision,omitempty"`
	Threshold             string            `toml:"threshold" json:"threshold,omitempty"`
	StoppingRule          string            `toml:"stopping_rule" json:"stopping_rule,omitempty"`
	Design                string            `toml:"design" json:"design,omitempty"`
	ProtocolHash          string            `toml:"protocol_hash" json:"protocol_hash,omitempty"`
	Scripts               []string          `toml:"scripts" json:"scripts,omitempty"`
	Controls              []string          `toml:"controls" json:"controls,omitempty"`
	Seed                  *int64            `toml:"seed" json:"seed,omitempty"`
	Subject               map[string]string `toml:"subject" json:"subject,omitempty"`
	Caps                  map[string]any    `toml:"caps" json:"caps,omitempty"`
	External              bool              `toml:"external" json:"external,omitempty"`
	Amendments            []string          `toml:"amendments" json:"amendments,omitempty"`
	UnitKind              string            `toml:"unit_kind" json:"unit_kind,omitempty"`
	Environment           []string          `toml:"environment" json:"environment,omitempty"`
	Datasheet             string            `toml:"datasheet" json:"datasheet,omitempty"`
	Regenerate            string            `toml:"regenerate" json:"regenerate,omitempty"`
	Artifacts             []string          `toml:"artifacts" json:"artifacts,omitempty"`
	ReproducibilityOptOut map[string]string `toml:"reproducibility_opt_out" json:"reproducibility_opt_out,omitempty"`

	// Optional lifecycle metadata; scientific fields above retain their meanings.
	LifecycleOnly  bool                 `toml:"lifecycle_only" json:"lifecycle_only,omitempty"`
	Status         string               `toml:"status" json:"status,omitempty"`
	StatusSource   string               `toml:"status_source" json:"status_source,omitempty"`
	MissionID      string               `toml:"mission_id" json:"mission_id,omitempty"`
	PreregPath     string               `toml:"prereg_path" json:"prereg_path,omitempty"`
	ResultsPaths   []string             `toml:"results_paths" json:"results_paths,omitempty"`
	DataPaths      []string             `toml:"data_paths" json:"data_paths,omitempty"`
	Models         []string             `toml:"models" json:"models,omitempty"`
	ModelSource    string               `toml:"model_source" json:"model_source,omitempty"`
	ModelEvidence  []string             `toml:"model_evidence" json:"model_evidence,omitempty"`
	BillingRoute   string               `toml:"billing_route" json:"billing_route,omitempty"`
	CapUSD         *float64             `toml:"cap_usd" json:"cap_usd,omitempty"`
	SpendUSD       *float64             `toml:"spend_usd" json:"spend_usd,omitempty"`
	SpendSource    string               `toml:"spend_source" json:"spend_source,omitempty"`
	SpendEvidence  []string             `toml:"spend_evidence" json:"spend_evidence,omitempty"`
	OwnerApproval  *OwnerApproval       `toml:"owner_approval" json:"owner_approval,omitempty"`
	Headline       string               `toml:"headline" json:"headline,omitempty"`
	Criteria       []LifecycleCriterion `toml:"criteria" json:"criteria,omitempty"`
	Evidence       []string             `toml:"evidence" json:"evidence,omitempty"`
	ExecutionPhase string               `toml:"execution_phase" json:"execution_phase,omitempty"`
}
type Row struct {
	RunID  string `json:"run_id"`
	Unit   string `json:"unit"`
	PairID string `json:"pair_id,omitempty"`
	Arm    string `json:"arm"`
	Model  string `json:"model"`
	Metric string `json:"metric"`
	Value  *int   `json:"value"`
	Status string `json:"status"`
}
type Source struct {
	Project string `json:"project,omitempty"`
	Path    string `json:"path"`
	SHA256  string `json:"sha256"`
	Rows    int    `json:"rows"`
}
type Group struct {
	Model    string    `json:"model"`
	Arm      string    `json:"arm"`
	Observed int       `json:"observed"`
	Positive int       `json:"positive"`
	Failed   int       `json:"infrastructure_failures"`
	Units    int       `json:"distinct_units"`
	Rate     *float64  `json:"rate,omitempty"`
	Wilson95 []float64 `json:"wilson95,omitempty"`
}
type Comparison struct {
	Model        string  `json:"model"`
	ArmA         string  `json:"arm_a"`
	ArmB         string  `json:"arm_b"`
	Pairs        int     `json:"pairs"`
	BothPositive int     `json:"both_positive"`
	AOnly        int     `json:"a_only"`
	BOnly        int     `json:"b_only"`
	Neither      int     `json:"neither"`
	Excluded     int     `json:"excluded_incomplete"`
	PValue       float64 `json:"mcnemar_exact_p"`
	Verdict      string  `json:"verdict"`
}
type Report struct {
	Name        string       `json:"name"`
	Metric      string       `json:"metric"`
	Projects    []string     `json:"projects,omitempty"`
	Sources     []Source     `json:"sources"`
	Groups      []Group      `json:"groups"`
	Comparisons []Comparison `json:"comparisons,omitempty"`
	Limitation  string       `json:"limitation"`
}

func Load(manifest, name string) (Report, error) {
	var config struct {
		Experiments []Declaration `toml:"experiment"`
	}
	if _, err := toml.DecodeFile(manifest, &config); err != nil {
		return Report{}, err
	}
	var found *Declaration
	for _, d := range config.Experiments {
		if d.Name == name {
			if found != nil {
				return Report{}, fmt.Errorf("duplicate experiment %q", name)
			}
			copy := d
			found = &copy
		}
	}
	if found == nil {
		return Report{}, fmt.Errorf("experiment %q not declared", name)
	}
	if found.LifecycleOnly {
		return Report{}, fmt.Errorf("experiment %q is lifecycle-only; use experiment --show", name)
	}
	return Ingest(filepath.Dir(manifest), *found)
}

func Ingest(root string, d Declaration) (Report, error) {
	report := Report{Name: d.Name, Metric: d.Metric, Sources: []Source{}, Groups: []Group{}, Limitation: "Descriptive binary rates only. Wilson intervals assume independent observations; repeated units violate that assumption. No powered verdict, pairing, or causal claim is inferred."}
	fail := func(s string) (Report, error) { return Report{}, fmt.Errorf("experiment %q: %s", d.Name, s) }
	if d.Name == "" || d.Metric == "" || len(d.Arms) < 2 || len(d.Results) == 0 {
		return fail("name, metric, at least two arms, and results files are required")
	}
	if d.Paired && len(d.Arms) != 2 {
		return fail("paired inference requires exactly two declared arms")
	}
	arms := map[string]bool{}
	for _, a := range d.Arms {
		if a == "" || arms[a] {
			return fail("empty or duplicate arm")
		}
		arms[a] = true
	}
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		return Report{}, err
	}
	type key struct{ Model, Arm string }
	groups := map[key]*Group{}
	units := map[key]map[string]bool{}
	seen := map[string]bool{}
	files := map[string]bool{}
	type pairCell struct {
		values  map[string]int
		present map[string]bool
	}
	pairs := map[string]map[string]*pairCell{} // model -> pair_id -> observations
	for _, relative := range d.Results {
		if filepath.IsAbs(relative) {
			return fail("results paths must be relative to the manifest")
		}
		path, err := filepath.EvalSymlinks(filepath.Join(root, relative))
		if err != nil {
			return Report{}, err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil || rel == ".." || (len(rel) > 3 && rel[:3] == "../") {
			return fail("results path escapes the project")
		}
		if files[path] {
			return fail("duplicate results file")
		}
		files[path] = true
		f, err := os.Open(path)
		if err != nil {
			return Report{}, err
		}
		info, err := f.Stat()
		if err != nil {
			f.Close()
			return Report{}, err
		}
		if !info.Mode().IsRegular() || info.Size() > 32*1024*1024 {
			f.Close()
			return fail("results must be regular files no larger than 32 MiB")
		}
		hash := sha256.New()
		sc := bufio.NewScanner(io.TeeReader(f, hash))
		sc.Buffer(make([]byte, 4096), 1024*1024)
		source := Source{Path: relative}
		for sc.Scan() {
			raw := sc.Bytes()
			source.Rows++
			var r Row
			if err := json.Unmarshal(raw, &r); err != nil {
				f.Close()
				return fail(fmt.Sprintf("%s:%d: invalid JSON", relative, source.Rows))
			}
			if r.RunID == "" || r.Unit == "" || r.Model == "" || !arms[r.Arm] || r.Metric != d.Metric {
				f.Close()
				return fail(fmt.Sprintf("%s:%d: missing identity or undeclared metric/arm", relative, source.Rows))
			}
			if d.Paired && r.PairID == "" {
				f.Close()
				return fail(fmt.Sprintf("%s:%d: paired experiment requires pair_id", relative, source.Rows))
			}
			identity, _ := json.Marshal([]string{r.Model, r.RunID, r.Unit, r.Arm})
			if seen[string(identity)] {
				f.Close()
				return fail("duplicate run/unit/model/arm; refusing to inflate sample size")
			}
			seen[string(identity)] = true
			k := key{r.Model, r.Arm}
			if groups[k] == nil {
				groups[k] = &Group{Model: r.Model, Arm: r.Arm}
				units[k] = map[string]bool{}
			}
			g := groups[k]
			switch r.Status {
			case "observed":
				if r.Value == nil || (*r.Value != 0 && *r.Value != 1) {
					f.Close()
					return fail("observed row requires binary value 0 or 1")
				}
				g.Observed++
				g.Positive += *r.Value
				units[k][r.Unit] = true
				if d.Paired {
					if pairs[r.Model] == nil {
						pairs[r.Model] = map[string]*pairCell{}
					}
					cell := pairs[r.Model][r.PairID]
					if cell == nil {
						cell = &pairCell{values: map[string]int{}, present: map[string]bool{}}
						pairs[r.Model][r.PairID] = cell
					}
					if cell.present[r.Arm] {
						f.Close()
						return fail("duplicate model/pair_id/arm; paired observations must be one-to-one")
					}
					cell.values[r.Arm], cell.present[r.Arm] = *r.Value, true
				}
			case "infrastructure_failure":
				if r.Value != nil {
					f.Close()
					return fail("infrastructure failure must not carry a value")
				}
				g.Failed++
			default:
				f.Close()
				return fail("status must be observed or infrastructure_failure")
			}
		}
		scanErr := sc.Err()
		f.Close()
		if scanErr != nil {
			return Report{}, scanErr
		}
		source.SHA256 = hex.EncodeToString(hash.Sum(nil))
		report.Sources = append(report.Sources, source)
	}
	for k, g := range groups {
		g.Units = len(units[k])
		if g.Observed > 0 {
			rate := float64(g.Positive) / float64(g.Observed)
			g.Rate = &rate
			if g.Units == g.Observed {
				lo, hi := ctxeval.Wilson(g.Positive, g.Observed)
				g.Wilson95 = []float64{lo, hi}
			}
		}
		report.Groups = append(report.Groups, *g)
	}
	sort.Slice(report.Groups, func(i, j int) bool {
		a, b := report.Groups[i], report.Groups[j]
		if a.Model != b.Model {
			return a.Model < b.Model
		}
		return a.Arm < b.Arm
	})
	if d.Paired {
		for model, modelPairs := range pairs {
			c := Comparison{Model: model, ArmA: d.Arms[0], ArmB: d.Arms[1]}
			for _, cell := range modelPairs {
				if !cell.present[c.ArmA] || !cell.present[c.ArmB] {
					c.Excluded++
					continue
				}
				c.Pairs++
				switch a, b := cell.values[c.ArmA], cell.values[c.ArmB]; {
				case a == 1 && b == 1:
					c.BothPositive++
				case a == 1:
					c.AOnly++
				case b == 1:
					c.BOnly++
				default:
					c.Neither++
				}
			}
			c.PValue = ctxeval.McNemarExact(c.AOnly, c.BOnly)
			switch {
			case c.Pairs == 0:
				c.Verdict = "NO-DATA"
			case c.Pairs < ctxeval.MinPairs:
				c.Verdict = "UNDERPOWERED"
			case c.PValue > ctxeval.Alpha || c.AOnly == c.BOnly:
				c.Verdict = "INERT"
			case c.AOnly > c.BOnly:
				c.Verdict = "ARM_A_HIGHER"
			default:
				c.Verdict = "ARM_B_HIGHER"
			}
			report.Comparisons = append(report.Comparisons, c)
		}
		sort.Slice(report.Comparisons, func(i, j int) bool { return report.Comparisons[i].Model < report.Comparisons[j].Model })
		report.Limitation = "Paired rows use declared pair_id values and exact two-sided McNemar inference. UNDERPOWERED means fewer than six complete pairs. Pair IDs do not prove that pairs are independent; the experiment designer remains responsible for assignment and exclusions."
	}
	return report, nil
}
