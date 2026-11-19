package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/CommandemAI/commandem/internal/agentspec"
	"github.com/CommandemAI/commandem/internal/contract"
	"github.com/spf13/pflag"
)

const clisCatalogFlag = "catalog"

// Select before startup, including malformed catalog requests. An operand or a
// spelling on another verb is not a request to run this metadata-only surface.
func clisCatalogRequested(args []string) bool {
	verb, selected := "", false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			break
		}
		if strings.HasPrefix(arg, "--") {
			name, _, inline := strings.Cut(strings.TrimPrefix(arg, "--"), "=")
			if name == clisCatalogFlag {
				selected = true
			}
			if !inline && (name == clisInspectCapabilitiesFlag || name == clisCapabilityRequestFlag || name == "interval") {
				i++
			}
			continue
		}
		if strings.HasPrefix(arg, "-") {
			continue
		}
		if verb == "" {
			verb = arg
		}
	}
	return selected && (verb == "clis" || verb == "")
}

func executeClisCatalog(args []string) int {
	return runClisCatalog(args, os.Stdout, os.Stderr)
}

func runClisCatalog(args []string, output, diagnostics io.Writer) int {
	flags := pflag.NewFlagSet("agent catalog declarations", pflag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.Bool(clisCatalogFlag, false, "Emit passive built-in model declarations; requires --json.")
	flags.Bool("json", false, "Emit the versioned agent catalog object.")
	flags.BoolP("help", "h", false, "Show catalog usage.")
	if flags.Parse(args) != nil || len(flags.Args()) != 1 || flags.Args()[0] != "clis" {
		return clisCatalogRefusal(diagnostics, "invalid_invocation", 2)
	}
	return clisCatalogFromFlags(flags, nil, output, diagnostics)
}

func clisCatalogFromFlags(flags *pflag.FlagSet, args []string, output, diagnostics io.Writer) int {
	invalid := len(args) != 0
	flags.Visit(func(flag *pflag.Flag) {
		if flag.Name != clisCatalogFlag && flag.Name != "json" && flag.Name != "help" {
			invalid = true
		}
	})
	catalog, _ := flags.GetBool(clisCatalogFlag)
	jsonOutput, _ := flags.GetBool("json")
	help, _ := flags.GetBool("help")
	if invalid || !catalog || (!help && !jsonOutput) {
		return clisCatalogRefusal(diagnostics, "invalid_invocation", 2)
	}
	if help {
		fmt.Fprintln(output, "commandem clis --catalog --json (passive built-in model declarations; no provider, account or network probes; not runtime authorization)")
		return 0
	}
	// This path must stay independent of clis health, startup, preferences,
	// provider executables, discovery and version-qualified capability evidence.
	response := contract.AgentCatalogResponse{SchemaVersion: contract.AgentCatalogSchemaVersion, Catalog: []contract.AgentCatalogEntry{}}
	for _, spec := range agentspec.Registry() {
		models := contract.AgentCatalogModels{
			Static:       []contract.AgentCatalogModel{},
			DiscoverCmd:  append([]string{}, spec.Models.DiscoverCmd...),
			EffortLevels: append([]string{}, spec.Models.EffortLevels...),
		}
		for _, option := range spec.Models.Static {
			models.Static = append(models.Static, contract.AgentCatalogModel{ID: option.ID, Label: option.Label})
		}
		response.Catalog = append(response.Catalog, contract.AgentCatalogEntry{ID: spec.Name, Label: spec.Label, Summary: spec.Summary, Models: models})
	}
	raw, err := json.Marshal(response)
	if err != nil {
		return clisCatalogRefusal(diagnostics, "output_failed", 1)
	}
	raw = append(raw, '\n')
	if n, err := output.Write(raw); err != nil || n != len(raw) {
		return clisCatalogRefusal(diagnostics, "output_failed", 1)
	}
	return 0
}

func clisCatalogRefusal(diagnostics io.Writer, category string, code int) int {
	fmt.Fprintln(diagnostics, "commandem: agent_catalog", category)
	return code
}
