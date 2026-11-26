// Package readyreport parses and renders the ready.v1 handoff document for a
// single workbench head.
package readyreport

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Schema identifies the supported READY document format.
const Schema = "ready.v1"

// RedKind records how the base check failed. It describes the lane's evidence
// claim, alongside the command a reviewer can use to evaluate that claim.
type RedKind string

const (
	RedBehavioral  RedKind = "behavioral"
	RedCompileOnly RedKind = "compile_only"
	RedNone        RedKind = "none"
)

func AllRedKinds() []RedKind {
	return []RedKind{RedBehavioral, RedCompileOnly, RedNone}
}

// Report records the submitting lane's claims about one head. A consumer can
// use the named Git revisions and log paths to verify the claims separately.
type Report struct {
	Schema       string       `json:"schema"`
	Branch       string       `json:"branch"`
	Head         string       `json:"head"`
	MergeBase    string       `json:"merge_base"`
	Files        []string     `json:"files"`
	RedThenGreen RedThenGreen `json:"red_then_green"`
	Caveats      []string     `json:"caveats"`
	Mission      string       `json:"mission"`
	RedKind      RedKind      `json:"red_kind,omitempty"`
	TestCommand  string       `json:"test_command,omitempty"`
}

// RedThenGreen points to separate observations before and after the change.
type RedThenGreen struct {
	RedLog   string `json:"red_log"`
	GreenLog string `json:"green_log"`
}

// Parse reads one JSON document and names missing required fields. It does
// not resolve Git revisions or open the claimed evidence paths.
func Parse(data []byte) (Report, error) {
	var report Report
	if err := json.Unmarshal(data, &report); err != nil {
		return Report{}, fmt.Errorf("parse %s: %w", Schema, err)
	}
	if err := report.validate(); err != nil {
		return Report{}, err
	}
	return report, nil
}

// Render validates the report and emits indented JSON with a trailing newline.
// A new report may leave Schema unset. An empty caveat list renders as [].
func Render(report Report) ([]byte, error) {
	if report.Schema == "" {
		report.Schema = Schema
	}
	if report.Caveats == nil {
		report.Caveats = []string{}
	}
	if err := report.validate(); err != nil {
		return nil, err
	}
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func (r *Report) validate() error {
	if r.Schema != Schema {
		return fmt.Errorf("%s: expected schema %q, got %q", Schema, Schema, r.Schema)
	}

	var missing []string
	for _, field := range []struct {
		name  string
		value string
	}{
		{"branch", r.Branch},
		{"head", r.Head},
		{"merge_base", r.MergeBase},
		{"red_then_green.red_log", r.RedThenGreen.RedLog},
		{"red_then_green.green_log", r.RedThenGreen.GreenLog},
		{"mission", r.Mission},
	} {
		if strings.TrimSpace(field.value) == "" {
			missing = append(missing, field.name)
		}
	}
	if len(r.Files) == 0 {
		missing = append(missing, "files")
	}
	for i, path := range r.Files {
		if strings.TrimSpace(path) == "" {
			missing = append(missing, fmt.Sprintf("files[%d]", i))
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("%s: missing or blank required fields: %s", Schema, strings.Join(missing, ", "))
	}
	// Accept review-grade spellings from older reports and render the
	// canonical READY vocabulary on the next write.
	switch r.RedKind {
	case "behavioral_red":
		r.RedKind = RedBehavioral
	case "compile_only_red":
		r.RedKind = RedCompileOnly
	case "no_check":
		r.RedKind = RedNone
	}
	switch r.RedKind {
	case RedBehavioral, RedCompileOnly:
		if strings.TrimSpace(r.TestCommand) == "" {
			return fmt.Errorf("%s: test_command is required with red_kind %q", Schema, r.RedKind)
		}
	case RedNone, "":
	default:
		return fmt.Errorf("%s: unsupported red_kind %q, allowed values: %s, %s, %s", Schema, r.RedKind, RedBehavioral, RedCompileOnly, RedNone)
	}
	return nil
}
