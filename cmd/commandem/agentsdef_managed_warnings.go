package main

import (
	"fmt"
	"os"

	"github.com/CommandemAI/commandem/internal/agentdef"
)

func printManagedExportWarnings(def agentdef.Definition) {
	for _, warning := range agentdef.ManagedExportWarnings(def) {
		fmt.Fprintf(os.Stderr, "commandem: warning: %s: %s\n", warning.Field, warning.Message)
	}
}
