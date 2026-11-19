package main

import (
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/CommandemAI/commandem/internal/registry"
)

// cmdIcon sets a project's avatar emoji: `commandem icon <project> <emoji>`
// (or `--clear` to fall back to the generated monogram). Backs the sidebar
// row + Properties "Change icon…" action. The registry entry is edited in
// place (roadmap + comments preserved).
func cmdIcon(args []string) int {
	flagSet := flag.NewFlagSet("icon", flag.ContinueOnError)
	clear := flagSet.Bool("clear", false, "Remove the custom icon (fall back to the monogram).")
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(), "Usage: commandem icon <project> <emoji>   (or --clear)")
		fmt.Fprintln(flagSet.Output(),
			"  Sets the project's avatar emoji shown in the sidebar. --clear removes it.")
	}
	if err := flagSet.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	rest := flagSet.Args()
	if len(rest) < 1 {
		fmt.Fprintln(os.Stderr, "commandem: icon needs <project> [<emoji>|--clear]")
		return 2
	}
	if !*clear && len(rest) < 2 {
		fmt.Fprintln(os.Stderr, "commandem: icon needs an <emoji> (or --clear)")
		return 2
	}
	p, code := resolveProject(rest[0])
	if code != 0 {
		return code
	}
	emoji := ""
	if !*clear {
		emoji = rest[1]
	}
	if err := registry.SetProjectIcon(p.Name, emoji); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: icon: %v\n", err)
		return 1
	}
	if emoji == "" {
		fmt.Printf("Cleared %q's icon.\n", p.Name)
	} else {
		fmt.Printf("Set %q's icon to %s.\n", p.Name, emoji)
	}
	return 0
}
