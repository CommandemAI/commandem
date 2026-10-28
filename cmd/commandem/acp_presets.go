package main

import (
	"fmt"
	"github.com/spf13/pflag"
	"io"
	"os"
	"strings"
)

// Selection uses the real ACP flag arity, so a launch argument or label which
// spells --presets remains an operand. No callbacks or support reads run here.
func acpPresetsSelectorTokens(args []string, flags *pflag.FlagSet) (verb string, count int) {
	for i := 0; i < len(args); i++ {
		token := args[i]
		if token == "--" {
			break
		}
		if strings.HasPrefix(token, "--") {
			name, _, inline := strings.Cut(token[2:], "=")
			flag := flags.Lookup(name)
			if flag != nil && name == "presets" {
				count++
			}
			if flag != nil && !inline && flag.NoOptDefVal == "" && i+1 < len(args) {
				i++
			}
			continue
		}
		if strings.HasPrefix(token, "-") && token != "-" {
			short := token[1:]
			for j := 0; j < len(short); j++ {
				flag := flags.ShorthandLookup(short[j : j+1])
				if flag == nil {
					break
				}
				if flag.NoOptDefVal == "" {
					if j == len(short)-1 && i+1 < len(args) {
						i++
					}
					break
				}
			}
			continue
		}
		if verb == "" {
			verb = token
		}
	}
	return verb, count
}

// Invalid selected invocations stay here too, before startup's cleanup, dotenv
// and preferences. Registration is never dispatched through this passive path.
func tryACPPresets(args []string) (bool, int) {
	potential := false
	for _, arg := range args {
		if arg == "--presets" || strings.HasPrefix(arg, "--presets=") {
			potential = true
			break
		}
	}
	if !potential {
		return false, 0
	}
	root := newRootCmd()
	cmd, _, err := root.Find([]string{"acp"})
	if err != nil || cmd.Name() != "acp" {
		return false, 0
	}
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.InitDefaultHelpFlag()
	verb, count := acpPresetsSelectorTokens(args, cmd.Flags())
	if verb != "acp" || count == 0 {
		return false, 0
	}
	refusal := func() (bool, int) {
		fmt.Fprintln(os.Stderr, "commandem: invalid acp --presets invocation; use acp ls --presets [--json]")
		return true, 2
	}
	if err := cmd.ParseFlags(args); err != nil || count != 1 {
		return refusal()
	}
	pos := cmd.Flags().Args()
	if len(pos) < 1 || pos[0] != "acp" {
		return refusal()
	}
	selected, _ := cmd.Flags().GetBool("presets")
	if !selected {
		return refusal()
	}
	help, _ := cmd.Flags().GetBool("help")
	if help {
		cmd.SetOut(os.Stdout)
		cmd.SetErr(os.Stderr)
		if err := cmd.Help(); err != nil {
			return refusal()
		}
		return true, 0
	}
	if len(pos) != 1 && (len(pos) != 2 || pos[1] != "ls") {
		return refusal()
	}
	return true, cmdAcp(cmd, []string{"ls"})
}
