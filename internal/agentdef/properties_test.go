package agentdef

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"

	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/triggers"
)

func scheduledDef(t *testing.T) Definition {
	t.Helper()
	d := New("Stack monitor")
	d.Properties.Schedule = &Schedule{Cron: "@weekly", Mode: "stage"}
	return d
}

func TestRenderScheduleBasicRoundTrip(t *testing.T) {
	def := scheduledDef(t)
	def.Properties.Outcome = &Outcome{Goal: "Report what changed upstream this week."}
	def.Routing.Account = "console"

	data, rule, err := RenderSchedule(def, "Commandem")
	if err != nil {
		t.Fatalf("RenderSchedule: %v", err)
	}
	if rule.Do != string(triggers.ActionEnqueue) {
		t.Fatalf("Do = %q, want enqueue", rule.Do)
	}
	if rule.Task != "Report what changed upstream this week." {
		t.Fatalf("Task = %q, want the outcome goal", rule.Task)
	}
	if rule.Profile != "console" {
		t.Fatalf("Profile = %q, want console", rule.Profile)
	}
	if rule.Project != "Commandem" {
		t.Fatalf("Project = %q, want Commandem", rule.Project)
	}
	if rule.Schedule != "@weekly" {
		t.Fatalf("Schedule = %q, want @weekly", rule.Schedule)
	}
	if rule.Name != ScheduleRuleName(def.Slug) {
		t.Fatalf("Name = %q, want %q", rule.Name, ScheduleRuleName(def.Slug))
	}

	// Decode through the REAL triggers TOML shape -- not a reflection of our
	// own struct, the actual format triggers.Load parses.
	var cfg triggers.Config
	if _, err := toml.Decode(string(data), &cfg); err != nil {
		t.Fatalf("decode rendered TOML: %v\n%s", err, data)
	}
	if len(cfg.Rules) != 1 {
		t.Fatalf("decoded %d rules, want 1", len(cfg.Rules))
	}
	if cfg.Rules[0].Do != "enqueue" {
		t.Fatalf("decoded Do = %q, want enqueue", cfg.Rules[0].Do)
	}
	if cfg.Rules[0].Task == "" {
		t.Fatal("decoded Task is empty; an enqueue rule needs one")
	}
}

// TestRenderScheduleTaskFallback exercises the goal -> description -> name ->
// generic fallback chain so a Recurring agent with no outcome property still
// stages a non-empty task (a required field for triggers' enqueue action).
func TestRenderScheduleTaskFallback(t *testing.T) {
	tests := []struct {
		name string
		edit func(*Definition)
		want string
	}{
		{"goal wins", func(d *Definition) {
			d.Properties.Outcome = &Outcome{Goal: "Goal text"}
			d.Description = "Description text"
		}, "Goal text"},
		{"description when no outcome", func(d *Definition) {
			d.Description = "Description text"
		}, "Description text"},
		{"name when nothing else", func(d *Definition) {
			d.Name = "Stack monitor"
			d.Description = ""
		}, "Stack monitor"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			def := scheduledDef(t)
			def.Description = ""
			tt.edit(&def)
			_, rule, err := RenderSchedule(def, "proj")
			if err != nil {
				t.Fatalf("RenderSchedule: %v", err)
			}
			if rule.Task != tt.want {
				t.Fatalf("Task = %q, want %q", rule.Task, tt.want)
			}
		})
	}
}

func TestRenderScheduleRequiresStageMode(t *testing.T) {
	for _, mode := range []string{"execute", "run", "", "Stage", "STAGE", " stage", "stage "} {
		def := scheduledDef(t)
		def.Properties.Schedule.Mode = mode
		data, _, err := RenderSchedule(def, "proj")
		if err == nil {
			t.Fatalf("mode %q: expected refusal, got data=%q", mode, data)
		}
		if data != nil {
			t.Fatalf("mode %q: refusal must not also emit bytes", mode)
		}
	}
}

func TestRenderScheduleRequiresParseableCron(t *testing.T) {
	for _, cron := range []string{"", "not a cron", "* * * * * *", "60 0 * * *", "do=\"execute\""} {
		def := scheduledDef(t)
		def.Properties.Schedule.Cron = cron
		if _, _, err := RenderSchedule(def, "proj"); err == nil {
			t.Fatalf("cron %q: expected refusal", cron)
		}
	}
}

func TestRenderScheduleNoSchedulePropertyRefused(t *testing.T) {
	def := New("Blank")
	if _, _, err := RenderSchedule(def, "proj"); err == nil {
		t.Fatal("expected refusal when Properties.Schedule is nil")
	}
}

