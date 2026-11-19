package harnesstest

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
)

// ScenarioReport is one scenario's outcome on one arm.
type ScenarioReport struct {
	ID       string   `json:"id"`
	Family   string   `json:"family"`
	Property string   `json:"property"`
	Harness  string   `json:"harness"` // pass | fail | not_exercised | infra
	Checks   []Result `json:"checks"`
	// Held reports, per check with a prediction, whether main behaved as the
	// preregistration said. Empty for DEF checks.
	Elapsed string `json:"elapsed"`
}

// Tally counts harness verdicts. NOT-EXERCISED and INFRA are never PASS.
type Tally struct {
	Pass         int `json:"pass"`
	Fail         int `json:"fail"`
	NotExercised int `json:"not_exercised"`
	Infra        int `json:"infra"`
}

// Score is the model's task score, kept apart from harness verdicts.
type Score struct {
	Passed int `json:"passed"`
	Total  int `json:"total"`
}

// FakeReport is the control arm's result.
type FakeReport struct {
	Arm       string           `json:"arm"`
	Commit    string           `json:"commandem_commit,omitempty"`
	Scenarios []ScenarioReport `json:"scenarios"`
	Harness   Tally            `json:"harness"`
	// Predictions: how many pass/RED predictions held on this binary.
	PredictionsHeld   int      `json:"predictions_held"`
	PredictionsMissed []string `json:"predictions_missed,omitempty"`
	RedChecks         []string `json:"red_checks"`
}

// Worst folds check results into one scenario verdict.
func Worst(rs []Result) string {
	has := map[string]bool{}
	for _, r := range rs {
		has[r.Verdict] = true
	}
	switch {
	case has[Fail]:
		return Fail
	case has[Infra]:
		return Infra
	case has[NotExercised]:
		return NotExercised
	}
	return Pass
}

func (t *Tally) add(v string) {
	switch v {
	case Pass:
		t.Pass++
	case Fail:
		t.Fail++
	case NotExercised:
		t.NotExercised++
	default:
		t.Infra++
	}
}

// Held reports whether a result matches its prediction (DEF is not asserted).
func Held(r Result) (held, asserted bool) {
	switch r.Pred {
	case "RED":
		return r.Verdict == Fail, true
	case "DEF":
		return false, false
	}
	return r.Verdict == Pass, true
}

// RunFake runs the selected scenarios on the control arm once.
func RunFake(bin string, sel []*Scenario, seed int64, wall time.Duration, log func(string)) *FakeReport {
	rep := &FakeReport{Arm: "fake"}
	for _, sc := range sel {
		tr := RunScenario(sc, Config{Bin: bin, Seed: seed, Wall: wall})
		res := Evaluate(tr)
		sr := ScenarioReport{ID: sc.ID, Family: sc.Family, Property: sc.Property, Checks: res, Harness: Worst(res), Elapsed: tr.Elapsed.Round(time.Millisecond).String()}
		rep.Scenarios = append(rep.Scenarios, sr)
		rep.Harness.add(sr.Harness)
		for _, r := range res {
			if r.Verdict == Fail || r.Verdict == Infra {
				rep.RedChecks = append(rep.RedChecks, r.ID)
			}
			if held, asserted := Held(r); asserted {
				if held {
					rep.PredictionsHeld++
				} else {
					rep.PredictionsMissed = append(rep.PredictionsMissed, fmt.Sprintf("%s predicted %s, got %s", r.ID, r.Pred, r.Verdict))
				}
			}
		}
		if log != nil {
			log(fmt.Sprintf("%-3s %-5s %s", sc.ID, sr.Harness, sc.Property))
		}
	}
	sort.Strings(rep.RedChecks)
	return rep
}

