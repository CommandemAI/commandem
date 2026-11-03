package agentdef

import (
	"math/rand"
	"reflect"
	"strings"
	"testing"
)

func unhon(a Applied, field string) (UnhonouredField, bool) {
	for _, u := range a.Unhonoured {
		if u.Field == field {
			return u, true
		}
	}
	return UnhonouredField{}, false
}

func hon(a Applied, field string) bool {
	for _, h := range a.Honoured {
		if h == field || strings.HasPrefix(h, field+" ") {
			return true
		}
	}
	return false
}

func baseDef() *Definition {
	d := New("Probe")
	d.Permissions.Mode = PermissionEdit
	return &d
}

// Table over the five engines, mirroring design section 4.2.
func TestProjectTable(t *testing.T) {
	type tc struct {
		name   string
		engine string
		mut    func(d *Definition)
		ctx    ProjectContext
		check  func(t *testing.T, a Applied)
	}
	safety := func(field string) func(t *testing.T, a Applied) {
		return func(t *testing.T, a Applied) {
			t.Helper()
			u, ok := unhon(a, field)
			if !ok || u.Class != ClassSafety || u.Reason == "" {
				t.Fatalf("want %s unhonoured safety with reason, got %+v", field, a.Unhonoured)
			}
			if hon(a, field) {
				t.Fatalf("%s must not also be honoured: %v", field, a.Honoured)
			}
		}
	}
	quality := func(field string) func(t *testing.T, a Applied) {
		return func(t *testing.T, a Applied) {
			t.Helper()
			u, ok := unhon(a, field)
			if !ok || u.Class != ClassQuality {
				t.Fatalf("want %s unhonoured quality, got %+v", field, a.Unhonoured)
			}
		}
	}
	honoured := func(field string) func(t *testing.T, a Applied) {
		return func(t *testing.T, a Applied) {
			t.Helper()
			if !hon(a, field) {
				t.Fatalf("want %s honoured, got %v (unhonoured %+v)", field, a.Honoured, a.Unhonoured)
			}
		}
	}
	engines := []string{"claude", "codex", "gemini", "antigravity", "local"}
	var cases []tc
	for _, e := range engines {
		e := e
		cases = append(cases,
			tc{name: e + "/allow_web", engine: e, mut: func(d *Definition) { d.Permissions.AllowWeb = true }, check: safety("permissions.allow_web")},
			tc{name: e + "/mode ask", engine: e, mut: func(d *Definition) { d.Permissions.Mode = PermissionAsk }, check: func(t *testing.T, a Applied) {
				safety("permissions.mode")(t, a)
				u, _ := unhon(a, "permissions.mode")
				if !strings.Contains(u.Reason, "edit") {
					t.Fatalf("ask reason must carry the fix text naming edit: %q", u.Reason)
				}
			}},
			tc{name: e + "/mode plan", engine: e, mut: func(d *Definition) { d.Permissions.Mode = PermissionPlan }, check: safety("permissions.mode")},
			tc{name: e + "/tools.allow", engine: e, mut: func(d *Definition) { d.Tools.Allow = []string{"read", "Bash(go test:*)"} }, check: safety("tools.allow")},
			tc{name: e + "/mcp", engine: e, mut: func(d *Definition) { d.MCPServers = []MCPServer{{Name: "x", URL: "https://x"}} }, check: safety("mcp_servers")},
			tc{name: e + "/subagents", engine: e, mut: func(d *Definition) { d.Multiagent = &Multiagent{Subagents: &AgentGroup{Enabled: true}} }, check: safety("multiagent.subagents")},
			tc{name: e + "/speed", engine: e, mut: func(d *Definition) { d.Model.Speed = "fast" }, check: quality("model.speed")},
			tc{name: e + "/geo", engine: e, mut: func(d *Definition) { d.Model.InferenceGeo = "us" }, check: quality("model.inference_geo")},
			tc{name: e + "/skills", engine: e, mut: func(d *Definition) { d.Skills = []string{"s"} }, check: quality("skills")},
			tc{name: e + "/gate", engine: e, mut: func(d *Definition) { d.Properties.Outcome = &Outcome{Goal: "g", Gate: "g.json"} }, check: quality("properties.outcome.gate")},
			tc{name: e + "/system", engine: e, mut: func(d *Definition) { d.System = "be careful" }, check: honoured("system")},
		)
	}
	// mode edit: honoured where the floor is verified, refused elsewhere.
	for _, e := range []string{"claude", "codex", "gemini"} {
		cases = append(cases, tc{name: e + "/mode edit", engine: e, mut: func(d *Definition) {}, check: honoured("permissions.mode")})
	}
	for _, e := range []string{"antigravity", "local"} {
		cases = append(cases, tc{name: e + "/mode edit refused", engine: e, mut: func(d *Definition) {}, check: safety("permissions.mode")})
	}
	// effort per engine.
	cases = append(cases,
		tc{name: "claude/effort", engine: "claude", mut: func(d *Definition) { d.Model.Effort = "max" }, check: honoured("model.effort")},
		tc{name: "codex/effort", engine: "codex", mut: func(d *Definition) { d.Model.Effort = "high" }, check: honoured("model.effort")},
		tc{name: "gemini/effort", engine: "gemini", mut: func(d *Definition) { d.Model.Effort = "high" }, check: quality("model.effort")},
		tc{name: "local/effort", engine: "local", mut: func(d *Definition) { d.Model.Effort = "high" }, check: quality("model.effort")},
		tc{name: "antigravity/effort high", engine: "antigravity", mut: func(d *Definition) { d.Model.Effort = "high" }, check: honoured("model.effort")},
		tc{name: "antigravity/effort max", engine: "antigravity", mut: func(d *Definition) { d.Model.Effort = "max" }, check: quality("model.effort")},
		tc{name: "claude/model", engine: "claude", mut: func(d *Definition) { d.Model.ID = "claude-sonnet-5-5" }, check: func(t *testing.T, a Applied) {
			honoured("model.id")(t, a)
			if a.Model != "claude-sonnet-5-5" {
				t.Fatalf("model %q", a.Model)
			}
		}},
		tc{name: "codex/claude-shaped model refused", engine: "codex", mut: func(d *Definition) { d.Model.ID = "claude-sonnet-5-5" }, check: func(t *testing.T, a Applied) {
			if a.Conflict == "" {
				t.Fatalf("claude-shaped model on codex must set Conflict")
			}
		}},
		tc{name: "codex/model", engine: "codex", mut: func(d *Definition) { d.Model.ID = "gpt-5-codex" }, check: honoured("model.id")},
	)
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			d := baseDef()
			c.mut(d)
			a := Project(d, c.engine, c.ctx)
			if a.Conflict != "" && !strings.Contains(c.name, "refused") {
				t.Fatalf("unexpected conflict %q", a.Conflict)
			}
			if a.Engine != c.engine {
				t.Fatalf("engine %q", a.Engine)
			}
			c.check(t, a)
		})
	}
}

