package missiontrailer

import (
	"errors"
	"strings"
	"testing"
)

func TestResolve(t *testing.T) {
	r, err := Resolve(Inputs{Explicit: []string{"Commandem@m-1d38092f"}, Staged: []string{"m-aa1"}})
	if err != nil || strings.Join(r.IDs, ",") != "m-1d38092f,m-aa1" {
		t.Fatalf("explicit+staged: %v %v", r, err)
	}
	r, err = Resolve(Inputs{Squadron: "Commandem@m-1d38092f"})
	if err != nil || r.IDs[0] != "m-1d38092f" || r.Source != "squadron Mission" {
		t.Fatalf("squadron: %v %v", r, err)
	}
	if _, err = Resolve(Inputs{}); !errors.Is(err, ErrNone) {
		t.Fatalf("none: %v", err)
	}
	if _, err = Resolve(Inputs{Explicit: []string{"1273"}}); err == nil || errors.Is(err, ErrNone) {
		t.Fatalf("bad explicit must be a distinct error: %v", err)
	}
}

func TestApply(t *testing.T) {
	got := Apply("fix(x): y\n\nbody\n", []string{"m-1"})
	if got != "fix(x): y\n\nbody\n\nMission: m-1\n" {
		t.Fatalf("append: %q", got)
	}
	got = Apply("fix(x): y\n\nbody\n\nMission: m-1\n", []string{"m-1", "m-2"})
	if got != "fix(x): y\n\nbody\n\nMission: m-1\nMission: m-2\n" {
		t.Fatalf("extend/dedupe: %q", got)
	}
}

func TestRefusalQuotesRuleAndFix(t *testing.T) {
	s := Refusal("Demo", Inputs{}, ErrNone)
	for _, w := range []string{"Pushes need a Mission: trailer", "commandem commit Demo -m", "--mission m-<id>"} {
		if !strings.Contains(s, w) {
			t.Errorf("missing %q in %s", w, s)
		}
	}
}
