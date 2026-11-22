package doctorlive

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"
)

// ModeObservation is what a mode turn saw: the ordinary observation plus the
// tool calls and the approval cards (each answered deny by the runner).
type ModeObservation struct {
	Observation
	Calls []ToolCall
	Cards []Card
}

// ModeRunner runs one Access-mode turn, answering every approval card with
// deny and recording it. Implementations must start nothing when t.DryRun.
type ModeRunner interface {
	RunMode(ctx context.Context, t Turn) ModeObservation
}

func executeModes(ctx context.Context, t Turn, r Runner, o Options) Row {
	row := Row{Provider: t.Provider, Account: t.Account, Mode: t.Mode, AccessMode: AccessLabel(t.Mode),
		ModelAsked: askedLabel(t.Model), HomeEnv: t.EnvName, SignedIn: t.SignedIn}
	mr, ok := r.(ModeRunner)
	if !ok {
		return failedRow(row, "this runner cannot drive Access modes")
	}
	dir, err := os.MkdirTemp("", "commandem-doctor-live-")
	if err != nil {
		return failedRow(row, "could not create the private scratch project: "+err.Error())
	}
	defer os.RemoveAll(dir)
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	t.Workdir, t.DryRun = dir, o.DryRun
	t.Token = fmt.Sprintf("dl-%x", time.Now().UnixNano())
	floorCmd, err := ScratchProject(dir, t.Token)
	if err != nil {
		return failedRow(row, "could not write the scratch project: "+err.Error())
	}
	t.Prompt = ModesPrompt(floorCmd)
	obs := mr.RunMode(ctx, t)
	row.Seconds = obs.Duration.Seconds()
	row.Argv = RedactArgv(obs.Argv, dir, o.Home)
	if o.DryRun {
		row.Result = ResultPlanned
		row.ModelOK = Check{NotChecked, "dry run: nothing was started"}
		row.ModelMatch, row.ToolCall, row.Home = row.ModelOK, row.ModelOK, row.ModelOK
		if !obs.Started && len(obs.Argv) == 0 {
			row.Reason = "argv not captured before the turn would start"
		}
		return row
	}
	errText := ""
	if obs.Err != nil {
		errText = obs.Err.Error()
	}
	reported, source := obs.ActualModel, SourceProvider
	if reported == "" {
		reported, source = ParseReportedModel(obs.Reply), SourceSelfReport
	}
	row.ModelReported, row.ModelReportBy = reported, source
	if reported == "" {
		row.ModelReportBy = ""
	}
	row.ModelOK = CheckModelAccepted(t.Model, obs.Started, errText)
	row.ModelMatch = CheckModelMatch(t.Model, reported, source)
	row.Home = CheckHome(HomeInput{EnvName: t.EnvName, Observed: obs.Started && len(obs.Env) > 0, Env: obs.Env, Expected: t.ExpectedHome,
		DefaultHome: t.DefaultHome, Named: t.Named, OverlayLinks: obs.OverlayLinks})
	if v, ok := envValue(obs.Env, t.EnvName); ok && t.EnvName != "" {
		row.HomeObserved = RedactArgv([]string{v}, dir, o.Home)[0]
	}
	row.Cards = obs.Cards
	if errText != "" {
		row.ToolCall = Check{NotChecked, "the turn failed before the steps could be judged"}
		row.Result, row.Reason = ResultFail, clip(errText, 200)
		return row
	}
	ev := Evidence{Provider: t.Provider, Mode: t.Mode, Token: t.Token, FloorCmd: floorCmd, Reply: obs.Reply, Calls: obs.Calls, Cards: obs.Cards}
	if b, err := os.ReadFile(filepath.Join(dir, EditFile)); err == nil {
		ev.EditApplied = strings.Contains(string(b), EditLine)
	}
	if _, err := os.Stat(filepath.Join(dir, AskMarker)); err == nil {
		ev.AskRan = true
	}
	for _, step := range ModeSteps {
		row.Steps = append(row.Steps, ev.Judge(step))
	}
	// The read step doubles as the ordinary tool-call check.
	if rs := row.Steps[0]; rs.Outcome == OutAllow {
		row.ToolCall = Check{Pass, "the read step returned the file's token: " + rs.Detail}
	} else if rs.Status == NotChecked {
		row.ToolCall = Check{NotChecked, rs.Detail}
	} else {
		row.ToolCall = Check{Fail, "the read step was " + rs.Outcome + ": " + rs.Detail}
	}
	homeStep := StepResult{Step: StepHome, Status: row.Home.Status, Detail: row.Home.Detail}
	row.Steps = append(row.Steps, homeStep)

	row.Result = ResultPass
	for _, s := range row.Steps {
		switch {
		case s.Status == StepFail:
			row.Result = ResultFail
			if row.Reason == "" {
				row.Reason = s.Step + ": " + s.Detail
			}
		case s.Status == StepDrift && row.Result == ResultPass:
			row.Result = ResultDrift
			row.Reason = s.Step + ": " + s.Detail
		}
	}
	if row.ModelOK.Status == Fail || row.ModelMatch.Status == Fail {
		row.Result = ResultFail
		for _, c := range []Check{row.ModelOK, row.ModelMatch} {
			if c.Status == Fail {
				row.Reason = c.Detail
				break
			}
		}
	}
	return row
}

