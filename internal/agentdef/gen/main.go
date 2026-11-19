// Command gen regenerates schema/commandem.agent.v1.json from the Go types
// in internal/agentdef. Run via `go generate ./internal/agentdef/...`
// (see the //go:generate directive in internal/agentdef/schema.go) or
// directly: `go run ./internal/agentdef/gen -out schema/commandem.agent.v1.json`
// from the repo root. internal/agentdef.TestAgentSchemaInSync fails the
// build when the checked-in file drifts from this generator's output.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/CommandemAI/commandem/internal/agentdef"
)

func main() {
	out := flag.String("out", "", "output path for the generated JSON Schema")
	flag.Parse()
	if *out == "" {
		fmt.Fprintln(os.Stderr, "agentdef schema generator: -out is required")
		os.Exit(1)
	}
	data, err := agentdef.GenerateSchema()
	if err != nil {
		fmt.Fprintln(os.Stderr, "agentdef schema generator:", err)
		os.Exit(1)
	}
	if err := os.WriteFile(*out, data, 0644); err != nil {
		fmt.Fprintln(os.Stderr, "agentdef schema generator:", err)
		os.Exit(1)
	}
}
