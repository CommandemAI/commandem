package main

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/loadout"
	"github.com/CommandemAI/commandem/internal/swarmtemplate"
)

// builtinFixtureLoadouts mirrors the built-in Loadouts the app exports from
// WorkModes.swift (cross-checked by id in TestBuiltinTemplateLoadoutsExistInApp).
var builtinFixtureLoadouts = []loadout.Loadout{
	{ID: "deep-research", Name: "Deep Research", BuiltIn: true, Agent: "claude", Model: "opus", Effort: "high", PermissionMode: "plan", Integrations: []string{"web research"}},
	{ID: "release-review", Name: "Release Review", BuiltIn: true, Agent: "claude", Model: "opus", Effort: "xhigh", PermissionMode: "plan"},
	{ID: "squad-leader", Name: "Squad Leader", BuiltIn: true, Agent: "claude", Model: "opus", Effort: "high", PermissionMode: "plan"},
	{ID: "builder-sonnet", Name: "Builder (Sonnet)", BuiltIn: true, Agent: "claude", Model: "sonnet", Effort: "medium", PermissionMode: "acceptEdits"},
	{ID: "builder-codex", Name: "Builder (Codex)", BuiltIn: true, Agent: "codex", Model: "default", Effort: "medium", PermissionMode: "acceptEdits"},
	{ID: "reviewer-codex", Name: "Reviewer (Codex)", BuiltIn: true, Agent: "codex", Model: "default", Effort: "high", PermissionMode: "plan"},
	{ID: "reviewer-gemini", Name: "Reviewer (Gemini)", BuiltIn: true, Agent: "gemini", Model: "default", Effort: "default", PermissionMode: "plan"},
	{ID: "checker-haiku", Name: "Checker (Haiku)", BuiltIn: true, Agent: "claude", Model: "haiku", Effort: "low", PermissionMode: "plan"},
	{ID: "business-analyst", Name: "Business Analyst", BuiltIn: true, Agent: "claude", Model: "opus", Effort: "high", PermissionMode: "acceptEdits"},
	{ID: "business-writer", Name: "Business Writer", BuiltIn: true, Agent: "claude", Model: "sonnet", Effort: "medium", PermissionMode: "acceptEdits"},
}

var readOnlyLoadoutIDs = map[string]bool{"deep-research": true, "release-review": true, "squad-leader": true, "reviewer-codex": true, "reviewer-gemini": true, "checker-haiku": true}

