package registry

import "testing"

func TestTaskStateCollapse(t *testing.T) {
	cases := []struct {
		task MissionTask
		want string
	}{
		{MissionTask{}, TaskStatePending},
		{MissionTask{Done: true}, TaskStateDone},
		{MissionTask{State: TaskStateAsk}, TaskStateAsk},
		{MissionTask{State: TaskStateSkip}, TaskStateSkip},
		// Done wins over a stray State (defensive).
		{MissionTask{Done: true, State: TaskStateAsk}, TaskStateDone},
	}
	for _, c := range cases {
		if got := c.task.TaskState(); got != c.want {
			t.Errorf("TaskState(%+v)=%q want %q", c.task, got, c.want)
		}
	}
}

func TestNextTaskStateCycles(t *testing.T) {
	// pending -> done -> ask -> skip -> pending
	seq := []string{TaskStatePending, TaskStateDone, TaskStateAsk, TaskStateSkip, TaskStatePending}
	cur := TaskStatePending
	for i := 1; i < len(seq); i++ {
		cur = NextTaskState(cur)
		if cur != seq[i] {
			t.Fatalf("cycle step %d: got %q want %q", i, cur, seq[i])
		}
	}
	// Unknown -> treated as a click to done.
	if NextTaskState("bogus") != TaskStateDone {
		t.Errorf("NextTaskState(unknown) should be done")
	}
}

func TestSetTaskStateConsistency(t *testing.T) {
	var pt MissionTask
	SetTaskState(&pt, TaskStateAsk)
	if pt.Done || pt.State != TaskStateAsk {
		t.Errorf("ask: got Done=%v State=%q", pt.Done, pt.State)
	}
	SetTaskState(&pt, TaskStateDone)
	if !pt.Done || pt.State != "" {
		t.Errorf("done: got Done=%v State=%q (State must clear)", pt.Done, pt.State)
	}
	SetTaskState(&pt, TaskStatePending)
	if pt.Done || pt.State != "" {
		t.Errorf("pending: got Done=%v State=%q", pt.Done, pt.State)
	}
}
