package main

import "strings"

// Only a sync invocation selects the startup-free boundary. Unrelated verbs
// carrying a mode flag as message text must retain their ordinary dispatch.
// Even invalid prefix-flag syntax is refused before session cleanup or support
// migration. Cobra still owns syntax and changed-flag validation.
func readOnlySyncModeRequested(args []string, modeFlag string) bool {
	if len(args) < 2 {
		return false
	}
	requested := false
	for _, arg := range args {
		if arg == "--"+modeFlag || strings.HasPrefix(arg, "--"+modeFlag+"=") {
			requested = true
		}
	}
	if !requested {
		return false
	}
	first := 0
	if args[0] != "sync" {
		root := newRootCmd()
		syncCmd, _, err := root.Find([]string{"sync"})
		if err != nil {
			return false
		}
		for first < len(args) && strings.HasPrefix(args[first], "-") {
			arg := args[first]
			first++
			if arg == "--" {
				break
			}
			name, _, hasValue := strings.Cut(strings.TrimLeft(arg, "-"), "=")
			flag := syncCmd.Flags().Lookup(name)
			if !hasValue && flag != nil && flag.NoOptDefVal == "" && first < len(args) {
				first++
			}
		}
	}
	return first < len(args) && args[first] == "sync"
}