func builtinPreview(t *testing.T, f templateCLIFixture, b swarmtemplate.Builtin) swarmTemplatePreview {
	t.Helper()
	args := []string{"run", b.Template.Name, "--json", "--param", "repo=Alpha"}
	for k, p := range b.Template.Params {
		if k == "repo" || !p.Required {
			continue
		}
		args = append(args, "--param", k+"=value-for-"+k)
	}
	out := templateCLIOK(t, args...)
	var env struct {
		Plan swarmTemplatePreview `json:"swarm_plan"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatal(err, out)
	}
	return env.Plan
}

func TestBuiltinTemplatesPreviewCleanly(t *testing.T) {
	f := templateCLISetup(t)
	writeTestLoadouts(t, f.support, builtinFixtureLoadouts...)
	byID := map[string]loadout.Loadout{}
	for _, l := range builtinFixtureLoadouts {
		byID[l.ID] = l
	}
	all, err := swarmtemplate.Builtins()
	if err != nil || len(all) != 7 {
		t.Fatal(err, len(all))
	}
	for _, b := range all {
		t.Run(b.Template.Name, func(t *testing.T) {
			plan := builtinPreview(t, f, b)
			if !plan.ExecutionAvailable || len(plan.LoadoutBlockers) != 0 || len(plan.Workers) != len(b.Template.Workers) {
				t.Fatalf("%+v", plan)
			}
			if !plan.Workers[0].Leader || plan.Workers[0].Routing.Role != "super" {
				t.Fatalf("leader must be first: %+v", plan.Workers[0])
			}
			for i, w := range plan.Workers {
				if (i == 0) != w.Leader {
					t.Fatalf("worker %d leader=%v", i+1, w.Leader)
				}
				lv := w.LoadoutApplied
				if lv == nil || lv.ModeNote == "" || len(lv.NotApplied) == 0 || w.Routing.Agent == "" {
					t.Fatalf("worker %d lacks resolved Loadout disclosure: %+v", i+1, w)
				}
				def := b.Template.Workers[i].Loadout
				id := strings.Trim(def, "{} ")
				if _, ok := b.Template.Params[id]; !ok {
					t.Fatalf("worker %d loadout %q is not a parameter", i+1, def)
				}
				want := byID[b.Template.Params[id].Default]
				if lv.ID != want.ID || w.Routing.Agent != want.Agent {
					t.Fatalf("worker %d resolved %+v want %s", i+1, lv, want.ID)
				}
				if readOnlyLoadoutIDs[want.ID] && (!lv.ReadOnly || lv.Mode != "plan") {
					t.Fatalf("read-only role %s resolved to %q", want.ID, lv.Mode)
				}
				if !readOnlyLoadoutIDs[want.ID] && lv.Mode != "acceptEdits" {
					t.Fatalf("worker %d: %s", i+1, lv.Mode)
				}
				// Non-Claude workers always keep a verify requirement.
				if w.Routing.Agent != "claude" && strings.TrimSpace(w.Verify) == "" {
					t.Fatalf("non-Claude worker %d (%s) has no verify", i+1, w.Routing.Agent)
				}
				// Builders (editing roles) always carry a verify command.
				if lv.Mode == "acceptEdits" && strings.TrimSpace(w.Verify) == "" {
					t.Fatalf("builder %d has no verify", i+1)
				}
			}
		})
	}
}

func TestBuiltinNonClaudeBuildersKeepVerify(t *testing.T) {
	f := templateCLISetup(t)
	writeTestLoadouts(t, f.support, builtinFixtureLoadouts...)
	all, _ := swarmtemplate.Builtins()
	for _, b := range all {
		if b.Template.Name != "dev-team" {
			continue
		}
		// Swap the Claude builder for a Codex one: the verify must remain.
		plan := builtinPreviewWith(t, b, "builder_a_loadout=builder-codex")
		if plan.Workers[2].Routing.Agent != "codex" || plan.Workers[2].Verify != "value-for-verify" {
			t.Fatalf("%+v", plan.Workers[2])
		}
	}
	_ = f
}

func builtinPreviewWith(t *testing.T, b swarmtemplate.Builtin, extra ...string) swarmTemplatePreview {
	t.Helper()
	args := []string{"run", b.Template.Name, "--json", "--param", "repo=Alpha"}
	for k, p := range b.Template.Params {
		if k != "repo" && p.Required {
			args = append(args, "--param", k+"=value-for-"+k)
		}
	}
	for _, e := range extra {
		args = append(args, "--param", e)
	}
	var env struct {
		Plan swarmTemplatePreview `json:"swarm_plan"`
	}
	if err := json.Unmarshal([]byte(templateCLIOK(t, args...)), &env); err != nil {
		t.Fatal(err)
	}
	return env.Plan
}

func TestBuiltinBusinessTemplateHasNoNetworkGrants(t *testing.T) {
	f := templateCLISetup(t)
	writeTestLoadouts(t, f.support, builtinFixtureLoadouts...)
	all, _ := swarmtemplate.Builtins()
	for _, b := range all {
		if b.Template.Name != "business-team" {
			continue
		}
		plan := builtinPreview(t, f, b)
		for i, w := range plan.Workers {
			if len(w.LoadoutApplied.Integrations) != 0 {
				t.Fatalf("worker %d has integrations %v", i+1, w.LoadoutApplied.Integrations)
			}
			low := strings.ToLower(w.Task)
			for _, bad := range []string{"curl ", "wget ", "git push", "gh pr", "gh api", "webfetch", "websearch"} {
				if strings.Contains(low, bad) {
					t.Fatalf("worker %d task mentions %q", i+1, bad)
				}
			}
			if !strings.Contains(low, "do not browse the web") && i > 0 {
				t.Fatalf("worker %d task lacks the no-web instruction", i+1)
			}
		}
		raw := string(b.Raw)
		if strings.Contains(raw, "deep-research") || strings.Contains(raw, "allow =") {
			t.Fatal("business template must not use a web-research Loadout or tool grants")
		}
	}
}

func TestBuiltinTemplateLoadoutsExistInApp(t *testing.T) {
	src, err := os.ReadFile("../../menubar/Sources/CommandemMenuBar/WorkModes.swift")
	if err != nil {
		t.Skip("app source not present")
	}
	ids := map[string]bool{}
	for _, m := range regexp.MustCompile(`WorkMode\(id: "([a-z-]+)"`).FindAllStringSubmatch(string(src), -1) {
		ids[m[1]] = true
	}
	all, _ := swarmtemplate.Builtins()
	for _, b := range all {
		for k, p := range b.Template.Params {
			if strings.HasSuffix(k, "_loadout") && !ids[p.Default] {
				t.Errorf("%s: %s default %q is not an app built-in Loadout", b.Template.Name, k, p.Default)
			}
		}
	}
	for _, l := range builtinFixtureLoadouts {
		if !ids[l.ID] {
			t.Errorf("fixture Loadout %q is not in WorkModes.swift", l.ID)
		}
	}
}

func TestBuiltinTemplateCLIListShadowAndRemove(t *testing.T) {
	templateCLISetup(t)
	var env struct {
		Templates []swarmtemplate.Summary `json:"templates"`
	}
	if err := json.Unmarshal([]byte(templateCLIOK(t, "template", "ls", "--json")), &env); err != nil || len(env.Templates) != 7 {
		t.Fatal(err, env)
	}
	for _, r := range env.Templates {
		if !r.Builtin {
			t.Fatalf("%+v", r)
		}
	}
	se := templateCLIFail(t, "template", "rm", "dev-team", "--yes")
	if !strings.Contains(se, "built-in") {
		t.Fatal(se)
	}
	templateCLISave(t, "dev-team", "name='dev-team'\n[[worker]]\nproject='Alpha'\ntask='x'\n")
	out := templateCLIOK(t, "template", "ls")
	if !strings.Contains(out, "shadows built-in") {
		t.Fatal(out)
	}
	templateCLIOK(t, "template", "rm", "dev-team", "--yes")
	if out := templateCLIOK(t, "template", "show", "dev-team"); !strings.Contains(out, "squad leader") {
		t.Fatal("built-in not visible after removing the shadow")
	}
}
