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

// Behavior pins: one trailer per staged Mission file, plus the explicit one.
func TestResolveOneTrailerPerStagedMission(t *testing.T) {
	r, err := Resolve(Inputs{Explicit: []string{"m-feed01"}, Staged: []string{"m-abc123", "m-bcd234"}})
	if err != nil {
		t.Fatal(err)
	}
	msg := Apply("fix(x): y", r.IDs)
	for _, id := range []string{"m-feed01", "m-abc123", "m-bcd234"} {
		if strings.Count(msg, "Mission: "+id+"\n") != 1 {
			t.Errorf("want exactly one trailer for %s in:\n%s", id, msg)
		}
	}
}

func TestResolveRefusesWithNoSourceAndRefusalHasFix(t *testing.T) {
	_, err := Resolve(Inputs{})
	if !errors.Is(err, ErrNone) {
		t.Fatalf("no explicit, staged or squadron must refuse, got %v", err)
	}
	s := Refusal("Demo", Inputs{}, err)
	if !strings.Contains(s, "--mission m-") || !strings.Contains(s, Rule) {
		t.Fatalf("refusal lacks rule or fix text:\n%s", s)
	}
}
