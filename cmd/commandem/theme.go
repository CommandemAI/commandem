package main

// `commandem theme` -- the full-palette theme engine + VS Code theme import.
// Import a VS Code color-theme .json and the app applies its palette to the
// terminal (16-color ANSI), the editor (bg/fg + syntax), the accent, and the
// chrome. The CLI parses + stores; the app reads the active theme and applies.
//
//	commandem theme import dracula.json [--name Dracula] [--use]
//	commandem theme ls
//	commandem theme use Dracula        # activate (--none to revert to presets)
//	commandem theme show [<name>]      # show a theme (default: the active one)

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/theme"
)

func cmdTheme(cmd *cobra.Command, args []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")

	if len(args) == 0 || args[0] == "ls" || args[0] == "list" {
		return themeList(jsonOut)
	}
	switch args[0] {
	case "import":
		if all, _ := cmd.Flags().GetBool("all"); all {
			return themeImportAll(jsonOut)
		}
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "commandem: `theme import` needs a .json file (or --all to import every installed VS Code theme).")
			return 2
		}
		name, _ := cmd.Flags().GetString("name")
		use, _ := cmd.Flags().GetBool("use")
		return themeImport(args[1], name, use, jsonOut)
	case "use":
		none, _ := cmd.Flags().GetBool("none")
		if none {
			if err := theme.SetActive(""); err != nil {
				fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
				return 1
			}
			fmt.Println("commandem: theme cleared -- the preset appearance/accent applies.")
			return 0
		}
		if len(args) < 2 {
			fmt.Fprintf(os.Stderr, "commandem: `theme use` needs a theme name (%s) or --none.\n", strings.Join(theme.List(), ", "))
			return 2
		}
		return themeUse(args[1])
	case "show":
		name := theme.Active()
		if len(args) > 1 {
			name = args[1]
		}
		if name == "" {
			if jsonOut {
				return emitJSON(map[string]any{"active": nil})
			}
			fmt.Println("No active theme (the preset appearance/accent applies). Import one: `commandem theme import <file.json>`.")
			return 0
		}
		return themeShow(name, jsonOut)
	default:
		// Bare name -> show it.
		return themeShow(args[0], jsonOut)
	}
}

func themeImport(path, name string, use, jsonOut bool) int {
	data, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: read %s: %v\n", path, err)
		return 1
	}
	t, err := theme.ImportVSCode(data, name)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if err := theme.Save(t); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: save theme: %v\n", err)
		return 1
	}
	if use {
		if err := theme.SetActive(t.Name); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: activate theme: %v\n", err)
			return 1
		}
	}
	if jsonOut {
		return emitJSON(map[string]any{"theme": t, "active": use})
	}
	fmt.Printf("Imported %q (%s) from %s.\n", t.Name, t.Appearance, path)
	printPalette(t)
	if use {
		fmt.Println("\nActivated. Relaunch the app (or it picks it up on next start) to see it.")
	} else {
		fmt.Printf("\nActivate it: `commandem theme use %q`\n", t.Name)
	}
	return 0
}

// themeImportAll discovers + imports every installed VS Code color theme.
func themeImportAll(jsonOut bool) int {
	paths := theme.DiscoverVSCode()
	imported, skipped := 0, 0
	var names []string
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			skipped++
			continue
		}
		t, err := theme.ImportVSCode(data, "")
		if err != nil {
			skipped++ // icon theme / token-only / include-only (no colors) -- expected
			continue
		}
		if theme.Save(t) != nil {
			skipped++
			continue
		}
		imported++
		names = append(names, t.Name)
	}
	if jsonOut {
		return emitJSON(map[string]any{"imported": imported, "skipped": skipped, "names": names})
	}
	if len(paths) == 0 {
		fmt.Println("No VS Code themes found (looked in VS Code / Cursor / VSCodium app bundles + ~/.vscode/extensions etc.).")
		return 0
	}
	fmt.Printf("Imported %d theme(s) from your editors (%d skipped: icon/token-only/unparseable).\n", imported, skipped)
	fmt.Println("Pick one in Settings -> Appearance -> Theme, or `commandem theme use \"<name>\"`.")
	return 0
}

func themeUse(name string) int {
	if _, err := theme.Load(name); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: no theme %q (%s). Import one first.\n", name, strings.Join(theme.List(), ", "))
		return 1
	}
	if err := theme.SetActive(name); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	fmt.Printf("commandem: theme %q active. Relaunch the app to apply it.\n", name)
	return 0
}

func themeList(jsonOut bool) int {
	names := theme.List()
	active := theme.Active()
	if jsonOut {
		return emitJSON(map[string]any{"themes": names, "active": active})
	}
	if len(names) == 0 {
		fmt.Println("No imported themes. Import a VS Code theme: `commandem theme import <file.json>`.")
		return 0
	}
	fmt.Println("Imported themes:")
	for _, n := range names {
		mark := "  "
		if n == active {
			mark = "> "
		}
		fmt.Printf("%s%s\n", mark, n)
	}
	if active == "" {
		fmt.Println("\n  Active: none (preset appearance/accent). Activate: `commandem theme use <name>`.")
	}
	return 0
}

func themeShow(name string, jsonOut bool) int {
	t, err := theme.Load(name)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: no theme %q (%s).\n", name, strings.Join(theme.List(), ", "))
		return 1
	}
	if jsonOut {
		return emitJSON(map[string]any{"theme": t, "active": theme.Active() == theme.Slug(name)})
	}
	fmt.Printf("%s (%s)\n", t.Name, t.Appearance)
	printPalette(t)
	return 0
}

func printPalette(t theme.Theme) {
	fmt.Printf("  background %s   foreground %s   accent %s\n", t.Background, t.Foreground, t.Accent)
	fmt.Printf("  terminal   bg %s  fg %s\n", t.TermBG, t.TermFG)
	fmt.Printf("  ansi       %s\n", strings.Join(t.ANSI[:8], " "))
	fmt.Printf("             %s\n", strings.Join(t.ANSI[8:], " "))
	fmt.Printf("  syntax     comment %s  string %s  keyword %s  function %s  type %s\n",
		t.Syntax.Comment, t.Syntax.String, t.Syntax.Keyword, t.Syntax.Function, t.Syntax.Type)
}