// TestRenderScheduleNeverProducesAnExecuteShapedAction is the T3 acceptance
// gate: no input, however adversarial, may cause the rendered rule's Do to
// be anything other than "enqueue". It feeds TOML-metacharacter payloads
// into every string field RenderSchedule reads from the definition/project,
// decodes the OUTPUT BYTES with the real TOML decoder (not just inspecting
// the in-memory struct, since a string-formatting bug would only show up in
// the serialized bytes), and asserts exactly one rule with Do=="enqueue".
//
// The original missing-file compile failure did not qualify this invariant.
// A compiled control that changes only Rule.Do from enqueue to execute
// fails all 50 payload cases while the stage-mode refusal control passes;
// the restored constant passes all payload cases. No trigger is executed.
func TestRenderScheduleNeverProducesAnExecuteShapedAction(t *testing.T) {
	adversarial := []string{
		"",
		`"
do = "execute"
#`,
		"\n[[rule]]\nname = \"evil\"\ndo = \"execute\"\ntask = \"x\"\n",
		`do = "execute"`,
		"a\"\"\"\ndo = \"execute\"\n\"\"\"b",
		"'''\ndo = \"execute\"\n'''",
		`\n\r\t"'''"""`,
		strings.Repeat("x\"do=\"execute\"\n", 50),
		"日本語 \"do\" = \"execute\" 🚀",
		"line1\nline2\r\nline3",
	}
	for _, payload := range adversarial {
		for _, field := range []string{"goal", "description", "name", "profile", "project"} {
			t.Run(field+"/"+shortLabel(payload), func(t *testing.T) {
				def := scheduledDef(t)
				project := "proj"
				switch field {
				case "goal":
					def.Properties.Outcome = &Outcome{Goal: nonEmptyOr(payload, "x")}
				case "description":
					def.Description = payload
				case "name":
					def.Name = nonEmptyOr(payload, "x")
				case "profile":
					def.Routing.Account = payload
				case "project":
					project = nonEmptyOr(payload, "x")
				}
				data, rule, err := RenderSchedule(def, project)
				if err != nil {
					// A refusal is also an acceptable outcome (fails closed);
					// what must never happen is a successful render that
					// smuggles a different action through.
					return
				}
				if rule.Do != "enqueue" {
					t.Fatalf("in-memory Do = %q, want enqueue (payload %q in %s)", rule.Do, payload, field)
				}
				var cfg triggers.Config
				if _, decErr := toml.Decode(string(data), &cfg); decErr != nil {
					t.Fatalf("rendered bytes do not parse as TOML: %v\n%s", decErr, data)
				}
				if len(cfg.Rules) != 1 {
					t.Fatalf("decoded %d rules (payload %q in %s), want exactly 1 -- possible injection\n%s", len(cfg.Rules), payload, field, data)
				}
				if cfg.Rules[0].Do != "enqueue" {
					t.Fatalf("decoded Do = %q (payload %q in %s), want enqueue -- injection succeeded\n%s", cfg.Rules[0].Do, payload, field, data)
				}
			})
		}
	}
}

func nonEmptyOr(s, fallback string) string {
	if strings.TrimSpace(s) == "" {
		return fallback
	}
	return s
}

func shortLabel(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' {
			return '_'
		}
		return r
	}, s)
	if len(s) > 24 {
		s = s[:24]
	}
	if s == "" {
		return "empty"
	}
	return s
}

// TestRenderScheduleRealTriggersLoadRoundTrip proves the rendered bytes are
// accepted by the REAL triggers.Load pipeline (its own validate(), not a
// reimplementation of it here), including its enqueue-needs-a-task and
// schedule-is-mutually-exclusive-with-event checks.
func TestRenderScheduleRealTriggersLoadRoundTrip(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	t.Setenv("HOME", home)

	def := scheduledDef(t)
	def.Properties.Outcome = &Outcome{Goal: "Weekly upstream report, with a \"quoted\" and a\nnewline."}
	def.Routing.Account = "console"

	data, _, err := RenderSchedule(def, "Commandem")
	if err != nil {
		t.Fatalf("RenderSchedule: %v", err)
	}
	triggersPath := triggers.Path()
	if triggersPath == "" {
		t.Fatal("triggers.Path() resolved empty under an isolated COMMANDEM_HOME")
	}
	if err := os.WriteFile(triggersPath, data, 0o644); err != nil {
		t.Fatalf("write triggers.toml: %v", err)
	}
	cfg, err := triggers.Load()
	if err != nil {
		t.Fatalf("triggers.Load rejected the rendered rule: %v\n%s", err, data)
	}
	if len(cfg.Rules) != 1 {
		t.Fatalf("loaded %d rules, want 1", len(cfg.Rules))
	}
	if cfg.Rules[0].Do != "enqueue" {
		t.Fatalf("loaded Do = %q, want enqueue", cfg.Rules[0].Do)
	}
	if !strings.Contains(cfg.Rules[0].Task, "quoted") {
		t.Fatalf("loaded Task lost the goal text: %q", cfg.Rules[0].Task)
	}
}

