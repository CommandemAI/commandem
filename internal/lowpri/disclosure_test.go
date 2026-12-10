package lowpri

import (
	"bytes"
	"errors"
	"strings"
	"sync"
	"syscall"
	"testing"
)

func TestDemoteDisclosesRefusalOnce(t *testing.T) {
	t.Setenv("COMMANDEM_NO_DEMOTE", "")
	var once sync.Once
	var out bytes.Buffer
	sets, reads := 0, 0
	set := func() error { sets++; return syscall.Errno(13) }
	current := func() (priorityState, error) {
		reads++
		return priorityState{"nice", 20}, nil
	}
	demote("first sweep", &once, &out, set, current)
	demote("second sweep", &once, &out, set, current)
	got := out.String()
	for _, want := range []string{"first sweep", "request refused", "errno=13", "current_nice=20"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
	if sets != 1 || reads != 1 || strings.Count(got, "\n") != 1 || strings.Contains(got, "runs at background priority") || strings.Contains(got, "second sweep") {
		t.Fatalf("refusal must disclose the first attempt exactly once: sets=%d reads=%d output=%q", sets, reads, got)
	}
}

func TestDemoteDisclosesSuccessWithoutPriorityQuery(t *testing.T) {
	t.Setenv("COMMANDEM_NO_DEMOTE", "")
	var once sync.Once
	var out bytes.Buffer
	sets := 0
	set := func() error { sets++; return nil }
	current := func() (priorityState, error) {
		t.Fatal("successful demotion queried priority")
		return priorityState{}, nil
	}
	demote("test sweep", &once, &out, set, current)
	demote("again", &once, &out, set, current)
	if sets != 1 || strings.Count(out.String(), "runs at background priority") != 1 || strings.Contains(out.String(), "refused") {
		t.Fatalf("success disclosure changed: sets=%d output=%q", sets, out.String())
	}
}

func TestDemoteOptOutDoesNotAttemptOrConsumeOnce(t *testing.T) {
	var once sync.Once
	var out bytes.Buffer
	sets := 0
	set := func() error { sets++; return nil }
	current := func() (priorityState, error) { t.Fatal("opt-out queried priority"); return priorityState{}, nil }
	t.Setenv("COMMANDEM_NO_DEMOTE", "1")
	demote("disabled", &once, &out, set, current)
	if sets != 0 || out.Len() != 0 {
		t.Fatalf("opt-out attempted demotion: sets=%d output=%q", sets, out.String())
	}
	t.Setenv("COMMANDEM_NO_DEMOTE", "")
	demote("enabled", &once, &out, set, current)
	if sets != 1 || !strings.Contains(out.String(), "enabled runs at background priority") {
		t.Fatalf("opt-out consumed once: sets=%d output=%q", sets, out.String())
	}
}

func TestDemoteDisclosesUnknownPriorityAndError(t *testing.T) {
	t.Setenv("COMMANDEM_NO_DEMOTE", "")
	var once sync.Once
	var out bytes.Buffer
	demote("test sweep", &once, &out, func() error { return errors.New("setter refused") }, func() (priorityState, error) {
		return priorityState{"priority_class", 0}, errors.New("query refused")
	})
	got := out.String()
	for _, want := range []string{"errno=unknown", "setter refused", "current_priority_class=unknown", "query refused"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
	if strings.Contains(got, "current_priority_class=0") || strings.Contains(got, "current_nice") {
		t.Fatalf("invented priority: %q", got)
	}
}

func TestDemoteQuietSilentOnSuccessDisclosesRefusal(t *testing.T) {
	t.Setenv("COMMANDEM_NO_DEMOTE", "")
	current := func() (priorityState, error) { return priorityState{"nice", 20}, nil }
	var once sync.Once
	var out bytes.Buffer
	sets := 0
	demoteQuiet("scan", true, &once, &out, func() error { sets++; return nil }, current)
	if sets != 1 || out.Len() != 0 {
		t.Fatalf("quiet success must demote and print nothing: sets=%d out=%q", sets, out.String())
	}
	var once2 sync.Once
	var out2 bytes.Buffer
	demoteQuiet("scan", true, &once2, &out2, func() error { return syscall.Errno(13) }, current)
	if !strings.Contains(out2.String(), "request refused") {
		t.Fatalf("a refusal must still be disclosed: %q", out2.String())
	}
}
