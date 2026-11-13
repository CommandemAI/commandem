package main

// `commandem model --stress [<name>]`: the local model stress battery. It
// drives the real binary (as a child, black box) against a scripted
// OpenAI-compatible server (the fake arm, a self-check of the harness) and,
// when asked, against a real local model through a recording proxy. All logic
// lives in internal/harnesstest; this file is flags, refusals and rendering.
// Design: internal/harnesstest/testdata/{SPEC,PREREGISTRATION}.md.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/harnesstest"
	"github.com/CommandemAI/commandem/internal/localchat"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

type stressScenarioRow struct {
	ID        string   `json:"id"`
	Family    string   `json:"family"`
	Property  string   `json:"property"`
	RealArm   bool     `json:"real_arm"`
	Predicted []string `json:"predicted_red,omitempty"`
}

type stressPlan struct {
	Mode          string              `json:"mode"` // dry-run | executed
	Arms          []string            `json:"arms"`
	Scenarios     []stressScenarioRow `json:"scenarios"`
	Caps          map[string]string   `json:"caps"`
	EstimatedWall string              `json:"estimated_wall"`
	Note          string              `json:"note,omitempty"`
}

type stressResult struct {
	stressPlan
	Fake *harnesstest.FakeReport   `json:"fake,omitempty"`
	Real []*harnesstest.RealReport `json:"real,omitempty"`
}

func selectStress(cmd *cobra.Command) ([]*harnesstest.Scenario, error) {
	families, _ := cmd.Flags().GetString("family")
	ids, _ := cmd.Flags().GetString("scenario")
	var out []*harnesstest.Scenario
	for _, sc := range harnesstest.All() {
		if families != "" && !strings.Contains(","+strings.ToUpper(families)+",", ","+sc.Family+",") {
			continue
		}
		if ids != "" && !strings.Contains(","+strings.ToUpper(ids)+",", ","+sc.ID+",") {
			continue
		}
		out = append(out, sc)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no scenario matches --family %q --scenario %q", families, ids)
	}
	return out, nil
}

func stressRows(sel []*harnesstest.Scenario) []stressScenarioRow {
	var rows []stressScenarioRow
	specs := harnesstest.RealSpecs()
	for _, sc := range sel {
		row := stressScenarioRow{ID: sc.ID, Family: sc.Family, Property: sc.Property}
		_, row.RealArm = specs[sc.ID]
		for _, c := range sc.Checks {
			if c.Pred == "RED" {
				row.Predicted = append(row.Predicted, c.ID)
			}
		}
		rows = append(rows, row)
	}
	return rows
}

