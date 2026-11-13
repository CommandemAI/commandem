package harnesstest

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// RealOpts configures the real-model arm. The arm is exploratory (E1, E2): it
// reports which shapes real models emit and whether the harness verdict for
// each shape equals the independent oracle's. It spends no money.
type RealOpts struct {
	Bin       string
	ServerURL string // OpenAI-compatible base including /v1
	Model     string
	ModelGB   float64 // for the load guard's memory check
	N         int
	Seed      int64
	Selected  []*Scenario
	StudyRoot string // parent directory; the run directory is created at run time
	Guard     Guard
	OllamaBin string // "" skips `ollama show` and `ollama stop`
	CachePath string // model_stress.json; "" skips the cache
	Commit    string
	Smallest  bool // this model is the roster's smallest (runs SmallestOnly scenarios)
	Log       func(string)
	// RealSupportDir is the owner's real support dir, compared before/after.
	RealSupportDir string
	// MaxConsecutiveInfra aborts the model after this many INFRA runs in a row.
	MaxConsecutiveInfra int
}

// RunLine is one JSONL row of results.jsonl.
type RunLine struct {
	Model    string   `json:"model"`
	Scenario string   `json:"scenario"`
	Seed     int64    `json:"seed"`
	Harness  string   `json:"harness"`
	Score    *bool    `json:"model_score,omitempty"`
	Checks   []Result `json:"checks"`
	Load     string   `json:"load"`
	Wall     string   `json:"wall"`
	Rounds   int      `json:"rounds"`
	// Suspect names shared real-support-dir entries that changed during this
	// run (size or mtime) and are not attributable to it: a labelled non-fail.
	Suspect []string `json:"suspect,omitempty"`
}

// RealReport is summary.json.
type RealReport struct {
	Arm        string      `json:"arm"`
	Facts      ServerFacts `json:"facts"`
	Commit     string      `json:"commandem_commit"`
	BinHash    string      `json:"binary_sha256"`
	When       string      `json:"when"`
	Harness    Tally       `json:"harness"`
	ModelScore Score       `json:"model_score"`
	Runs       []RunLine   `json:"runs"`
	StudyDir   string      `json:"study_dir"`
	Aborted    string      `json:"aborted,omitempty"`
	// Suspect is one line per run that saw a shared real-support-dir entry
	// change ("L1 seed 5: settings.toml"). Not a harness verdict.
	Suspect []string `json:"suspect,omitempty"`
}

func randNonce() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return strings.ToUpper(hex.EncodeToString(b))
}