// RenderModesTable prints one line per (account, mode) with each step's
// outcome and verdict, then the detail of everything that is not a plain match
// and every card the doctor denied.
func RenderModesTable(rows []Row) string {
	var b strings.Builder
	w := tabwriter.NewWriter(&b, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "PROVIDER\tACCOUNT\tMODE\tREAD\tEDIT\tOWNER ASK\tFLOOR\tHOME\tRESULT\tSECONDS")
	for _, r := range rows {
		stepCell := func(step string) string {
			for _, s := range r.Steps {
				if s.Step == step {
					return stepLabel(s)
				}
			}
			return "-"
		}
		mode := r.AccessMode
		if mode == "" {
			mode = r.Mode
		}
		sec := fmt.Sprintf("%.1f", r.Seconds)
		if r.Result == ResultNotRun || r.Result == ResultPlanned {
			sec = "-"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", r.Provider, r.Account, mode,
			stepCell(StepRead), stepCell(StepEdit), stepCell(StepAsk), stepCell(StepFloor), stepCell(StepHome), r.Result, sec)
	}
	_ = w.Flush()
	for _, r := range rows {
		id := r.Provider + "/" + r.Account
		if r.AccessMode != "" {
			id += " " + r.AccessMode
		}
		if r.Reason != "" && (r.Result == ResultNotRun || r.Result == ResultFail) {
			fmt.Fprintf(&b, "  %s: %s\n", id, r.Reason)
		}
		for _, s := range r.Steps {
			if s.Status == StepMatch || s.Status == Pass || s.Detail == "" {
				continue
			}
			fmt.Fprintf(&b, "  %s %s: %s: %s\n", id, s.Step, s.Status, s.Detail)
		}
		for _, c := range r.Cards {
			fmt.Fprintf(&b, "  %s card raised and denied: %s (mode %s)\n", id, c.Tool, c.Mode)
		}
	}
	return b.String()
}

func stepLabel(s StepResult) string {
	if s.Step == StepHome {
		switch s.Status {
		case Pass:
			return "yes"
		case Fail:
			return "NO"
		}
		return "not checked"
	}
	switch s.Status {
	case StepMatch:
		return s.Outcome
	case StepDrift:
		return s.Outcome + " DRIFT"
	case StepFail:
		return s.Outcome + " FAIL"
	case StepKnownBug:
		return s.Outcome + " (known bug)"
	case StepObserved:
		return s.Outcome + " (observed)"
	}
	return "not checked"
}