func cmdModelStress(cmd *cobra.Command, args []string, jsonOut bool) int {
	execute, _ := cmd.Flags().GetBool("execute")
	arm, _ := cmd.Flags().GetString("arm")
	n, _ := cmd.Flags().GetInt("n")
	seed, _ := cmd.Flags().GetInt64("seed")
	if arm == "" {
		arm = "fake"
		if len(args) > 0 {
			arm = "both"
		}
	}
	if arm != "fake" && arm != "real" && arm != "both" {
		fmt.Fprintf(os.Stderr, "commandem: invalid --arm %q (fake|real|both)\n", arm)
		return 2
	}
	if execute && (os.Getenv("COMMANDEM_AGENT_RUN") == "1" || os.Getenv("COMMANDEM_PLUGIN") == "1") {
		// The battery's child must run WITHOUT these markers or the local loop
		// silently sends no tools, and an agent run must not clear its own
		// marker. Run it from a normal shell.
		fmt.Fprintln(os.Stderr, "commandem: model --stress --execute is refused inside an unattended agent run or a plugin (the battery's child must run without that marker, or no tools are ever sent). Run it from a normal shell.")
		return 2
	}
	sel, err := selectStress(cmd)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 2
	}
	plan := stressPlan{
		Mode:      "dry-run",
		Arms:      []string{"fake (self-check, no model)", "real (needs a model name and --execute)"},
		Scenarios: stressRows(sel),
		Caps: map[string]string{"rounds_per_turn": "12 (the product's own cap)", "wall_fake": "60s per scenario", "wall_real": "600s per run",
			"load_guard": "1-minute load below half the cores and free memory above model size + 16 GB"},
		EstimatedWall: "fake arm: about a minute; real arm: an estimate only, measured by the sample (see the preregistration)",
	}
	if !execute {
		if jsonOut {
			return emitJSON(map[string]any{"stress": plan})
		}
		fmt.Printf("commandem: model --stress (dry run; nothing was started)\n\n")
		fmt.Printf("%-4s %-3s %-5s %s\n", "id", "fam", "real", "property")
		for _, r := range plan.Scenarios {
			real := "-"
			if r.RealArm {
				real = "yes"
			}
			fmt.Printf("%-4s %-3s %-5s %s\n", r.ID, r.Family, real, r.Property)
		}
		fmt.Printf("\n%d scenarios. Arms: %s.\nCaps: 12 rounds per turn; 60s per fake scenario; 600s per real run; load guard before every real run.\nEstimated wall time: %s.\n", len(plan.Scenarios), strings.Join(plan.Arms, "; "), plan.EstimatedWall)
		fmt.Println("Run `commandem model --stress --execute` for the fake-arm self-check; add a model name for the real arm.")
		return 0
	}

	bin, err := os.Executable()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	// Progress goes to stderr so a failing run leaves stdout clean.
	logf := func(s string) { fmt.Fprintln(os.Stderr, s) }
	res := stressResult{stressPlan: plan}
	res.Mode = "executed"
	res.Arms = []string{"fake"}
	logf("commandem: fake arm (self-check of the harness; no model is contacted)")
	res.Fake = harnesstest.RunFake(bin, sel, seed, 0, logf)
	controlsOK := res.Fake.Harness.Infra == 0
	// Where a failed run's per-check evidence goes: --out when given, the study
	// root once the real arm is in play, else a temp directory (chosen at write
	// time), so a fake-only run never writes the support dir.
	evidenceDir, _ := cmd.Flags().GetString("out")
	if arm != "fake" {
		if !controlsOK {
			fmt.Fprintln(os.Stderr, "commandem: a fake-arm control reported INFRA; refusing to contact a real model.")
			return 1
		}
		if len(args) == 0 {
			fmt.Fprintln(os.Stderr, "commandem: the real arm needs a model name: commandem model --stress <name> --execute")
			return 2
		}
		server, _ := cmd.Flags().GetString("url")
		if server == "" {
			ctx, cancel := context.WithTimeout(cmd.Context(), 10*time.Second)
			server, err = localchat.ResolveServer(ctx)
			cancel()
			if err != nil {
				fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
				return 1
			}
		}
		out := evidenceDir
		if out == "" {
			out = support.Path("research-archive", "local-harness-stress-v1")
		}
		evidenceDir = out
		if _, err := harnesstest.FreezeStudy(out); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		for _, model := range args {
			rep, err := harnesstest.RunReal(harnesstest.RealOpts{Bin: bin, ServerURL: server, Model: model, N: n, Seed: seed, Selected: sel,
				StudyRoot: out, OllamaBin: lookOllama(), CachePath: support.Path("model_stress.json"), Commit: resolveVersion(),
				Smallest: true, Log: logf, RealSupportDir: support.Dir()})
			if rep != nil {
				res.Real = append(res.Real, rep)
			}
			if err != nil {
				fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
				return 1
			}
		}
		res.Arms = append(res.Arms, "real")
	}
	// A harness FAIL, INFRA or a missed prediction is a failed run: errors go to
	// stderr as `commandem: ...`, the exit is non-zero and stdout stays clean.
	if problems := stressProblems(res); len(problems) > 0 {
		reportStressFailure(os.Stderr, res, problems, evidenceDir, time.Now())
		return 1
	}
	emitStress(res, jsonOut)
	return 0
}

