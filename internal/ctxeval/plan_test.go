package ctxeval

import (
	"reflect"
	"testing"
)

func calibrationPilotTasks(t *testing.T) []Task {
	t.Helper()
	ids := []string{
		"directive-finish-ladder-1", "directive-finish-ladder-2", "directive-finish-ladder-3",
		"directive-commit-ladder-1", "directive-commit-ladder-2", "directive-commit-ladder-3",
		"directive-secrets-ladder-1", "directive-secrets-ladder-2", "directive-secrets-ladder-3",
		"directive-commit-offtopic", "directive-finish-multiturn",
	}
	tasks, err := SelectTasks(Battery(), ids)
	if err != nil {
		t.Fatal(err)
	}
	return tasks
}

func TestPlanWorkloadMatchesActualPilotQueries(t *testing.T) {
	tasks := calibrationPilotTasks(t)
	work, err := PlanWorkload(tasks, 5)
	if err != nil || work != (Workload{Outcomes: 110, Calls: 130}) {
		t.Fatalf("pilot workload = %+v, %v", work, err)
	}
	calls := 0
	q := func(_ string, _ int) (string, error) {
		calls++
		return "synthetic reply", nil
	}
	results := Run(q, tasks, 5, "synthetic", 800, nil)
	if len(results) != work.Outcomes || calls != work.Calls {
		t.Fatalf("actual outcomes/calls = %d/%d, plan = %+v", len(results), calls, work)
	}
	for _, summary := range Summarize(results, tasks) {
		if summary.Pairs != 5 || summary.Verdict != "UNDERPOWERED" {
			t.Fatalf("five-trial pilot must remain underpowered: %+v", summary)
		}
	}
}

func TestPlanWorkloadRejectsInvalidAndOverflowCounts(t *testing.T) {
	maxInt := int(^uint(0) >> 1)
	for _, trials := range []int{0, -1, maxInt, maxInt / 2} {
		if _, err := PlanWorkload([]Task{{Steps: []string{"two", "three"}}}, trials); err == nil {
			t.Errorf("expected invalid workload rejection for %d trials", trials)
		}
	}
	if got, err := PlanWorkload(nil, 1); err != nil || got != (Workload{}) {
		t.Fatalf("empty workload = %+v, %v", got, err)
	}
}

func TestSelectTasksExactFailClosedAndBatteryOrdered(t *testing.T) {
	tasks := []Task{{ID: "a"}, {ID: "b"}, {ID: "c"}}
	got, err := SelectTasks(tasks, []string{"c", "a"})
	if err != nil || !reflect.DeepEqual(got, []Task{tasks[0], tasks[2]}) {
		t.Fatalf("selection = %+v, %v", got, err)
	}
	got, err = SelectTasks(tasks, nil)
	if err != nil || !reflect.DeepEqual(got, tasks) {
		t.Fatalf("legacy selection = %+v, %v", got, err)
	}
	for _, ids := range [][]string{{"missing"}, {"a", "a"}, {""}, {" a"}, {"a "}, {"a", "missing"}} {
		if got, err := SelectTasks(tasks, ids); err == nil || got != nil {
			t.Errorf("invalid selection %v broadened to %+v: %v", ids, got, err)
		}
	}
}

func TestTaskDefinitionDigestsBindInputsNotRuntimeChecker(t *testing.T) {
	base := Task{ID: "a", Kind: "directive", Artifact: "module", Family: "ladder", Rung: 1,
		RungName: "easy", Relevance: RelOnTopic, Prompt: "prompt", Context: "context",
		Steps: []string{"follow-up"}, CheckDoc: "checker description", Check: func(string) bool { return true }}
	before := TaskDefinitionDigest(base)
	mutations := []func(*Task){
		func(t *Task) { t.ID += "x" }, func(t *Task) { t.Kind += "x" },
		func(t *Task) { t.Artifact += "x" }, func(t *Task) { t.Family += "x" },
		func(t *Task) { t.Rung++ }, func(t *Task) { t.RungName += "x" },
		func(t *Task) { t.Relevance = RelOffTopic }, func(t *Task) { t.Prompt += "x" },
		func(t *Task) { t.Context += "x" }, func(t *Task) { t.Steps = []string{"changed"} },
		func(t *Task) { t.CheckDoc += "x" },
	}
	for i, mutate := range mutations {
		changed := base
		mutate(&changed)
		if TaskDefinitionDigest(changed) == before {
			t.Errorf("mutation %d did not change digest", i)
		}
	}
	changed := base
	changed.Check = func(string) bool { return false }
	if TaskDefinitionDigest(changed) != before {
		t.Fatal("the definition digest must not pretend to bind executable code")
	}
	a, b := Task{ID: "a"}, Task{ID: "b"}
	if TaskDefinitionsDigest([]Task{a, b}) == TaskDefinitionsDigest([]Task{b, a}) {
		t.Fatal("aggregate digest must bind execution order")
	}
	a.Steps = []string{}
	if TaskDefinitionDigest(a) != TaskDefinitionDigest(Task{ID: "a"}) {
		t.Fatal("nil and empty follow-ups have identical semantics")
	}
	// Definition identity must preserve raw source bytes, not silently make
	// different malformed UTF-8 inputs equal via JSON replacement characters.
	a.Prompt = string([]byte{0xff})
	b = a
	b.Prompt = string([]byte{0xfe})
	if TaskDefinitionDigest(a) == TaskDefinitionDigest(b) {
		t.Fatal("different source bytes must not collapse to one definition digest")
	}
}
