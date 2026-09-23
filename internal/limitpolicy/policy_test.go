package limitpolicy

import (
	"github.com/CommandemAI/commandem/internal/support"
	"testing"
)

func TestResolveFieldPrecedenceAndWindow(t *testing.T) {
	yes, no := true, false
	r, err := Resolve(
		support.LimitsConfig{OnExhausted: "failover", WaitMax: "8h", Then: "queue", Notify: &yes, Failover: []string{"account:all"}, Windows: map[string]string{"seven_day": "failover"}},
		support.LimitsConfig{OnExhausted: "wait", WaitMax: "4h", Notify: &no, Failover: []string{"account:project"}, Windows: map[string]string{"five_hour": "wait"}},
		Session{OnExhausted: "stop"},
	)
	if err != nil {
		t.Fatal(err)
	}
	if r.OnExhausted != Stop || r.Sources["on_exhausted"] != "session" {
		t.Fatalf("action/source = %s/%s", r.OnExhausted, r.Sources["on_exhausted"])
	}
	if r.WaitMax != "4h" || r.Sources["wait_max"] != "project" || r.Notify {
		t.Fatalf("field merge = %#v", r)
	}
	if got, src := r.ActionFor(FiveHour); got != Wait || src != "project" {
		t.Fatalf("5h = %s/%s", got, src)
	}
	if got, src := r.ActionFor(SevenDay); got != Failover || src != "all" {
		t.Fatalf("7d = %s/%s", got, src)
	}
	if len(r.Revision) != 71 {
		t.Fatalf("revision = %q", r.Revision)
	}
}

func TestResolveRejectsInvalidPolicy(t *testing.T) {
	_, err := Resolve(support.LimitsConfig{OnExhausted: "guess"}, support.LimitsConfig{}, Session{})
	if err == nil {
		t.Fatal("expected invalid action")
	}
}
