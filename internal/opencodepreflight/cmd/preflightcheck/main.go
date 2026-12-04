// Command preflightcheck runs the OpenCode Copilot-only preflight against the
// real credential table (integration column only) and the current environment.
// Exit 0 means allowed; exit 2 means refused (reason on stderr, never a secret).
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/CommandemAI/commandem/internal/opencodepreflight"
)

func main() {
	model := flag.String("model", "", "provider/model to be used")
	db := flag.String("db", "", "path to opencode.db (default $XDG_DATA_HOME or ~/.local/share)")
	flag.Parse()
	path := *db
	if path == "" {
		base := os.Getenv("XDG_DATA_HOME")
		if base == "" {
			h, _ := os.UserHomeDir()
			base = filepath.Join(h, ".local", "share")
		}
		path = filepath.Join(base, "opencode", "opencode.db")
	}
	ints, err := opencodepreflight.ReadIntegrations(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, "preflightcheck:", err)
		os.Exit(2)
	}
	res := opencodepreflight.Check(opencodepreflight.Input{Integrations: ints, Env: os.Environ(), Model: *model})
	if !res.OK {
		fmt.Fprintln(os.Stderr, "preflightcheck:", res.Reason)
		os.Exit(2)
	}
	fmt.Printf("preflight ok: %d integration row(s), all %s\n", len(ints), opencodepreflight.AllowedIntegration)
}
