package autopilot

import (
	"context"
	"strings"
	"testing"
	"time"
)

const workerReasonPrefix = "⟳ commandem automatic v1: idle_continue\n\n"
const routedReasonPrefix = "⟳ commandem automatic v1: routed_message\n\n"

func automaticProducerWorker(t *testing.T, scenario string) {
	t.Helper()
	t.Setenv("COMMANDEM_A2A_PROBE", "")
	const goal = "Synthetic explicit autopilot goal."
	const next = "Continue the genuine synthetic worker step."
	const seed = "Synthetic recovered facts.\n\n"
	const probe = "Synthetic peer probe."
	const steer = "[operator] Synthetic explicit steer."
	const failure = "Synthetic verifier still fails."
	var tasks, resumes []string
	hooks := Hooks{}
	wantBody := next
	if scenario == "reseed" {
		hooks.Reseed = func(sid string) string {
			if sid != "synthetic-worker" {
				t.Fatal("INSTRUMENT_INVALID: actual worker reseed session")
			}
			return seed
		}
		wantBody = seed + next
	}
	checks, steers := 0, 0
	if scenario == "final_assembly" {
		t.Setenv("COMMANDEM_A2A_PROBE", probe)
		hooks.Verify = func() (bool, string) { checks++; return checks == 2, failure }
		hooks.Steer = func() []string { steers++; return []string{steer} }
		wantBody = verifyFailContinue(failure) + "\n\n" + probe + "\n\n" + steer
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	out := Run(ctx, Config{Goal: goal, ContinuePrompt: next, MaxTurns: 2}, func(_ context.Context, task, resume string) (string, string, float64, error) {
		tasks, resumes = append(tasks, task), append(resumes, resume)
		if len(tasks) == 2 || scenario == "final_assembly" {
			return Sentinel, "synthetic-worker", 0, nil
		}
		return "Next synthetic step remains.", "synthetic-worker", 0, nil
	}, hooks)
	if ctx.Err() != nil || out.Err != nil || out.Turns != 2 || len(tasks) != 2 || resumes[0] != "" || resumes[1] != "synthetic-worker" || tasks[0] != goal+"\n\n"+SentinelInstruction() {
		t.Fatal("INSTRUMENT_INVALID: actual bounded worker loop/unchanged explicit first task")
	}
	if scenario == "final_assembly" && (checks != 2 || steers != 1 || out.VerifyFails != 1 || out.Reason != "verified") {
		t.Fatal("INSTRUMENT_INVALID: actual verification/probe/steer delivery")
	}
	if scenario != "final_assembly" && out.Reason != "sentinel" {
		t.Fatal("INSTRUMENT_INVALID: actual successful worker terminal")
	}
	if strings.TrimPrefix(tasks[1], workerReasonPrefix) != wantBody {
		t.Fatal("INSTRUMENT_INVALID: unexpected final worker task materialization")
	}
	if tasks[1] != workerReasonPrefix+wantBody {
		t.Errorf("GO_AUTOPILOT_FOLLOWON_REASON: scenario=%s", scenario)
	}
}

func TestAutomaticProducerAutopilotPlain(t *testing.T)  { automaticProducerWorker(t, "plain") }
func TestAutomaticProducerAutopilotReseed(t *testing.T) { automaticProducerWorker(t, "reseed") }
func TestAutomaticProducerAutopilotFinalAssembly(t *testing.T) {
	automaticProducerWorker(t, "final_assembly")
}

func TestAutomaticProducerAutopilotFirstOwner(t *testing.T) {
	t.Setenv("COMMANDEM_A2A_PROBE", "")
	const goal = "Synthetic explicit owner goal."
	var tasks []string
	out := Run(t.Context(), Config{Goal: goal, MaxTurns: 1}, func(_ context.Context, task, resume string) (string, string, float64, error) {
		if resume != "" {
			t.Fatal("explicit first call cannot inherit a provider session")
		}
		tasks = append(tasks, task)
		return Sentinel, "synthetic-worker", 0, nil
	}, Hooks{})
	if out.Err != nil || out.Turns != 1 || out.Reason != "sentinel" || len(tasks) != 1 || tasks[0] != goal+"\n\n"+SentinelInstruction() {
		t.Fatal("explicit owner goal must remain one exact unwrapped dispatch")
	}
}

func TestAutomaticProducerAutopilotRoutedEscalationAndGuidance(t *testing.T) {
	t.Setenv("COMMANDEM_A2A_PROBE", "")
	const goal = "Synthetic routed goal."
	const question = "choose the synthetic architecture"
	const guidance = "Use the synthetic safe architecture."
	var workerTasks, superTasks []string
	var workerResumes, superResumes []string
	worker := func(_ context.Context, task, resume string) (string, string, float64, error) {
		workerTasks, workerResumes = append(workerTasks, task), append(workerResumes, resume)
		if len(workerTasks) == 1 {
			return "ESCALATE: " + question, "synthetic-worker", 0, nil
		}
		return Sentinel, "synthetic-worker", 0, nil
	}
	super := func(_ context.Context, task, resume string) (string, string, float64, error) {
		superTasks, superResumes = append(superTasks, task), append(superResumes, resume)
		return guidance, "synthetic-super", 0, nil
	}
	out := Run(t.Context(), Config{Goal: goal, MaxTurns: 3}, worker, Hooks{Escalate: super})
	if out.Err != nil || out.Turns != 3 || out.Reason != "sentinel" || out.SessionID != "synthetic-worker" || len(workerTasks) != 2 || len(superTasks) != 1 || workerResumes[0] != "" || workerResumes[1] != "synthetic-worker" || superResumes[0] != "" || workerTasks[0] != goal+"\n\n"+SentinelInstruction() {
		t.Fatal("INSTRUMENT_INVALID: actual worker/super/worker roles, sessions and caps")
	}
	wantSuper := goal + "\n\nThe worker needs a judgment call: " + question
	wantWorker := "Continue the original goal using this super-agent guidance:\n" + guidance
	if strings.TrimPrefix(superTasks[0], routedReasonPrefix) != wantSuper || strings.TrimPrefix(workerTasks[1], routedReasonPrefix) != wantWorker {
		t.Fatal("INSTRUMENT_INVALID: actual routed request/guidance materialization")
	}
	if superTasks[0] != routedReasonPrefix+wantSuper || workerTasks[1] != routedReasonPrefix+wantWorker {
		t.Error("GO_AUTOPILOT_ROUTED_REASON")
	}
}
