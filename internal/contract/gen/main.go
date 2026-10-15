// Command gen regenerates generated contract client artifacts from
// internal/contract.Payloads(): JSON Schema files under contract/schema/
// (the default, `-lang schema`) or C# records under
// windows/Commandem.Contract/Generated/ (`-lang csharp`). Run via
// `go generate ./internal/contract/...` (see the //go:generate directives
// in internal/contract/schema.go) or directly:
//
//	go run ./internal/contract/gen -out contract/schema
//	go run ./internal/contract/gen -lang csharp -out windows/Commandem.Contract/Generated
//
// from the repo root (or `make generate-contract-schema` /
// `make generate-contract-cs`). internal/contract.TestContractSchemasInSync
// and TestContractCSharpInSync fail the build when a checked-in file
// drifts from this generator's output.
//
// This tool is intentionally a separate `package main`, never imported by
// cmd/commandem -- the same separation internal/agentdef/gen keeps from
// cmd/commandem, so schema/client generation never becomes a `go install`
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
	lang := flag.String("lang", "schema", "generation target: schema (JSON Schema, default) or csharp (C# records for windows/Commandem.Contract)")
	out := flag.String("out", "", "output directory")
	flag.Parse()
	if *out == "" {
		fmt.Fprintln(os.Stderr, "contract generator: -out is required")
		os.Exit(1)
	}
	if err := os.MkdirAll(*out, 0755); err != nil {
		fmt.Fprintln(os.Stderr, "contract generator:", err)
		os.Exit(1)
	}

	var err error
	switch *lang {
	case "schema", "":
		err = generateSchema(*out)
	case "csharp":
		err = generateCSharp(*out)
	default:
		fmt.Fprintf(os.Stderr, "contract generator: unknown -lang %q (want schema or csharp)\n", *lang)
		os.Exit(1)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "contract generator:", err)
		os.Exit(1)
	}
}

func generateSchema(out string) error {
	for _, spec := range contract.Payloads() {
		data, err := contract.GenerateSchema(spec)
		if err != nil {
			return err
		}
		path := filepath.Join(out, spec.ID+".v1.json")
		if err := os.WriteFile(path, data, 0644); err != nil {
			return err
		}
	}
	return nil
}

func generateCSharp(out string) error {
	files, err := contract.GenerateCSharpFiles()
	if err != nil {
		return err
	}
	for name, data := range files {
		path := filepath.Join(out, name)
		if err := os.WriteFile(path, data, 0644); err != nil {
			return err
		}
	}
	return nil
}