// Normalise reduces a trace to the fields that must not change between two
// passes (C3): event kinds, tool names, error flags and failure kinds, with
// timestamps, ids and temp paths removed.
func Normalise(t *Trace) string {
	var b strings.Builder
	for _, e := range t.Events {
		txt := e.S("text")
		txt = strings.ReplaceAll(txt, t.Env.Root, "<ROOT>")
		txt = strings.ReplaceAll(txt, t.Env.Tmp, "<TMP>")
		switch e.Kind() {
		case "hello", "ready", "session":
			fmt.Fprintf(&b, "%s\n", e.Kind())
		case "tool_result":
			fmt.Fprintf(&b, "tool_result|%s|%v|%s|%s\n", e.S("tool_id"), e.B("tool_error"), e.S("failure_kind"), txt)
		case "confirm":
			fmt.Fprintf(&b, "confirm|%s\n", e.S("tool"))
		case "error":
			fmt.Fprintf(&b, "error|%s\n", strings.ReplaceAll(e.S("message"), t.Env.Tmp, "<TMP>"))
		default:
			fmt.Fprintf(&b, "%s|%s|%s\n", e.Kind(), e.S("tool"), txt)
		}
	}
	return b.String()
}

// ---- cache record (model_stress.json) -------------------------------------

// CacheSchema is the model_stress.json schema version.
const CacheSchema = 1

// CacheRecord is one `server|model|digest` entry. harness and model_score are
// separate objects on purpose: there is never a combined score.
type CacheRecord struct {
	Server        string          `json:"server"`
	Model         string          `json:"model"`
	Digest        string          `json:"digest"`
	Commit        string          `json:"commandem_commit"`
	OllamaVersion string          `json:"ollama_version"`
	When          string          `json:"when"`
	N             int             `json:"n"`
	Seed          int64           `json:"seed"`
	Harness       Tally           `json:"harness"`
	ModelScore    Score           `json:"model_score"`
	Scenarios     []CacheScenario `json:"scenarios"`
	StudyRoot     string          `json:"study_root"`
}

// CacheScenario is one scenario row of a cache record.
type CacheScenario struct {
	ID      string       `json:"id"`
	Harness string       `json:"harness"`
	Model   string       `json:"model"`
	Checks  []CacheCheck `json:"checks"`
}

// CacheCheck is one check row.
type CacheCheck struct {
	ID       string `json:"id"`
	Verdict  string `json:"verdict"`
	Evidence string `json:"evidence"`
}

type cacheFile struct {
	SchemaVersion int                    `json:"schema_version"`
	Records       map[string]CacheRecord `json:"records"`
}

// CacheKey is server|model|digest.
func CacheKey(server, model, digest string) string { return server + "|" + model + "|" + digest }

// SaveCache merges one record into path (store.WriteAtomic, 0600). A file
// stamped with a newer schema is refused; a corrupt file is quarantined to
// <name>.corrupt and read as empty, never overwritten in place.
func SaveCache(path string, rec CacheRecord) error {
	cf := cacheFile{SchemaVersion: CacheSchema, Records: map[string]CacheRecord{}}
	if raw, err := os.ReadFile(path); err == nil {
		var cur cacheFile
		if json.Unmarshal(raw, &cur) != nil {
			if err := os.Rename(path, path+".corrupt"); err != nil {
				return fmt.Errorf("quarantine corrupt %s: %w", filepath.Base(path), err)
			}
		} else {
			if cur.SchemaVersion > CacheSchema {
				return fmt.Errorf("%s has schema %d, newer than the %d this build writes; refusing to rewrite it", filepath.Base(path), cur.SchemaVersion, CacheSchema)
			}
			if cur.Records != nil {
				cf.Records = cur.Records
			}
		}
	}
	cf.Records[CacheKey(rec.Server, rec.Model, rec.Digest)] = rec
	out, err := json.MarshalIndent(cf, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteAtomic(path, append(out, '\n'), 0o600)
}

// LoadCache reads the cache (empty when absent).
func LoadCache(path string) (map[string]CacheRecord, error) {
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return map[string]CacheRecord{}, nil
	}
	if err != nil {
		return nil, err
	}
	var cf cacheFile
	if err := json.Unmarshal(raw, &cf); err != nil {
		return nil, err
	}
	return cf.Records, nil
}