func TestProjectEngineConflictAndOverrides(t *testing.T) {
	d := baseDef()
	d.Routing.Engine = EngineCodex
	if a := Project(d, "claude", ProjectContext{ExplicitAgent: "claude"}); a.Conflict == "" || !strings.Contains(a.Conflict, "codex") || !strings.Contains(a.Conflict, "claude") {
		t.Fatalf("explicit engine vs definition engine must conflict naming both: %q", a.Conflict)
	}
	if a := Project(d, "codex", ProjectContext{ExplicitAgent: "codex"}); a.Conflict != "" {
		t.Fatalf("same engine must not conflict: %q", a.Conflict)
	}
	// same-engine model/effort overrides allowed and shown.
	d2 := baseDef()
	d2.Routing.Engine = EngineClaude
	d2.Model.ID = "claude-opus-5"
	d2.Model.Effort = "low"
	a := Project(d2, "claude", ProjectContext{ExplicitAgent: "claude", ExplicitModel: "claude-haiku-5", ExplicitEffort: "high"})
	if a.Conflict != "" || a.Model != "claude-haiku-5" || a.Effort != "high" {
		t.Fatalf("override not applied: %+v", a)
	}
	joined := strings.Join(a.Honoured, "|")
	if !strings.Contains(joined, "overridden") {
		t.Fatalf("override must be shown in Honoured: %v", a.Honoured)
	}
	// unknown engine (goose, grok) has no row: refused.
	for _, e := range []string{"goose", "grok", ""} {
		if a := Project(baseDef(), e, ProjectContext{}); a.Conflict == "" {
			t.Fatalf("engine %q must be refused", e)
		}
	}
	if a := Project(nil, "claude", ProjectContext{}); a.Conflict == "" {
		t.Fatalf("nil definition must be refused")
	}
}

