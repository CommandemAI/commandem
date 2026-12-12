package contract_test

import (
	"html"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/contract"
)

// The per-agent table in the modes note (internal) is generated from the picker contract
// (contract/agent_modes.json) and the display labels in contract/vocab.json,
// so the page cannot drift from what the app offers. Refresh it with
// COMMANDEM_UPDATE_GOLDEN=1 go test ./internal/contract/ -run TestModesDocAgentTable

const (
	modesSitePath = "../../gallery/guide-modes.html"
	modesDocPath  = "../../docs/modes.md"
	modesDocBegin = "<!-- BEGIN GENERATED agent table: edit contract/agent_modes.json, not this table -->"
	modesDocEnd   = "<!-- END GENERATED agent table -->"
)

var modesDocAgents = []struct{ id, name string }{
	{"claude", "Claude"},
	{"codex", "Codex"},
	{"gemini", "Gemini"},
	{"antigravity", "Antigravity"},
	{"grok", "Grok"},
}

var modesDocColumns = []struct{ id, name string }{
	{"plan", "Plan"},
	{"default", "Ask"},
	{"acceptEdits", "Ask + Allow edits without asking"},
	{"auto", "Auto"},
	{"bypassPermissions", "Custom auto"},
}

var modesDocReasons = map[string]string{
	"legacy_only":                  "Legacy only",
	"verification_pending":         "not offered yet: verification pending",
	"edits_still_require_approval": "not offered: the native setting still asks for edits",
	"no_native_judge":              "not offered: the agent has no judge of its own",
	"read_only_not_enforced":       "not offered: the agent does not reliably stay read-only",
	"edits_option_unsupported":     "not offered: the agent has no edits-only setting",
}

// modesDocCells is the table as plain cells: Markdown inline code in
// backticks and a "**Default.** " lead, before any page formatting.
func modesDocCells(t *testing.T) [][]string {
	t.Helper()
	table, err := contract.ChatAgentModes()
	if err != nil {
		t.Fatal(err)
	}
	var vocab struct {
		Labels map[string]string `json:"chat_mode_display_labels"`
	}
	readContract(t, "../../contract/vocab.json", &vocab)

	var rows [][]string
	for _, a := range modesDocAgents {
		row, ok := table.Agents[a.id]
		if !ok {
			t.Fatalf("MODES_DOC_AGENT_MISSING: %s not in agent_modes.json", a.id)
		}
		cells := []string{a.name}
		for _, c := range modesDocColumns {
			var cell string
			if reason, off := row.Unavailable[c.id]; off {
				words, known := modesDocReasons[reason]
				if !known {
					t.Fatalf("MODES_DOC_REASON_UNKNOWN: %s %s reason %q has no page wording", a.id, c.id, reason)
				}
				cell = "No (" + words + ")"
				// Auto is planned for Claude alone; say so, and never "offered".
				if a.id == "claude" && c.id == "auto" && reason == "verification_pending" {
					cell = "Claude only, verification pending"
				}
			} else {
				native := row.Native[c.id]
				if native == "" {
					t.Fatalf("MODES_DOC_NATIVE_MISSING: %s offers %s but agent_modes.json gives no native setting", a.id, c.id)
				}
				cell = native
				if key := row.LabelKeys[c.id]; key != "" {
					label := vocab.Labels[key]
					if label == "" {
						t.Fatalf("MODES_DOC_LABEL_MISSING: %s label key %q not in vocab.json", a.id, key)
					}
					cell = "Shown as \"" + label + "\". " + cell
				}
				if c.id == row.Default {
					cell = "**Default.** " + cell
				}
			}
			cells = append(cells, cell)
		}
		rows = append(rows, cells)
	}
	return rows
}

func renderModesDocTable(t *testing.T) string {
	t.Helper()
	var b strings.Builder
	b.WriteString("| Agent |")
	for _, c := range modesDocColumns {
		b.WriteString(" " + c.name + " |")
	}
	b.WriteString("\n|---|")
	for range modesDocColumns {
		b.WriteString("---|")
	}
	b.WriteString("\n")
	for _, cells := range modesDocCells(t) {
		b.WriteString("|")
		for _, cell := range cells {
			b.WriteString(" " + strings.ReplaceAll(cell, "|", "\\|") + " |")
		}
		b.WriteString("\n")
	}
	return b.String()
}

var modesDocCode = regexp.MustCompile("`([^`]*)`")

// renderModesSiteTable is the same table as HTML for the site page.
func renderModesSiteTable(t *testing.T) string {
	t.Helper()
	inline := func(cell string) string {
		cell = html.EscapeString(cell)
		cell = modesDocCode.ReplaceAllString(cell, "<code>$1</code>")
		return strings.Replace(cell, "**Default.**", "<strong>Default.</strong>", 1)
	}
	var b strings.Builder
	b.WriteString("<table><thead><tr><th>Agent</th>")
	for _, c := range modesDocColumns {
		b.WriteString("<th>" + html.EscapeString(c.name) + "</th>")
	}
	b.WriteString("</tr></thead><tbody>\n")
	for _, cells := range modesDocCells(t) {
		b.WriteString("<tr><th>" + html.EscapeString(cells[0]) + "</th>")
		for _, cell := range cells[1:] {
			b.WriteString("<td>" + inline(cell) + "</td>")
		}
		b.WriteString("</tr>\n")
	}
	b.WriteString("</tbody></table>\n")
	return b.String()
}

func TestModesDocAgentTable(t *testing.T) {
	checkModesGenerated(t, modesDocPath, renderModesDocTable(t))
}

// The site copy of the Modes page carries the same table, generated the
// same way, so the site cannot drift from the picker either.
func TestModesSiteAgentTable(t *testing.T) {
	checkModesGenerated(t, modesSitePath, renderModesSiteTable(t))
}

func checkModesGenerated(t *testing.T, modesDocPath, want string) {
	t.Helper()
	data, err := os.ReadFile(modesDocPath)
	if err != nil {
		t.Fatalf("MODES_DOC_MISSING: %v", err)
	}
	doc := string(data)
	i, j := strings.Index(doc, modesDocBegin), strings.Index(doc, modesDocEnd)
	if i < 0 || j < i {
		t.Fatalf("MODES_DOC_MARKERS_MISSING in %s", modesDocPath)
	}
	got := strings.TrimSpace(doc[i+len(modesDocBegin) : j])
	if got == strings.TrimSpace(want) {
		return
	}
	if os.Getenv("COMMANDEM_UPDATE_GOLDEN") == "1" {
		doc = doc[:i+len(modesDocBegin)] + "\n" + want + doc[j:]
		if err := os.WriteFile(modesDocPath, []byte(doc), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	t.Fatalf("MODES_DOC_DRIFT: %s agent table differs from contract/agent_modes.json.\nwant:\n%s\ngot:\n%s", modesDocPath, want, got)
}

// No em-dashes in the page (owner rule for user-facing text).
func TestModesDocHasNoEmDash(t *testing.T) {
	data, err := os.ReadFile(modesDocPath)
	if err != nil {
		t.Fatalf("MODES_DOC_MISSING: %v", err)
	}
	if strings.ContainsRune(string(data), '—') {
		t.Fatal("MODES_DOC_EM_DASH: docs/modes.md contains an em-dash")
	}
}
