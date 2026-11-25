package agents

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func planDiscardState() *State {
	return &State{Project: "ExampleApp", Task: "owned task", Plan: strings.Repeat("owned plan line\n", 30),
		Agent: "claude", Model: "sonnet", Effort: "low", Phase: Planned,
		CreatedAt: time.Date(2026, 11, 15, 12, 29, 50, 123456789, time.UTC)}
}

func planDiscardFixture(t *testing.T) (*Store, string, string) {
	t.Helper()
	home := t.TempDir()
	for _, key := range []string{"HOME", "COMMANDEM_HOME", "COMMANDEM_SUPPORT_DIR"} {
		t.Setenv(key, home)
	}
	path := filepath.Join(home, "agents.json")
	s, err := LoadStoreAt(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Set(planDiscardState()); err != nil {
		t.Fatal(err)
	}
	revision, err := PlanDiscardRevision(s.Get("ExampleApp"))
	if err != nil {
		t.Fatal(err)
	}
	return s, path, revision
}

func planDiscardBytes(t *testing.T, path string) []byte {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func TestPlanDiscardRevisionBindsFullStoredIdentity(t *testing.T) {
	original := planDiscardState()
	before, _ := json.Marshal(original)
	revision, err := PlanDiscardRevision(original)
	if err != nil || !strings.HasPrefix(revision, "sha256:") || len(revision) != 71 {
		t.Fatalf("revision = %q, err = %v", revision, err)
	}
	for name, change := range map[string]func(*State){
		"project-case": func(s *State) { s.Project = "exampleapp" },
		"task":         func(s *State) { s.Task += " changed" },
		"plan-tail":    func(s *State) { s.Plan += "late actual plan change" },
		"agent":        func(s *State) { s.Agent = "codex" },
		"model":        func(s *State) { s.Model = "other" },
		"effort":       func(s *State) { s.Effort = "high" },
		"created":      func(s *State) { s.CreatedAt = s.CreatedAt.Add(time.Nanosecond) },
	} {
		t.Run(name, func(t *testing.T) {
			changed := *original
			change(&changed)
			got, err := PlanDiscardRevision(&changed)
			if err != nil || got == revision {
				t.Fatalf("changed identity accepted the old revision: %q / %v", got, err)
			}
		})
	}
	incidental := *original
	incidental.UpdatedAt = original.CreatedAt.Add(24 * time.Hour)
	incidental.LastChatSession = "changed-chat-observation"
	incidental.ChatWaitingInput = true
	incidental.CreatedAt = original.CreatedAt.In(time.FixedZone("same-instant", 3600))
	if got, err := PlanDiscardRevision(&incidental); err != nil || got != revision {
		t.Fatalf("incidental metadata invalidated revision: %q / %v", got, err)
	}
	after, _ := json.Marshal(original)
	if !bytes.Equal(before, after) {
		t.Fatal("data-only revision mutated its input")
	}
}

func TestPlanDiscardRetainsBodiesOtherStatesAndRuns(t *testing.T) {
	s, path, revision := planDiscardFixture(t)
	for _, project := range []string{"exampleapp", "Other"} {
		other := planDiscardState()
		other.Project = project
		other.Plan = "sibling body must survive"
		if err := s.Set(other); err != nil {
			t.Fatal(err)
		}
	}
	run := &AgentRun{RunID: NewRunID(), Project: "Other", Phase: Queued, EnqueuedAt: time.Now().UTC()}
	if err := s.PutRun(run); err != nil {
		t.Fatal(err)
	}
	selected, lower, other := s.Get("ExampleApp"), s.Get("exampleapp"), s.Get("Other")
	storedRun := s.GetRun(run.RunID)
	if err := s.DiscardPlan("ExampleApp", revision); err != nil {
		t.Fatal(err)
	}
	fresh, err := LoadStoreAt(path)
	if err != nil {
		t.Fatal(err)
	}
	got := fresh.Get("ExampleApp")
	if got == nil || got.Phase != Dismissed || got.UpdatedAt.Before(selected.UpdatedAt) {
		t.Fatalf("discard did not persist dismissed state: %+v", got)
	}
	got.Phase, got.UpdatedAt = selected.Phase, selected.UpdatedAt
	if !reflect.DeepEqual(got, selected) || !reflect.DeepEqual(fresh.Get("exampleapp"), lower) ||
		!reflect.DeepEqual(fresh.Get("Other"), other) || !reflect.DeepEqual(fresh.GetRun(run.RunID), storedRun) {
		t.Fatal("discard changed a body, alias, sibling state or queued run")
	}
}

func TestPlanDiscardRefusesStaleRevisionAndWrongPhaseWithoutWriting(t *testing.T) {
	for _, phase := range []Phase{Running, Executed, Failed, AwaitingApproval, Executing, Dismissed} {
		t.Run(string(phase), func(t *testing.T) {
			s, path, revision := planDiscardFixture(t)
			changed := s.Get("ExampleApp")
			changed.Phase = phase
			if err := s.Set(changed); err != nil {
				t.Fatal(err)
			}
			before := planDiscardBytes(t, path)
			if err := s.DiscardPlan("ExampleApp", revision); !errors.Is(err, ErrPlanDiscardPhase) {
				t.Fatalf("phase refusal = %v", err)
			}
			if !bytes.Equal(before, planDiscardBytes(t, path)) {
				t.Fatal("refused phase rewrote persisted state")
			}
		})
	}
	for _, revision := range []string{"", "sha256:" + strings.Repeat("0", 64)} {
		s, path, _ := planDiscardFixture(t)
		before := planDiscardBytes(t, path)
		if err := s.DiscardPlan("ExampleApp", revision); !errors.Is(err, ErrPlanDiscardRevision) {
			t.Fatalf("revision refusal = %v", err)
		}
		if !bytes.Equal(before, planDiscardBytes(t, path)) {
			t.Fatal("refused revision rewrote persisted state")
		}
	}
	s, path, revision := planDiscardFixture(t)
	before := planDiscardBytes(t, path)
	if err := s.DiscardPlan("EXAMPLEAPP", revision); !errors.Is(err, ErrPlanDiscardMissing) {
		t.Fatalf("non-exact project was accepted: %v", err)
	}
	if !bytes.Equal(before, planDiscardBytes(t, path)) {
		t.Fatal("missing exact project rewrote state")
	}
}

func TestPlanDiscardReloadsInsteadOfOverwritingConcurrentState(t *testing.T) {
	stale, path, revision := planDiscardFixture(t)
	writer, err := LoadStoreAt(path)
	if err != nil {
		t.Fatal(err)
	}
	changed := writer.Get("ExampleApp")
	changed.Plan += "concurrently replaced plan"
	if err := writer.Set(changed); err != nil {
		t.Fatal(err)
	}
	before := planDiscardBytes(t, path)
	if err := stale.DiscardPlan("ExampleApp", revision); !errors.Is(err, ErrPlanDiscardRevision) {
		t.Fatalf("stale store did not reject replacement: %v", err)
	}
	if !bytes.Equal(before, planDiscardBytes(t, path)) {
		t.Fatal("stale discard rewrote the newer plan")
	}
	currentRevision, err := PlanDiscardRevision(writer.Get("ExampleApp"))
	if err != nil {
		t.Fatal(err)
	}
	other := planDiscardState()
	other.Project, other.Task = "Other", "new concurrent sibling"
	if err := writer.Set(other); err != nil {
		t.Fatal(err)
	}
	if err := stale.DiscardPlan("ExampleApp", currentRevision); err != nil {
		t.Fatal(err)
	}
	fresh, err := LoadStoreAt(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := fresh.Get("Other"); got == nil || got.Task != other.Task {
		t.Fatal("discard from stale store lost concurrent sibling")
	}
}

func TestPlanDiscardTwoStaleStoresHaveOnlyOneWinner(t *testing.T) {
	a, path, revision := planDiscardFixture(t)
	b, err := LoadStoreAt(path)
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan error, 2)
	var joined sync.WaitGroup
	for _, s := range []*Store{a, b} {
		joined.Add(1)
		go func(s *Store) {
			defer joined.Done()
			<-start
			results <- s.DiscardPlan("ExampleApp", revision)
		}(s)
	}
	close(start)
	joined.Wait()
	close(results)
	won, refused := 0, 0
	for err := range results {
		if err == nil {
			won++
		} else if errors.Is(err, ErrPlanDiscardPhase) {
			refused++
		} else {
			t.Fatalf("unexpected concurrent result: %v", err)
		}
	}
	if won != 1 || refused != 1 {
		t.Fatalf("discard winners=%d refusals=%d, want1/1", won, refused)
	}
}

func TestPlanDiscardRefusesNewerSchemaAndLockOpenFailure(t *testing.T) {
	t.Run("newer-schema", func(t *testing.T) {
		s, path, revision := planDiscardFixture(t)
		var document map[string]json.RawMessage
		if err := json.Unmarshal(planDiscardBytes(t, path), &document); err != nil {
			t.Fatal(err)
		}
		document["schema_version"] = json.RawMessage("999")
		document["future_field"] = json.RawMessage(`{"retain":true}`)
		body, _ := json.Marshal(document)
		if err := os.WriteFile(path, body, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := s.DiscardPlan("ExampleApp", revision); err == nil || !strings.Contains(err.Error(), "newer") {
			t.Fatalf("newer schema not refused: %v", err)
		}
		if !bytes.Equal(body, planDiscardBytes(t, path)) {
			t.Fatal("newer-schema bytes changed")
		}
	})
	t.Run("actual-open-error", func(t *testing.T) {
		s, path, revision := planDiscardFixture(t)
		before := planDiscardBytes(t, path)
		called := false
		err := s.discardPlan("ExampleApp", revision, func(name string, flags int, mode os.FileMode) (*os.File, error) {
			called = true
			if name != path+".lck" || flags != os.O_CREATE|os.O_RDWR {
				t.Fatal("discard used a different lock identity")
			}
			return nil, os.ErrPermission
		})
		if !called || !errors.Is(err, ErrPlanDiscardLock) || !bytes.Equal(before, planDiscardBytes(t, path)) || s.Get("ExampleApp").Phase != Planned {
			t.Fatalf("open failure did not refuse unchanged: called=%v err=%v", called, err)
		}
	})
	t.Run("lock-open", func(t *testing.T) {
		s, path, revision := planDiscardFixture(t)
		// Replace only this test's own lock sentinel with a directory. Unlike
		// chmod controls this also refuses deterministically under a root CI.
		if err := os.Remove(path + ".lck"); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(path+".lck", 0o700); err != nil {
			t.Fatal(err)
		}
		before := planDiscardBytes(t, path)
		if err := s.DiscardPlan("ExampleApp", revision); !errors.Is(err, ErrPlanDiscardLock) {
			t.Fatalf("lock refusal = %v", err)
		}
		if !bytes.Equal(before, planDiscardBytes(t, path)) || s.Get("ExampleApp").Phase != Planned {
			t.Fatal("failed lock acquisition mutated state")
		}
	})
}

func TestPlanDiscardRefusesRuntimeBindingAndPreviewHasNoIO(t *testing.T) {
	st := planDiscardState()
	st.RunID = "runtime-bound"
	if revision, err := PlanDiscardRevision(st); err != nil || revision == "" {
		t.Fatalf("data-only preview refused runtime metadata: %v", err)
	}
	s, path, revision := planDiscardFixture(t)
	if err := s.Set(st); err != nil {
		t.Fatal(err)
	}
	before := planDiscardBytes(t, path)
	if err := s.DiscardPlan("ExampleApp", revision); !errors.Is(err, ErrPlanDiscardRunBound) {
		t.Fatalf("discard admitted runtime binding: %v", err)
	}
	if !bytes.Equal(before, planDiscardBytes(t, path)) {
		t.Fatal("runtime refusal rewrote state")
	}
	if _, err := PlanDiscardRevision(nil); !errors.Is(err, ErrPlanDiscardMissing) {
		t.Fatal("nil preview was accepted")
	}
	if got, err := PlanDiscardRevision(planDiscardState()); err != nil || got == "" {
		t.Fatalf("data-only preview failed: %v", err)
	}
	if !bytes.Equal(before, planDiscardBytes(t, path)) {
		t.Fatal("data-only preview wrote the store")
	}
}

func TestPlanDiscardOfEmptyOrUnreadablePlanBodyRemainsDismissible(t *testing.T) {
	for _, plan := range []string{"", "full plan is written to /unreadable/plans/owned.md", string([]byte{0xff, 0xfe})} {
		s, path, _ := planDiscardFixture(t)
		st := s.Get("ExampleApp")
		st.Plan = plan
		if err := s.Set(st); err != nil {
			t.Fatal(err)
		}
		// Preview exactly the persisted state; JSON may repair invalid UTF-8
		// when storing it, but the data-only helper never reads any plan file.
		fresh, err := LoadStoreAt(path)
		if err != nil {
			t.Fatal(err)
		}
		stored := fresh.Get("ExampleApp")
		revision, err := PlanDiscardRevision(stored)
		if err != nil {
			t.Fatal(err)
		}
		if err := fresh.DiscardPlan("ExampleApp", revision); err != nil {
			t.Fatal(err)
		}
		if got := fresh.Get("ExampleApp"); got.Phase != Dismissed || got.Plan != stored.Plan {
			t.Fatal("discard changed or required readable plan content")
		}
	}
	st := planDiscardState()
	st.Phase = Executed
	if revision, err := PlanDiscardRevision(st); err != nil || revision == "" {
		t.Fatalf("data-only preview imposed a phase precondition: %v", err)
	}
}

func planClaimRun(t *testing.T, project string) *AgentRun {
	t.Helper()
	st := planDiscardState()
	now := time.Now().UTC()
	pid := os.Getpid()
	started := ProcLstart(pid)
	if started == "" {
		t.Fatal("INSTRUMENT_INVALID: actual test caller start identity unavailable")
	}
	return &AgentRun{RunID: NewRunID(), Project: project, Agent: st.Agent, Task: st.Task, Plan: st.Plan,
		Model: st.Model, Effort: st.Effort, Mode: "acceptEdits", Phase: Executing,
		PID: pid, ProcStarted: started, EnqueuedAt: now, StartedAt: now,
		PlanExecution: &PlanExecutionRecord{BranchDisposition: PlanBranchUnknown}}
}

func TestPlanClaimAndDiscardHaveDeterministicOpposedWinners(t *testing.T) {
	for _, first := range []string{"discard", "claim"} {
		t.Run(first, func(t *testing.T) {
			a, path, revision := planDiscardFixture(t)
			b, err := LoadStoreAt(path)
			if err != nil {
				t.Fatal(err)
			}
			run := planClaimRun(t, "ExampleApp")
			if first == "discard" {
				if err := a.DiscardPlan("ExampleApp", revision); err != nil {
					t.Fatal(err)
				}
				before := planDiscardBytes(t, path)
				if _, err := b.ClaimStoredPlanForApproval("ExampleApp", revision, run); !errors.Is(err, ErrPlanWasDiscarded) {
					t.Fatalf("claim after discard = %v", err)
				}
				if !bytes.Equal(before, planDiscardBytes(t, path)) {
					t.Fatal("losing claim changed state")
				}
			} else {
				claimed, err := a.ClaimStoredPlanForApproval("ExampleApp", revision, run)
				if err != nil || claimed == nil || claimed.Phase != Running || claimed.RunID != run.RunID {
					t.Fatalf("claim = %#v / %v", claimed, err)
				}
				before := planDiscardBytes(t, path)
				if err := b.DiscardPlan("ExampleApp", revision); !errors.Is(err, ErrPlanAlreadyApproved) {
					t.Fatalf("discard after claim = %v", err)
				}
				if !bytes.Equal(before, planDiscardBytes(t, path)) {
					t.Fatal("losing discard changed state")
				}
				fresh, err := LoadStoreAt(path)
				if err != nil {
					t.Fatal(err)
				}
				stored := fresh.GetRun(run.RunID)
				if stored == nil || stored.PID != os.Getpid() || stored.ProcStarted != run.ProcStarted || stored.Phase != Executing {
					t.Fatalf("claim lost owned worker: %#v", stored)
				}
				if _, err := b.ClaimStoredPlanForApproval("ExampleApp", revision, planClaimRun(t, "ExampleApp")); !errors.Is(err, ErrPlanAlreadyApproved) {
					t.Fatalf("second approve = %v", err)
				}
			}
		})
	}
}

func TestPlanClaimAndDiscardRefuseMissingStoreWithoutResurrection(t *testing.T) {
	for _, operation := range []string{"discard", "claim"} {
		t.Run(operation, func(t *testing.T) {
			s, path, revision := planDiscardFixture(t)
			run := planClaimRun(t, "ExampleApp")
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			var err error
			if operation == "discard" {
				err = s.DiscardPlan("ExampleApp", revision)
			} else {
				_, err = s.ClaimStoredPlanForApproval("ExampleApp", revision, run)
			}
			if !errors.Is(err, ErrPlanDiscardMissing) {
				t.Fatalf("missing-store refusal = %v", err)
			}
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("cached store was recreated: %v", err)
			}
		})
	}
}

func TestPlanClaimRejectsStaleOrMismatchedExecutionWithoutWriting(t *testing.T) {
	for _, name := range []string{"revision", "project", "task", "plan", "agent", "model", "effort", "pid", "start", "phase", "duplicate", "empty-id"} {
		t.Run(name, func(t *testing.T) {
			s, path, revision := planDiscardFixture(t)
			run := planClaimRun(t, "ExampleApp")
			expected := ErrPlanClaimInvalidRun
			switch name {
			case "revision":
				revision = "sha256:" + strings.Repeat("0", 64)
				expected = ErrPlanClaimStale
			case "project":
				run.Project = "exampleapp"
			case "task":
				run.Task += "unreviewed"
			case "plan":
				run.Plan += "unreviewed"
			case "agent":
				run.Agent = "other"
			case "model":
				run.Model = "other"
			case "effort":
				run.Effort = "other"
			case "pid":
				run.PID = 0
			case "start":
				run.ProcStarted = "not-the-live-caller"
			case "phase":
				run.Phase = Done
			case "empty-id":
				run.RunID = ""
			case "duplicate":
				if err := s.PutRun(&AgentRun{RunID: run.RunID, Project: "Other", RunLinks: RunLinks{BaseProject: "Other"}, Phase: Queued, EnqueuedAt: time.Now().UTC()}); err != nil {
					t.Fatal(err)
				}
			}
			before := planDiscardBytes(t, path)
			if _, err := s.ClaimStoredPlanForApproval("ExampleApp", revision, run); !errors.Is(err, expected) {
				t.Fatalf("%s refusal = %v, want %v", name, err, expected)
			}
			if !bytes.Equal(before, planDiscardBytes(t, path)) {
				t.Fatal("refused execution mutated store")
			}
		})
	}
}

func TestPlanClaimRefusesLockOpenAndNewerSchemaWithoutWriting(t *testing.T) {
	for _, name := range []string{"open", "newer"} {
		t.Run(name, func(t *testing.T) {
			s, path, revision := planDiscardFixture(t)
			run := planClaimRun(t, "ExampleApp")
			if name == "newer" {
				var doc map[string]json.RawMessage
				if err := json.Unmarshal(planDiscardBytes(t, path), &doc); err != nil {
					t.Fatal(err)
				}
				doc["schema_version"] = json.RawMessage("999")
				body, _ := json.Marshal(doc)
				if err := os.WriteFile(path, body, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			before := planDiscardBytes(t, path)
			var err error
			if name == "open" {
				called := false
				_, err = s.claimStoredPlanForApproval("ExampleApp", revision, run, func(string, int, os.FileMode) (*os.File, error) { called = true; return nil, os.ErrPermission }, os.Getpid(), run.ProcStarted)
				if !called || !errors.Is(err, ErrPlanDiscardLock) {
					t.Fatalf("open refusal = %v; called=%v", err, called)
				}
			} else {
				_, err = s.ClaimStoredPlanForApproval("ExampleApp", revision, run)
				if err == nil || !strings.Contains(err.Error(), "newer") {
					t.Fatalf("newer-schema refusal = %v", err)
				}
			}
			if !bytes.Equal(before, planDiscardBytes(t, path)) {
				t.Fatal("refused claim changed bytes")
			}
		})
	}
}

func TestPlanDiscardMissingStoreDoesNotRecreateCachedPlan(t *testing.T) {
	s, path, revision := planDiscardFixture(t)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := s.DiscardPlan("ExampleApp", revision); err == nil {
		t.Error("missing authoritative store reused cached plan and succeeded")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("discard recreated deleted store from stale cache: %v", err)
	}
}