// Section 5.1: Applied has no channel that can express a removal from the
// deny floor or a web lift, for any input, including definitions Validate
// rejects.
func TestProjectCannotExpressFloorRemovalOrWebLift(t *testing.T) {
	// Role/Account reviewed 2026-11-03: plain strings naming a role and a
	// Profile; neither can carry a deny-set change or a web lift.
	allowed := map[string]bool{"Engine": true, "Model": true, "Effort": true, "Role": true, "Account": true, "Honoured": true, "Unhonoured": true, "Conflict": true}
	at := reflect.TypeOf(Applied{})
	for i := 0; i < at.NumField(); i++ {
		if !allowed[at.Field(i).Name] {
			t.Fatalf("Applied gained field %s: any new field needs the 5.1 review (it could carry a deny-set change)", at.Field(i).Name)
		}
	}
	okHonoured := map[string]bool{"system": true, "model.id": true, "model.effort": true, "permissions.mode": true, "routing.role": true, "routing.account": true, "routing.engine": true}
	rng := rand.New(rand.NewSource(7))
	pick := func(xs ...string) string { return xs[rng.Intn(len(xs))] }
	tools := []string{"read", "bash", "web_fetch", "web_search", "Bash(git push:*)", "Bash(curl:*)", "Bash(ssh:*)", "WebFetch", "Bash(rm -rf:*)", "bogus", ""}
	engines := []string{"claude", "codex", "gemini", "antigravity", "local", "goose", "grok", "", "CLAUDE"}
	for i := 0; i < 5000; i++ {
		nd := New("p")
		d := &nd
		d.Permissions.Mode = PermissionMode(pick("plan", "ask", "edit", "", "bypass", "yolo"))
		d.Permissions.Policy = pick("fleet", "none", "", "off")
		d.Permissions.AllowWeb = rng.Intn(2) == 0
		for n := rng.Intn(4); n > 0; n-- {
			d.Tools.Allow = append(d.Tools.Allow, pick(tools...))
		}
		if rng.Intn(3) == 0 {
			d.MCPServers = []MCPServer{{Name: "m", URL: "u"}}
		}
		if rng.Intn(3) == 0 {
			d.Multiagent = &Multiagent{Subagents: &AgentGroup{Enabled: rng.Intn(2) == 0, Agents: []AgentRef{{Slug: "x"}}}}
		}
		d.Routing.Engine = Engine(pick(engines...))
		d.Model.ID = pick("", "claude-opus-5", "gpt-5", "gemini-3")
		d.Model.Effort = pick("", "low", "max", "bogus")
		before := *d
		beforeTools := append([]string(nil), d.Tools.Allow...)
		engine := pick(engines...)
		ctx := ProjectContext{ExplicitAgent: pick("", engine, "codex"), ExplicitModel: pick("", "m"), ExplicitEffort: pick("", "high")}
		a := Project(d, engine, ctx)
		if !reflect.DeepEqual(before.Tools.Allow, beforeTools) || before.Permissions != d.Permissions {
			t.Fatalf("Project mutated its input")
		}
		if !reflect.DeepEqual(a, Project(d, engine, ctx)) {
			t.Fatalf("Project is not deterministic")
		}
		if a.Conflict != "" {
			continue
		}
		for _, h := range a.Honoured {
			name := strings.Fields(h)[0]
			if !okHonoured[name] {
				t.Fatalf("honoured entry %q is outside the allowlist (iter %d, def %+v)", h, i, d)
			}
		}
		// Web lift: never honoured, always flagged, on every engine.
		if d.Permissions.AllowWeb {
			if u, ok := unhon(a, "permissions.allow_web"); !ok || u.Class != ClassSafety {
				t.Fatalf("allow_web must be an unhonoured safety field: %+v", a)
			}
		}
		// A tools.allow list (including floor-lifting entries) is never honoured.
		if len(d.Tools.Allow) > 0 {
			if u, ok := unhon(a, "tools.allow"); !ok || u.Class != ClassSafety {
				t.Fatalf("tools.allow must be an unhonoured safety field: %+v", a)
			}
		}
		// Nothing but mode edit may ever be honoured among restrictive/lifting fields.
		if hon(a, "permissions.mode") && d.Permissions.Mode != PermissionEdit {
			t.Fatalf("only mode=edit may be honoured, got %q", d.Permissions.Mode)
		}
		for _, s := range append(append([]string{}, a.Honoured...), a.Model, a.Effort, a.Engine) {
			l := strings.ToLower(s)
			if strings.Contains(l, "allow_web") || strings.Contains(l, "webfetch") || strings.Contains(l, "disallowed") {
				t.Fatalf("output %q mentions a web lift or deny channel", s)
			}
		}
	}
}

// Review items 2, 5, 8.
func TestProjectReviewFollowups(t *testing.T) {
	d := baseDef()
	d.Routing.Role = "auditor"
	d.Routing.Account = "work"
	a := Project(d, "claude", ProjectContext{})
	if a.Role != "auditor" || a.Account != "work" {
		t.Fatalf("Applied must carry role/account: %+v", a)
	}
	for field, mut := range map[string]func(*Definition){
		"properties.schedule":     func(d *Definition) { d.Properties.Schedule = &Schedule{Cron: "* * * * *", Mode: "x"} },
		"properties.artifact":     func(d *Definition) { d.Properties.Artifact = &Artifact{Kind: "file", Path: "a"} },
		"properties.outcome.goal": func(d *Definition) { d.Properties.Outcome = &Outcome{Goal: "ship"} },
	} {
		d := baseDef()
		mut(d)
		if u, ok := unhon(Project(d, "claude", ProjectContext{}), field); !ok || u.Class != ClassQuality {
			t.Fatalf("%s must be quality unhonoured", field)
		}
	}
	d = baseDef()
	d.Permissions.Mode = ""
	if u, ok := unhon(Project(d, "claude", ProjectContext{}), "permissions.mode"); !ok || u.Class != ClassSafety || !strings.Contains(u.Reason, "Fix:") {
		t.Fatalf("empty mode must behave like ask: %+v", u)
	}
	for effort, want := range map[string]bool{"minimal": true, "low": true, "high": true, "xhigh": false, "max": false, "ultra": false} {
		d := baseDef()
		d.Model.Effort = effort
		a := Project(d, "codex", ProjectContext{})
		if hon(a, "model.effort") != want {
			t.Fatalf("codex effort %q honoured=%v want %v", effort, !want, want)
		}
	}
}
