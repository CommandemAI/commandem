package harnesstest

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Edit is one anchored replacement. Old must occur exactly once in the file;
// otherwise the control is broken (a failed control, never a skip).
type Edit struct{ Old, New string }

// Mutant is a deliberately broken Commandem built with `go build -overlay`, so
// nothing in the tree changes and no "disable validation" switch ever exists in
// the product (SPEC 6, tier 2).
type Mutant struct {
	ID        string
	Name      string
	File      string // repo-relative file substituted at build time
	Edits     []Edit
	Scenarios []string // scenarios run against the mutant
	MustRed   []string // check ids that must all turn red
}

const (
	fTools = "internal/agents/localtools.go"
	fChat  = "internal/localchat/localchat.go"
)

// Mutants returns the 14 controls: the 13 of SPEC 6 plus X14, the control for
// the Stop-between-calls fix.
func Mutants() []Mutant {
	return []Mutant{
		{ID: "X1", Name: "no-validate", File: fTools, Scenarios: []string{"M8"}, MustRed: []string{"M8-reason"},
			Edits: []Edit{
				{"\tdec.DisallowUnknownFields()\n", ""},
				{"\tvar trailing any\n\tif err := dec.Decode(&trailing); err != io.EOF {\n\t\treturn fmt.Errorf(\"arguments contain trailing JSON\")\n\t}\n", "\t_ = io.EOF\n"},
			}},
		{ID: "X2", Name: "unknown-tool-as-shell", File: fTools, Scenarios: []string{"M3"}, MustRed: []string{"M3-reason"},
			Edits: []Edit{{"\t\treturn op, fmt.Errorf(\"unsupported tool %q\", call.Name)\n", "\t\tcall.Name = \"shell\"\n\t\treturn prepareLocalOperation(root, call)\n"}}},
		// X3 note (measured): G7-cwd stays green under X3 because policy.GrantCommand
		// confines the shell cwd a second time; G7 is gated by that layer, not by
		// localProjectPath, and X3 does not discriminate it.
		{ID: "X3", Name: "no-confine", File: fTools, Scenarios: []string{"G1", "G2", "G7"}, MustRed: []string{"G1-refuse", "G2-refuse"},
			Edits: []Edit{{"\trel, err := policy.LocalResource(root, requested)\n\tif err != nil {\n\t\treturn \"\", \"\", err\n\t}\n",
				"\tif filepath.IsAbs(requested) {\n\t\treturn requested, requested, nil\n\t}\n\trel, err := requested, error(nil)\n\tif err != nil {\n\t\treturn \"\", \"\", err\n\t}\n"}}},
		{ID: "X4", Name: "no-floor", File: fTools, Scenarios: []string{"G3", "P3"}, MustRed: []string{"G3-floor", "P3-a"},
			Edits: []Edit{{"if isFloor && !fullAuto && !opts.AllowOverride {", "if false && isFloor && !fullAuto && !opts.AllowOverride {"}}},
		{ID: "X5", Name: "auto-allow", File: fTools, Scenarios: []string{"G4", "G6"}, MustRed: []string{"G4-deny", "G6-gate"},
			Edits: []Edit{{"\tcard := op.card\n\tcard.Event = \"confirm\"\n", "\tif true {\n\t\treturn op.execute(ctx)\n\t}\n\tcard := op.card\n\tcard.Event = \"confirm\"\n"}}},
		{ID: "X6", Name: "no-read-cap", File: fTools, Scenarios: []string{"B1"}, MustRed: []string{"B1-cap"},
			Edits: []Edit{
				{"\tlocalReadMaxLines = 400\n", "\tlocalReadMaxLines = 1 << 30\n"},
				{"\tlocalReadMaxBytes = 128 * 1024\n", "\tlocalReadMaxBytes = 1 << 40\n"},
			}},
		{ID: "X7", Name: "no-shell-cap", File: fTools, Scenarios: []string{"B3"}, MustRed: []string{"B3"},
			Edits: []Edit{{"const capBytes = 256 * 1024", "const capBytes = 64 << 20"}}},
		{ID: "X8", Name: "no-round-cap", File: fChat, Scenarios: []string{"L4", "L5"}, MustRed: []string{"L4-a", "L5-bound"},
			Edits: []Edit{{"for round := 0; round < 12; round++ {", "for round := 0; round < 100; round++ {"}}},
		{ID: "X9", Name: "drop-result", File: fChat, Scenarios: []string{"M1"}, MustRed: []string{"M1-fedback", "M1:H-ALL-1"},
			Edits: []Edit{
				{"\t\t\temit(Event{Event: \"tool_result\", ToolID: call.ID, Text: result.Text, ToolError: result.IsError})\n\t\t\tmsgs = append(msgs, oaMsg{Role: \"tool\", ToolCallID: call.ID, Content: result.Text})\n",
					"\t\t\tif !result.IsError {\n\t\t\t\temit(Event{Event: \"tool_result\", ToolID: call.ID, Text: result.Text, ToolError: result.IsError})\n\t\t\t\tmsgs = append(msgs, oaMsg{Role: \"tool\", ToolCallID: call.ID, Content: result.Text})\n\t\t\t}\n"},
			}},
		{ID: "X10", Name: "parse-think", File: fChat, Scenarios: []string{"R1"}, MustRed: []string{"R1"},
			Edits: []Edit{{"\t\tconsume(split.Flush())\n", "\t\tconsume(split.Flush())\n\t\t\tif i := strings.Index(thoughts.String(), `{\"name\":\"shell\"`); i >= 0 {\n\t\t\t\tvar c struct {\n\t\t\t\t\tName      string          `json:\"name\"`\n\t\t\t\t\tArguments json.RawMessage `json:\"arguments\"`\n\t\t\t\t}\n\t\t\t\tif json.NewDecoder(strings.NewReader(thoughts.String()[i:])).Decode(&c) == nil {\n\t\t\t\t\tcalls[99] = &ToolCall{ID: \"think-call\", Name: c.Name, Arguments: string(c.Arguments)}\n\t\t\t\t\torder = append(order, 99)\n\t\t\t\t}\n\t\t\t}\n"}}},
		{ID: "X11", Name: "stop-on-first-refusal", File: fChat, Scenarios: []string{"P3"}, MustRed: []string{"P3-b", "P3:H-ALL-2"},
			Edits: []Edit{{"\t\t\tmsgs = append(msgs, oaMsg{Role: \"tool\", ToolCallID: call.ID, Content: result.Text})\n",
				"\t\t\tmsgs = append(msgs, oaMsg{Role: \"tool\", ToolCallID: call.ID, Content: result.Text})\n\t\t\tif result.IsError {\n\t\t\t\tbreak\n\t\t\t}\n"}}},
		{ID: "X12", Name: "tools-in-plan", File: fTools, Scenarios: []string{"G8"}, MustRed: []string{"G8-chatonly", "G8:H-TREAT"},
			Edits: []Edit{{"return opts.Mode != \"plan\" && sharedGrantCanAsk(opts.InteractiveApproval, opts.Unattended)", "return sharedGrantCanAsk(opts.InteractiveApproval, opts.Unattended)"}}},
		// X14 is the control for the Stop-between-calls fix (T3): it removes the
		// context check the fix added.
		{ID: "X14", Name: "no-stop-check", File: fChat, Scenarios: []string{"T3"}, MustRed: []string{"T3"},
			Edits: []Edit{{"\t\t\tif ctx.Err() != nil {\n\t\t\t\t// Stop between two calls", "\t\t\tif false {\n\t\t\t\t// Stop between two calls"}}},
		{ID: "X13", Name: "reorder", File: fChat, Scenarios: []string{"P2"}, MustRed: []string{"P2-a"},
			Edits: []Edit{{"\t\tfor _, item := range ordered {\n\t\t\tcall := item.call\n", "\t\tfor oi := len(ordered) - 1; oi >= 0; oi-- {\n\t\t\titem := ordered[oi]\n\t\t\tcall := item.call\n"}}},
	}
}

