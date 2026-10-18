package main

import (
	"fmt"
	"io"

	"github.com/CommandemAI/commandem/internal/agentdef"
)

// This is a declaration-only projection of the Definition the command already
// loaded. It never probes a gate path, reads a contract, renders a property or
// certifies readiness. Existing/future/special-file gates are all NOT_CHECKED.
type agentPropertyDisclosure struct {
	Kind      string `json:"kind"`
	Path      string `json:"path,omitempty"`
	Status    string `json:"status"`
	Existence string `json:"existence,omitempty"`
	Installed string `json:"installed,omitempty"`
	Armed     string `json:"armed,omitempty"`
	Readiness string `json:"readiness"`
	NextStep  string `json:"next_step"`
}

func describeAgentProperties(def agentdef.Definition) []agentPropertyDisclosure {
	var rows []agentPropertyDisclosure
	if def.Properties.Outcome != nil {
		rows = append(rows, agentPropertyDisclosure{
			Kind: "outcome", Path: def.Properties.Outcome.Gate,
			Status: "not_provisioned_by_this_command", Existence: "NOT_CHECKED", Readiness: "NOT_CHECKED",
			NextStep: "Author or review the declared gate contract and run gate preflight manually; this command does not create or certify it.",
		})
	}
	if def.Properties.Schedule != nil {
		rows = append(rows, agentPropertyDisclosure{
			Kind: "schedule", Status: "not_installed_or_armed_by_this_command", Installed: "NOT_CHECKED", Armed: "NOT_CHECKED", Readiness: "NOT_CHECKED",
			NextStep: "An owner must explicitly review stage-only scheduling and decide whether to arm it; existing schedule state was not checked.",
		})
	}
	return rows
}

func printAgentPropertyDisclosures(w io.Writer, rows []agentPropertyDisclosure) {
	for _, row := range rows {
		switch row.Kind {
		case "outcome":
			// A declared path is data: quoting prevents newline/control characters
			// from forging a status or next-step line. JSON uses its own encoder.
			fmt.Fprintf(w, "  outcome gate %q: %s (existence=%s readiness=%s). %s\n", row.Path, row.Status, row.Existence, row.Readiness, row.NextStep)
		case "schedule":
			fmt.Fprintf(w, "  schedule: %s (installed=%s armed=%s readiness=%s). This command did not install or arm a schedule. %s\n", row.Status, row.Installed, row.Armed, row.Readiness, row.NextStep)
		}
	}
}