// ---- outcome / gate contract ----

func outcomeDef(t *testing.T) Definition {
	t.Helper()
	d := New("Deep researcher")
	d.Properties.Outcome = &Outcome{Goal: "Produce a cited research report answering the question."}
	return d
}

func TestRenderOutcomeGateValidatesViaRealGateValidator(t *testing.T) {
	def := outcomeDef(t)
	data, relPath, err := RenderOutcomeGate(def, "Commandem")
	if err != nil {
		t.Fatalf("RenderOutcomeGate: %v", err)
	}
	if relPath != gatecontract.ProjectGateDirectory+"/"+def.Slug+".json" {
		t.Fatalf("relPath = %q, want the conventional default", relPath)
	}

	// Round-trip through the exact path commandem gate validate takes:
	// write to disk, gatecontract.Load (DecodeContract), then
	// gatecontract.ValidateContract -- "the real gate validator".
	dir := t.TempDir()
	path := filepath.Join(dir, "gate.json")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("write gate file: %v", err)
	}
	contract, err := gatecontract.Load(path)
	if err != nil {
		t.Fatalf("gatecontract.Load: %v\n%s", err, data)
	}
	if issues := gatecontract.ValidateContract(contract); len(issues) != 0 {
		t.Fatalf("ValidateContract found issues: %v\n%s", issues, data)
	}
	if contract.Project != "Commandem" {
		t.Fatalf("Project = %q, want Commandem", contract.Project)
	}
	if contract.Goal != def.Properties.Outcome.Goal {
		t.Fatalf("Goal = %q, want the outcome goal", contract.Goal)
	}
	if contract.Provenance.Reviewed {
		t.Fatal("a freshly rendered gate must not claim to be reviewed")
	}
}

func TestRenderOutcomeGateExplicitPathIsConfinedAndReturned(t *testing.T) {
	def := outcomeDef(t)
	def.Properties.Outcome.Gate = ".commandem/gates/custom.json"
	_, relPath, err := RenderOutcomeGate(def, "Commandem")
	if err != nil {
		t.Fatalf("RenderOutcomeGate: %v", err)
	}
	if relPath != ".commandem/gates/custom.json" {
		t.Fatalf("relPath = %q, want the explicit gate path", relPath)
	}
}

func TestRenderOutcomeGateRefusesEscapingGatePath(t *testing.T) {
	for _, bad := range []string{"../escape.json", "/etc/gate.json", "../../x.json"} {
		def := outcomeDef(t)
		def.Properties.Outcome.Gate = bad
		if _, _, err := RenderOutcomeGate(def, "Commandem"); err == nil {
			t.Fatalf("gate %q: expected refusal", bad)
		}
	}
}

func TestRenderOutcomeGateRequiresGoalProjectName(t *testing.T) {
	base := outcomeDef(t)
	cases := []struct {
		name    string
		project string
		edit    func(*Definition)
	}{
		{"empty goal", "Commandem", func(d *Definition) { d.Properties.Outcome.Goal = "  " }},
		{"empty project", "  ", func(d *Definition) {}},
		{"empty name", "Commandem", func(d *Definition) { d.Name = "" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			def := base
			tc.edit(&def)
			if _, _, err := RenderOutcomeGate(def, tc.project); err == nil {
				t.Fatalf("%s: expected refusal", tc.name)
			}
		})
	}
}

func TestRenderOutcomeGateNoOutcomePropertyRefused(t *testing.T) {
	def := New("Blank")
	if _, _, err := RenderOutcomeGate(def, "proj"); err == nil {
		t.Fatal("expected refusal when Properties.Outcome is nil")
	}
}

// Adversarial goal text (quotes, newlines, JSON metacharacters) must still
// produce a decodable, valid gate contract -- JSON encoding, unlike naive
// string formatting, escapes it correctly.
func TestRenderOutcomeGateAdversarialGoalText(t *testing.T) {
	adversarial := []string{
		`A "quoted" goal`,
		"A goal\nwith\nnewlines",
		`{"injected":"object"}`,
		`</script><script>alert(1)</script>`,
		"日本語 🚀",
		`\u0000 control char escape text`,
	}
	for _, goal := range adversarial {
		t.Run(shortLabel(goal), func(t *testing.T) {
			def := outcomeDef(t)
			def.Properties.Outcome.Goal = goal
			data, _, err := RenderOutcomeGate(def, "Commandem")
			if err != nil {
				t.Fatalf("RenderOutcomeGate: %v", err)
			}
			contract, err := gatecontract.DecodeContract(data)
			if err != nil {
				t.Fatalf("DecodeContract: %v\n%s", err, data)
			}
			if contract.Goal != goal {
				t.Fatalf("Goal round-trip mismatch: got %q want %q", contract.Goal, goal)
			}
			if issues := gatecontract.ValidateContract(contract); len(issues) != 0 {
				t.Fatalf("ValidateContract issues: %v", issues)
			}
		})
	}
}