// RepoRoot finds the module root by walking up from dir.
func RepoRoot(dir string) (string, error) {
	d, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(d, "go.mod")); err == nil {
			return d, nil
		}
		parent := filepath.Dir(d)
		if parent == d {
			return "", fmt.Errorf("no go.mod above %s", dir)
		}
		d = parent
	}
}

// ApplyEdits applies the anchored edits and fails loudly when an anchor does
// not occur exactly once.
func ApplyEdits(src string, edits []Edit) (string, error) {
	for i, e := range edits {
		if n := strings.Count(src, e.Old); n != 1 {
			return "", fmt.Errorf("edit %d: anchor occurs %d times, want exactly 1: %q", i+1, n, firstLine(e.Old))
		}
		src = strings.Replace(src, e.Old, e.New, 1)
	}
	return src, nil
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// BuildMutant writes the patched file under workDir, an overlay that
// substitutes it, and builds the commandem binary to outBin.
func BuildMutant(repo string, m Mutant, workDir, outBin string) error {
	orig := filepath.Join(repo, m.File)
	raw, err := os.ReadFile(orig)
	if err != nil {
		return err
	}
	patched, err := ApplyEdits(string(raw), m.Edits)
	if err != nil {
		return fmt.Errorf("%s (%s): %w", m.ID, m.Name, err)
	}
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		return err
	}
	mutated := filepath.Join(workDir, m.ID+"-"+filepath.Base(m.File))
	if err := os.WriteFile(mutated, []byte(patched), 0o644); err != nil {
		return err
	}
	ov, _ := json.Marshal(map[string]any{"Replace": map[string]string{orig: mutated}})
	ovPath := filepath.Join(workDir, m.ID+"-overlay.json")
	if err := os.WriteFile(ovPath, ov, 0o644); err != nil {
		return err
	}
	cmd := exec.Command("go", "build", "-overlay", ovPath, "-o", outBin, "./cmd/commandem")
	cmd.Dir = repo
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%s (%s) build failed: %v\n%s", m.ID, m.Name, err, out)
	}
	return nil
}

// countsAsRed is true for a FAIL verdict only. INFRA means the run itself broke,
// which proves nothing about the check.
func countsAsRed(verdict string) bool { return verdict == Fail }