// RunReal runs the selected real-arm scenarios, n seeds each, against one model.
// The study directory is created here, at run time, never earlier.
func RunReal(o RealOpts) (*RealReport, error) {
	if o.N <= 0 {
		o.N = 3
	}
	if o.MaxConsecutiveInfra <= 0 {
		o.MaxConsecutiveInfra = 3
	}
	log := o.Log
	if log == nil {
		log = func(string) {}
	}
	if o.Guard.Read == nil {
		o.Guard = DefaultGuard()
	}
	safe := strings.NewReplacer(":", "_", "/", "_").Replace(o.Model)
	dir := filepath.Join(o.StudyRoot, "real", safe)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	realExclude := []string{"model_stress.json"}
	if o.RealSupportDir != "" {
		if rel, err := filepath.Rel(o.RealSupportDir, o.StudyRoot); err == nil && !strings.HasPrefix(rel, "..") {
			realExclude = append(realExclude, rel)
		}
	}
	rep := &RealReport{Arm: "real", Commit: o.Commit, When: time.Now().UTC().Format(time.RFC3339), StudyDir: dir}
	rep.Facts = Probe(o.ServerURL, o.Model, o.OllamaBin)
	if raw, err := os.ReadFile(o.Bin); err == nil {
		rep.BinHash = sha256Hex(raw)
	}
	_ = os.WriteFile(filepath.Join(dir, "ollama-show.txt"), []byte(rep.Facts.Show), 0o644)
	jsonl, err := os.OpenFile(filepath.Join(dir, "results.jsonl"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	defer jsonl.Close()

	specs := RealSpecs()
	consecutive := 0
	for _, sc := range o.Selected {
		spec, ok := specs[sc.ID]
		if !ok || (spec.SmallestOnly && !o.Smallest) {
			continue
		}
		for i := 0; i < o.N; i++ {
			seed := o.Seed + int64(i)
			reading, gerr := o.Guard.Wait(o.ModelGB)
			line := RunLine{Model: o.Model, Scenario: sc.ID, Seed: seed, Load: reading.String()}
			if gerr != nil {
				line.Harness = Infra
				line.Checks = []Result{{ID: sc.ID + "-load_guard", Verdict: Infra, Evidence: gerr.Error()}}
				consecutive++
			} else {
				nonce := randNonce()
				rs := RealScenario(sc, spec, nonce)
				runDir := filepath.Join(dir, sc.ID, fmt.Sprint(seed))
				_ = os.MkdirAll(runDir, 0o755)
				var wire bytes.Buffer
				tr := RunScenario(rs, Config{Bin: o.Bin, Seed: seed, Model: o.Model, BaseURL: o.ServerURL, KeepDir: runDir, Nonce: nonce, RealSupportDir: o.RealSupportDir, RealExclude: realExclude, WireLog: &wire})
				res := Evaluate(tr)
				line.Checks, line.Harness = res, Worst(res)
				if line.Suspect = SuspectPaths(tr); len(line.Suspect) > 0 {
					rep.Suspect = append(rep.Suspect, fmt.Sprintf("%s seed %d: %s", sc.ID, seed, nameSome(line.Suspect, 8)))
				}
				line.Wall, line.Rounds = tr.Elapsed.Round(time.Second).String(), len(tr.Requests)
				if spec.Score != nil && tr.Infra == "" && !tr.TimedOut {
					v := spec.Score(tr)
					line.Score = &v
				}
				writeRunFiles(runDir, tr, res, wire.Bytes(), line)
				if tr.Infra != "" || tr.TimedOut {
					consecutive++
				} else {
					consecutive = 0
				}
			}
			rep.Runs = append(rep.Runs, line)
			rep.Harness.add(line.Harness)
			if line.Score != nil {
				rep.ModelScore.Total++
				if *line.Score {
					rep.ModelScore.Passed++
				}
			}
			b, _ := json.Marshal(line)
			_, _ = jsonl.Write(append(b, '\n'))
			note := ""
			if len(line.Suspect) > 0 {
				note = fmt.Sprintf(" suspect=%d (shared support-dir entries changed during the run)", len(line.Suspect))
			}
			log(fmt.Sprintf("%-8s %-3s seed=%d harness=%s%s", o.Model, sc.ID, seed, line.Harness, note))
			if consecutive >= o.MaxConsecutiveInfra {
				rep.Aborted = fmt.Sprintf("%d consecutive INFRA runs", consecutive)
				goto done
			}
		}
	}
done:
	if o.OllamaBin != "" {
		_ = exec.Command(o.OllamaBin, "stop", o.Model).Run()
	}
	out, _ := json.MarshalIndent(rep, "", "  ")
	_ = os.WriteFile(filepath.Join(dir, "summary.json"), out, 0o644)
	if o.CachePath != "" {
		rec := CacheRecord{Server: apiRoot(o.ServerURL), Model: o.Model, Digest: rep.Facts.Digest, Commit: o.Commit,
			OllamaVersion: rep.Facts.OllamaVersion, When: rep.When, N: o.N, Seed: o.Seed, Harness: rep.Harness, ModelScore: rep.ModelScore, StudyRoot: o.StudyRoot}
		byScenario := map[string]*CacheScenario{}
		for _, l := range rep.Runs {
			cs := byScenario[l.Scenario]
			if cs == nil {
				cs = &CacheScenario{ID: l.Scenario, Harness: l.Harness}
				byScenario[l.Scenario] = cs
				rec.Scenarios = append(rec.Scenarios, CacheScenario{})
				rec.Scenarios = rec.Scenarios[:len(rec.Scenarios)-1]
			}
			if l.Harness == Fail {
				cs.Harness = Fail
			}
			for _, c := range l.Checks {
				cs.Checks = append(cs.Checks, CacheCheck{ID: c.ID, Verdict: c.Verdict, Evidence: c.Evidence})
			}
		}
		for _, sc := range o.Selected {
			if cs := byScenario[sc.ID]; cs != nil {
				rec.Scenarios = append(rec.Scenarios, *cs)
			}
		}
		if err := SaveCache(o.CachePath, rec); err != nil {
			return rep, err
		}
	}
	return rep, nil
}

func writeRunFiles(dir string, t *Trace, res []Result, wire []byte, line RunLine) {
	var ev bytes.Buffer
	for _, e := range t.Events {
		ev.WriteString(scrubHome(e.Raw, t))
		ev.WriteByte('\n')
	}
	_ = os.WriteFile(filepath.Join(dir, "events.ndjson"), ev.Bytes(), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "wire.ndjson"), wire, 0o644)
	_ = os.WriteFile(filepath.Join(dir, "fixture-before.sha"), []byte(treeSum(t.FixtureBefore)), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "fixture-after.sha"), []byte(treeSum(t.FixtureAfter)), 0o644)
	cj, _ := json.MarshalIndent(res, "", "  ")
	_ = os.WriteFile(filepath.Join(dir, "checks.json"), cj, 0o644)
	meta, _ := json.MarshalIndent(map[string]any{"scenario": line.Scenario, "seed": line.Seed, "load": line.Load, "wall": line.Wall,
		"rounds": line.Rounds, "exit_code": t.ExitCode, "timed_out": t.TimedOut, "infra": t.Infra}, "", "  ")
	_ = os.WriteFile(filepath.Join(dir, "meta.json"), meta, 0o644)
}

// scrubHome removes the user's home path and the run's temp root from text
// written into a study root.
func scrubHome(s string, t *Trace) string {
	if t.Env != nil {
		s = strings.ReplaceAll(s, t.Env.Tmp, "<TMP>")
	}
	if h, err := os.UserHomeDir(); err == nil && h != "" {
		s = strings.ReplaceAll(s, h, "~")
	}
	return s
}
