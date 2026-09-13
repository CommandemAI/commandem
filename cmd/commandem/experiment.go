package main

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/CommandemAI/commandem/internal/experiment"
	"github.com/spf13/cobra"
)

func cmdExperiment(cmd *cobra.Command, args []string) int {
	manifest, _ := cmd.Flags().GetString("manifest")
	name, _ := cmd.Flags().GetString("name")
	jsonOut, _ := cmd.Flags().GetBool("json")
	if len(args) != 0 || name == "" {
		fmt.Fprintln(os.Stderr, "commandem: experiment requires --name NAME and optional --manifest PATH")
		return 2
	}
	report, err := experiment.Load(manifest, name)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if jsonOut {
		if err := json.NewEncoder(os.Stdout).Encode(report); err != nil {
			return 1
		}
		return 0
	}
	fmt.Printf("%s — %s\n", report.Name, report.Metric)
	for _, g := range report.Groups {
		fmt.Printf("%s / %s: %d/%d positive; %d infrastructure failures; %d distinct units\n", g.Model, g.Arm, g.Positive, g.Observed, g.Failed, g.Units)
	}
	fmt.Println(report.Limitation)
	return 0
}