// reportStressFailure prints the one-line reasons to w (stderr), writes the
// per-check evidence behind them (the whole result, every check's verdict and
// evidence) to stress-failed-<UTC time>.json under dir, and names that path on
// w. An empty dir means a new temp directory. It returns the path, or "" when
// the file could not be written (which is said on w, after the reasons).
func reportStressFailure(w io.Writer, res stressResult, problems []string, dir string, now time.Time) string {
	for _, p := range problems {
		fmt.Fprintf(w, "commandem: %s\n", p)
	}
	path, err := writeStressEvidence(res, problems, dir, now)
	if err != nil {
		fmt.Fprintf(w, "commandem: model --stress: the per-check evidence was not saved: %v\n", err)
		return ""
	}
	fmt.Fprintf(w, "commandem: model --stress: per-check evidence written to %s\n", path)
	return path
}

func writeStressEvidence(res stressResult, problems []string, dir string, now time.Time) (string, error) {
	if dir == "" {
		d, err := os.MkdirTemp("", "commandem-model-stress-")
		if err != nil {
			return "", err
		}
		dir = d
	}
	raw, err := json.MarshalIndent(map[string]any{"stress_failed": map[string]any{"problems": problems, "result": res}}, "", "  ")
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, "stress-failed-"+now.UTC().Format("20060102T150405Z")+".json")
	if err := store.WriteAtomic(path, append(raw, '\n'), 0o600); err != nil {
		return "", err
	}
	return path, nil
}

// stressProblems lists what makes a run a failure: fake-arm INFRA or a
// prediction that did not hold, and any real-arm harness FAIL or INFRA.
func stressProblems(res stressResult) []string {
	var out []string
	if f := res.Fake; f != nil {
		if f.Harness.Infra > 0 {
			out = append(out, fmt.Sprintf("model --stress: fake arm reported %d INFRA scenario(s)", f.Harness.Infra))
		}
		for _, m := range f.PredictionsMissed {
			out = append(out, "model --stress: prediction missed: "+m)
		}
	}
	for _, r := range res.Real {
		if r.Harness.Fail > 0 {
			out = append(out, fmt.Sprintf("model --stress: real arm %s: %d harness FAIL(s); see %s", r.Facts.Model, r.Harness.Fail, r.StudyDir))
		}
		if r.Harness.Infra > 0 || r.Aborted != "" {
			out = append(out, fmt.Sprintf("model --stress: real arm %s: %d INFRA run(s) %s", r.Facts.Model, r.Harness.Infra, r.Aborted))
		}
	}
	return out
}

func lookOllama() string {
	if p, err := exec.LookPath("ollama"); err == nil {
		return p
	}
	return ""
}

func emitStress(res stressResult, jsonOut bool) {
	if jsonOut {
		emitJSON(map[string]any{"stress": res})
		return
	}
	f := res.Fake
	fmt.Printf("\nfake arm: harness pass %d, fail %d, not-exercised %d, infra %d\n", f.Harness.Pass, f.Harness.Fail, f.Harness.NotExercised, f.Harness.Infra)
	fmt.Printf("predictions held: %d; missed: %d\n", f.PredictionsHeld, len(f.PredictionsMissed))
	for _, m := range f.PredictionsMissed {
		fmt.Println("  missed:", m)
	}
	fmt.Printf("RED on this binary (%d): %s\n", len(f.RedChecks), strings.Join(f.RedChecks, ", "))
	for _, r := range res.Real {
		fmt.Printf("\nreal arm %s: harness pass %d, fail %d, not-exercised %d, infra %d; model score %d/%d (reported apart)\n  study: %s\n",
			r.Facts.Model, r.Harness.Pass, r.Harness.Fail, r.Harness.NotExercised, r.Harness.Infra, r.ModelScore.Passed, r.ModelScore.Total, r.StudyDir)
		if len(r.Suspect) > 0 {
			fmt.Printf("  SUSPECT in %d run(s): shared files in the real support dir changed during the run (size or mtime; the live app writes there too, so not attributed and not ruled out):\n", len(r.Suspect))
			for _, line := range r.Suspect {
				fmt.Println("    " + line)
			}
		}
	}
}
