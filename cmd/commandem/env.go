package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/support"
)

// cmdEnv manages per-directory trust for a cwd `.env` (direnv-style): commandem
// loads a `./.env` only after you `--allow` this directory, so cd'ing into an
// untrusted repo can't silently pull in its env (redirect LLM traffic, disable
// a guard). The support-dir .env stays always-trusted. Default (no flag) shows
// the current directory's status.
func cmdEnv(cmd *cobra.Command, args []string) int {
	allow, _ := cmd.Flags().GetBool("allow")
	revoke, _ := cmd.Flags().GetBool("revoke")
	list, _ := cmd.Flags().GetBool("list")
	jsonOut, _ := cmd.Flags().GetBool("json")

	switch {
	case allow:
		dir, keys, err := support.TrustCwdEnv()
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		fmt.Printf("commandem: trusted %s/.env\n", support.CollapseHome(dir))
		if len(keys) > 0 {
			fmt.Printf("  will load: %s\n", strings.Join(keys, ", "))
		}
		return 0
	case revoke:
		dir, was, err := support.RevokeCwdEnv()
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		if was {
			fmt.Printf("commandem: revoked trust for %s/.env\n", support.CollapseHome(dir))
		} else {
			fmt.Printf("commandem: %s/.env was not trusted\n", support.CollapseHome(dir))
		}
		return 0
	case list:
		dirs := support.TrustedEnvDirs()
		if jsonOut {
			return emitJSON(map[string]any{"trusted_dirs": dirs, "count": len(dirs)})
		}
		if len(dirs) == 0 {
			fmt.Println("No trusted .env directories. `cd` to a repo with a .env and run `commandem env --allow`.")
			return 0
		}
		fmt.Printf("Trusted .env directories (%d):\n", len(dirs))
		for _, d := range dirs {
			fmt.Printf("  %s\n", support.CollapseHome(d))
		}
		return 0
	}

	// Default: status of the current directory's .env.
	st := support.CwdEnvStatus()
	if jsonOut {
		return emitJSON(map[string]any{"env": st})
	}
	if !st.Present {
		fmt.Printf("No ./.env in %s.\n", support.CollapseHome(st.Dir))
		fmt.Println("Provider keys can live in the support-dir .env (always loaded).")
		return 0
	}
	state := "NOT trusted (ignored)"
	switch {
	case st.Trusted:
		state = "trusted (loaded)"
	case st.Drifted:
		state = "changed since trusted -- re-run `commandem env --allow`"
	}
	fmt.Printf("./.env in %s: %s\n", support.CollapseHome(st.Dir), state)
	if len(st.Keys) > 0 {
		fmt.Printf("  keys: %s\n", strings.Join(st.Keys, ", "))
	}
	if !st.Trusted {
		fmt.Println("  trust it: `commandem env --allow`")
	}
	return 0
}
