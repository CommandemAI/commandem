package ctxeval

// The DECLARED-EVAL protocol: a skill ships its own deterministic checks.
//
// The battery measures commandem's OWN artifacts with hand-written checkers;
// that cannot scale to arbitrary third-party skills (no one can write a
// bespoke checker for every skill in a gallery). The protocol inverts it: a
// skill that wants a verdict declares its cases in an `eval.toml` beside
// SKILL.md --
//
//	[[case]]
//	prompt = "Draft the commit message for a fix that renames Foo to Bar"
//	expect_contains = ["fix", "rename"]   # ALL must appear (case-insensitive)
//	forbid_contains = ["BREAKING"]        # NONE may appear
//	expect_regex = '^(fix|refactor)'      # optional, RE2
//
// Each case becomes one paired A/B task: the bare prompt vs SKILL.md's full
// text prepended. Checkers stay deterministic (substring/regex -- no LLM
// judge, the harness's standing doctrine), so verdicts are reproducible and
// un-gameable by a judge's mood. A skill with no eval.toml is UNMEASURABLE
// by declaration -- which the gallery can surface as exactly that.

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/BurntSushi/toml"
)

type skillEvalCase struct {
	Prompt         string   `toml:"prompt"`
	ExpectContains []string `toml:"expect_contains"`
	ForbidContains []string `toml:"forbid_contains"`
	ExpectRegex    string   `toml:"expect_regex"`
}

type skillEvalFile struct {
	Case []skillEvalCase `toml:"case"`
}

// LoadSkillTasks reads <skillDir>/SKILL.md + <skillDir>/eval.toml and
// returns one Task per declared case. The artifact name is the skill dir's
// base name; Context is the FULL SKILL.md (frontmatter included -- that is
// byte-for-byte what the agent loads, so it is what gets measured).
func LoadSkillTasks(skillDir string) ([]Task, error) {
	md, err := os.ReadFile(filepath.Join(skillDir, "SKILL.md"))
	if err != nil {
		return nil, fmt.Errorf("%s: not a skill package (no SKILL.md): %w", skillDir, err)
	}
	evalPath := filepath.Join(skillDir, "eval.toml")
	data, err := os.ReadFile(evalPath)
	if err != nil {
		return nil, fmt.Errorf("%s declares no eval.toml -- unmeasurable by declaration; see docs/measurement.md for the case format", skillDir)
	}
	var ef skillEvalFile
	if err := toml.Unmarshal(data, &ef); err != nil {
		return nil, fmt.Errorf("parse %s: %w", evalPath, err)
	}
	if len(ef.Case) == 0 {
		return nil, fmt.Errorf("%s has no [[case] ] entries", evalPath)
	}
	name := filepath.Base(skillDir)
	var out []Task
	for i, c := range ef.Case {
		if strings.TrimSpace(c.Prompt) == "" {
			return nil, fmt.Errorf("%s case %d: empty prompt", evalPath, i+1)
		}
		if len(c.ExpectContains) == 0 && c.ExpectRegex == "" {
			return nil, fmt.Errorf("%s case %d: needs expect_contains or expect_regex (a case that can't fail measures nothing)", evalPath, i+1)
		}
		var re *regexp.Regexp
		if c.ExpectRegex != "" {
			re, err = regexp.Compile(c.ExpectRegex)
			if err != nil {
				return nil, fmt.Errorf("%s case %d: expect_regex: %w", evalPath, i+1, err)
			}
		}
		cc := c // capture per-iteration
		out = append(out, Task{
			ID:       fmt.Sprintf("skill-%s-%d", name, i+1),
			Kind:     KindSkill,
			Artifact: "skill:" + name,
			Prompt:   c.Prompt,
			Context:  string(md),
			Check: func(o string) bool {
				low := strings.ToLower(o)
				for _, want := range cc.ExpectContains {
					if !strings.Contains(low, strings.ToLower(want)) {
						return false
					}
				}
				for _, bad := range cc.ForbidContains {
					if strings.Contains(low, strings.ToLower(bad)) {
						return false
					}
				}
				if re != nil && !re.MatchString(o) {
					return false
				}
				return true
			},
			CheckDoc: describeCase(c),
		})
	}
	return out, nil
}

func describeCase(c skillEvalCase) string {
	var parts []string
	if len(c.ExpectContains) > 0 {
		parts = append(parts, "contains "+strings.Join(c.ExpectContains, "+"))
	}
	if c.ExpectRegex != "" {
		parts = append(parts, "matches /"+c.ExpectRegex+"/")
	}
	if len(c.ForbidContains) > 0 {
		parts = append(parts, "omits "+strings.Join(c.ForbidContains, "+"))
	}
	return strings.Join(parts, "; ")
}
