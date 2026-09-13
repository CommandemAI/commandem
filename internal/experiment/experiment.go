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
	Name    string   `toml:"name" json:"name"`
	Metric  string   `toml:"metric" json:"metric"`
	Arms    []string `toml:"arms" json:"arms"`
	Results []string `toml:"results" json:"results"`
}
type Row struct {
	RunID  string `json:"run_id"`
	Unit   string `json:"unit"`
	Arm    string `json:"arm"`
	Model  string `json:"model"`
	Metric string `json:"metric"`
	Value  *int   `json:"value"`
	Status string `json:"status"`
}
type Source struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Rows   int    `json:"rows"`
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
type Report struct {
	Name       string   `json:"name"`
	Metric     string   `json:"metric"`
	Sources    []Source `json:"sources"`
	Groups     []Group  `json:"groups"`
	Limitation string   `json:"limitation"`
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
	return Ingest(filepath.Dir(manifest), *found)
}

func Ingest(root string, d Declaration) (Report, error) {
	report := Report{Name: d.Name, Metric: d.Metric, Sources: []Source{}, Groups: []Group{}, Limitation: "Descriptive binary rates only. Wilson intervals assume independent observations; repeated units violate that assumption. No powered verdict, pairing, or causal claim is inferred."}
	fail := func(s string) (Report, error) { return Report{}, fmt.Errorf("experiment %q: %s", d.Name, s) }
	if d.Name == "" || d.Metric == "" || len(d.Arms) < 2 || len(d.Results) == 0 {
		return fail("name, metric, at least two arms, and results files are required")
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
	return report, nil
}
