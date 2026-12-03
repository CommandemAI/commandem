package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/modelpool"
	"github.com/CommandemAI/commandem/internal/usagefleet"
)

func TestAntigravityTierUsesOnlyFreshNamedCatalog(t *testing.T) {
	f := templateCLISetup(t)
	bin, calls := filepath.Join(f.root, "agy"), filepath.Join(f.root, "catalog-calls")
	script := "#!/bin/sh\nprintf '%s\\n' \"$HOME\" >> \"$AGY_CATALOG_CALLS\"\n" +
		"if [ \"$#\" -ne 1 ] || [ \"$1\" != models ]; then exit 91; fi\n" +
		"if [ \"$AGY_CATALOG_SIGNED_OUT\" = 1 ]; then echo 'Please sign in to continue' >&2; exit 1; fi\n" +
		"printf '%b' \"$AGY_CATALOG_MODELS\"\n"
	if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_ANTIGRAVITY_BIN", bin)
	t.Setenv("AGY_CATALOG_CALLS", calls)
	t.Setenv("AGY_CATALOG_SIGNED_OUT", "0")
	t.Setenv("AGY_CATALOG_MODELS", "gemini-4-carbon\\tCarbon\\ngemini-4-neon\\tNeon\\ngemini-4-hydrogen\\tHydrogen\\n")
	p, err := agentaccount.Add("antigravity", "work")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := agentaccount.Add("antigravity", "other"); err != nil {
		t.Fatal(err)
	}

	considered := func(tier string, now time.Time) []modelpool.Considered {
		t.Helper()
		return modelpool.Pick(tier, swarmTemplatePoolInputs(now)).Considered
	}
	assertTier := func(tier, want string, now time.Time) {
		t.Helper()
		var found []modelpool.Candidate
		for _, c := range considered(tier, now) {
			if c.Candidate.Agent == "antigravity" {
				found = append(found, c.Candidate)
			}
		}
		if want == "" && len(found) == 0 ||
			want != "" && len(found) == 1 && found[0].Account == p.Name && found[0].Model == want {
			return
		}
		t.Fatalf("%s: got Antigravity candidates %+v, want only %q for %q", tier, found, want, p.Name)
	}
	assertTier("worker", "", time.Now())
	if code, _, stderr := runModelAgentWithAccount(t, p); code != 0 {
		t.Fatalf("named catalog: exit %d: %s", code, stderr)
	}
	now := time.Now()
	assertTier("super", "gemini-4-carbon", now)
	assertTier("research", "gemini-4-carbon", now)
	assertTier("worker", "gemini-4-neon", now)
	assertTier("trivial", "gemini-4-hydrogen", now)
	in := swarmTemplatePoolInputs(now)
	in.Rows = []usagefleet.Row{
		tierRow(now, "claude", "default", "5h", 75),
		tierRow(now, "antigravity", p.Name, "5h", 10),
	}
	if choice := modelpool.Pick("worker", in); !choice.Picked || choice.Agent != "antigravity" ||
		choice.Account != p.Name || choice.Model != "gemini-4-neon" {
		t.Fatalf("expected eligible Neon route with highest headroom: %+v", choice)
	}
	assertTier("worker", "", now.Add(time.Hour))
	assertTier("worker", "", now.Add(-time.Hour))
	plan := tierPreview(t, "agy-catalog", "name='agy-catalog'\n[routing]\ntier='worker'\n[[worker]]\nproject='Alpha'\ntask='one'\n")
	if choice := plan.Workers[0].PoolChoice; choice == nil || !slices.ContainsFunc(choice.Considered, func(c modelpool.Considered) bool {
		return c.Candidate.Agent == "antigravity" && c.Candidate.Account == p.Name && c.Candidate.Model == "gemini-4-neon"
	}) {
		t.Fatalf("normal preview missed the verified candidate: %+v", choice)
	}
	if code, out := execVerb(t, "usage", "--fleet", "--cached", "--json"); code != 0 {
		t.Fatalf("cached fleet usage: exit %d: %s", code, out)
	}
	b, err := os.ReadFile(calls)
	if err != nil || strings.TrimSpace(string(b)) != p.Home {
		t.Fatalf("passive routing or --cached reprobed agy: %q, %v", b, err)
	}

	t.Setenv("AGY_CATALOG_MODELS", "gemini-4-hydrogen\\tHydrogen\\n")
	if code, _, stderr := runModelAgentWithAccount(t, p); code != 0 {
		t.Fatalf("replacement catalog: exit %d: %s", code, stderr)
	}
	assertTier("super", "", time.Now())
	assertTier("worker", "gemini-4-hydrogen", time.Now())
	t.Setenv("AGY_CATALOG_MODELS", "")
	if code, _, stderr := runModelAgentWithAccount(t, p); code != 0 {
		t.Fatalf("recognized empty catalog changed model command exit: %d: %s", code, stderr)
	}
	assertTier("worker", "", time.Now())
	t.Setenv("AGY_CATALOG_MODELS", "gemini-4-hydrogen\\tHydrogen\\n")
	if code, _, stderr := runModelAgentWithAccount(t, p); code != 0 {
		t.Fatalf("restored catalog: exit %d: %s", code, stderr)
	}
	assertTier("worker", "gemini-4-hydrogen", time.Now())
	t.Setenv("AGY_CATALOG_SIGNED_OUT", "1")
	if code, _, _ := runModelAgentWithAccount(t, p); code == 0 {
		t.Fatal("signed-out catalog returned success")
	}
	assertTier("worker", "", time.Now())
}

func TestAntigravityTierRoutesEffortSuffixedCatalog(t *testing.T) {
	f := templateCLISetup(t)
	bin := filepath.Join(f.root, "agy")
	script := "#!/bin/sh\n" +
		"if [ \"$#\" -ne 1 ] || [ \"$1\" != models ]; then exit 91; fi\n" +
		"printf '%b' \"$AGY_CATALOG_MODELS\"\n"
	if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_ANTIGRAVITY_BIN", bin)
	t.Setenv("AGY_CATALOG_MODELS",
		"gemini-4-carbon-high\\tGemini 4 Carbon (High)\\n"+
			"gemini-4-carbon-medium\\tGemini 4 Carbon (Medium)\\n"+
			"gemini-4-neon-medium\\tGemini 4 Neon (Medium)\\n"+
			"gemini-4-hydrogen-medium\\tGemini 4 Hydrogen (Medium)\\n"+
			"gemini-4-hydrogen-low\\tGemini 4 Hydrogen (Low)\\n"+
			"claude-opus-5-5-high\\tClaude Opus 5.5 (High)\\n")
	p, err := agentaccount.Add("antigravity", "work")
	if err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := runModelAgentWithAccount(t, p); code != 0 {
		t.Fatalf("named catalog: exit %d: %s", code, stderr)
	}
	now := time.Now()
	for _, tc := range []struct {
		tier string
		want string
	}{
		{"super", "gemini-4-carbon-high"},
		{"research", "gemini-4-carbon-high"},
		{"worker", "gemini-4-neon-medium"},
		{"trivial", "gemini-4-hydrogen-low"},
	} {
		var found []modelpool.Candidate
		for _, c := range modelpool.Pick(tc.tier, swarmTemplatePoolInputs(now)).Considered {
			if c.Candidate.Agent == "antigravity" {
				found = append(found, c.Candidate)
			}
		}
		if len(found) != 1 || found[0].Account != p.Name || found[0].Model != tc.want {
			t.Fatalf("%s: got Antigravity candidates %+v, want only %q for %q", tc.tier, found, tc.want, p.Name)
		}
	}
}