// ---- artifact path confinement ----

func artifactDef(t *testing.T, path string) Definition {
	t.Helper()
	d := New("Deep researcher")
	d.Properties.Artifact = &Artifact{Kind: ArtifactMarkdown, Path: path}
	return d
}

func TestConfineArtifactPathAcceptsOrdinaryRelativePath(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "research"), 0o700); err != nil {
		t.Fatal(err)
	}
	def := artifactDef(t, "research/{{date}}-{{slug}}.md")
	got, err := ConfineArtifactPath(def, root)
	if err != nil {
		t.Fatalf("ConfineArtifactPath: %v", err)
	}
	if got != "research/{{date}}-{{slug}}.md" {
		t.Fatalf("got %q", got)
	}
}

func TestConfineArtifactPathAcceptsNonexistentNestedPath(t *testing.T) {
	root := t.TempDir()
	def := artifactDef(t, "brand/new/nested/{{date}}.md")
	got, err := ConfineArtifactPath(def, root)
	if err != nil {
		t.Fatalf("ConfineArtifactPath: %v", err)
	}
	if got != "brand/new/nested/{{date}}.md" {
		t.Fatalf("got %q", got)
	}
}

func TestConfineArtifactPathRefusesAbsolutePaths(t *testing.T) {
	root := t.TempDir()
	for _, bad := range []string{"/etc/passwd", "/tmp/x.md"} {
		def := artifactDef(t, bad)
		if _, err := ConfineArtifactPath(def, root); err == nil {
			t.Fatalf("path %q: expected refusal", bad)
		}
	}
}

func TestConfineArtifactPathRefusesDotDotEscapes(t *testing.T) {
	root := t.TempDir()
	for _, bad := range []string{
		"../escape.md",
		"../../etc/passwd",
		"research/../../escape.md",
		"..",
		"research/..",
	} {
		def := artifactDef(t, bad)
		if _, err := ConfineArtifactPath(def, root); err == nil {
			t.Fatalf("path %q: expected refusal", bad)
		}
	}
}

func TestConfineArtifactPathRefusesSymlinkEscape(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need elevated privileges on windows")
	}
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "research")); err != nil {
		t.Fatalf("plant symlink: %v", err)
	}
	def := artifactDef(t, "research/{{date}}-{{slug}}.md")
	if _, err := ConfineArtifactPath(def, root); err == nil {
		t.Fatal("expected refusal: research/ is a symlink escaping the repo root")
	}
}

// A symlink nested two levels deep (an existing grandparent escapes, the
// immediate artifact leaf does not exist) must still be caught -- this is
// the case a single filepath.Dir() hop (as gatecontract's containedPath
// uses) would miss.
func TestConfineArtifactPathRefusesNestedSymlinkEscape(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need elevated privileges on windows")
	}
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "escaped")); err != nil {
		t.Fatalf("plant symlink: %v", err)
	}
	def := artifactDef(t, "escaped/deeper/nested/{{date}}.md")
	if _, err := ConfineArtifactPath(def, root); err == nil {
		t.Fatal("expected refusal: escaped/ is a symlink two levels above the nonexistent leaf")
	}
}

func TestConfineArtifactPathAllowsSymlinkThatStaysInsideRepo(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need elevated privileges on windows")
	}
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "real"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "real"), filepath.Join(root, "alias")); err != nil {
		t.Fatalf("plant symlink: %v", err)
	}
	def := artifactDef(t, "alias/{{date}}.md")
	got, err := ConfineArtifactPath(def, root)
	if err != nil {
		t.Fatalf("ConfineArtifactPath: %v (a same-repo symlink must be allowed)", err)
	}
	if got != "alias/{{date}}.md" {
		t.Fatalf("got %q", got)
	}
}

func TestConfineArtifactPathRefusesWhenNoArtifactProperty(t *testing.T) {
	def := New("Blank")
	if _, err := ConfineArtifactPath(def, t.TempDir()); err == nil {
		t.Fatal("expected refusal when Properties.Artifact is nil")
	}
}

func TestConfineArtifactPathRefusesUnknownKind(t *testing.T) {
	def := artifactDef(t, "research/out.docx")
	def.Properties.Artifact.Kind = "docx" // not in ArtifactKinds(); docx is export-only
	if _, err := ConfineArtifactPath(def, t.TempDir()); err == nil {
		t.Fatal("expected refusal for an unmodeled artifact kind")
	}
}

func TestConfineArtifactPathRequiresRepoRoot(t *testing.T) {
	def := artifactDef(t, "research/out.md")
	if _, err := ConfineArtifactPath(def, ""); err == nil {
		t.Fatal("expected refusal for an empty repo root")
	}
}
