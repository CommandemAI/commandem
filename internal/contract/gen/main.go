// Command gen regenerates contract/schema/<payload>.v1.json for every
// payload in internal/contract.Payloads(). Run via
// `go generate ./internal/contract/...` (see the //go:generate directive
// in internal/contract/schema.go) or directly:
//
//	go run ./internal/contract/gen -out contract/schema
//
// from the repo root. internal/contract.TestContractSchemasInSync fails
// the build when a checked-in file drifts from this generator's output.
//
// This tool is intentionally a separate `package main`, never imported by
// cmd/commandem -- the same separation internal/agentdef/gen keeps from
// cmd/commandem, so schema generation never becomes a `go install`
// dependency (see docs/design-api-contract.md section 2).
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/CommandemAI/commandem/internal/contract"
)

func main() {
	out := flag.String("out", "", "output directory for the generated JSON Schema files")
	flag.Parse()
	if *out == "" {
		fmt.Fprintln(os.Stderr, "contract schema generator: -out is required")
		os.Exit(1)
	}
	if err := os.MkdirAll(*out, 0755); err != nil {
		fmt.Fprintln(os.Stderr, "contract schema generator:", err)
		os.Exit(1)
	}
	for _, spec := range contract.Payloads() {
		data, err := contract.GenerateSchema(spec)
		if err != nil {
			fmt.Fprintln(os.Stderr, "contract schema generator:", err)
			os.Exit(1)
		}
		path := filepath.Join(*out, spec.ID+".v1.json")
		if err := os.WriteFile(path, data, 0644); err != nil {
			fmt.Fprintln(os.Stderr, "contract schema generator:", err)
			os.Exit(1)
		}
	}
}
