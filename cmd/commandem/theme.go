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
	"path/filepath"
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
	result := importThemePaths(paths)
	if jsonOut {
		return emitJSON(map[string]any{"imported": result.imported, "skipped": result.skipped, "names": result.names})
	}
	if len(paths) == 0 {
		fmt.Println("No VS Code themes found (looked in VS Code / Cursor / VSCodium app bundles + ~/.vscode/extensions etc.).")
		return 0
	}
	fmt.Printf("Imported %d unique theme(s) from your editors (%d skipped or duplicated).\n", result.imported, result.skipped)
	fmt.Println("Pick one in Settings -> Appearance -> Theme, or `commandem theme use \"<name>\"`.")
	return 0
}

type themeImportResult struct {
	imported int
	skipped  int
	names    []string
}

// importThemePaths is the deterministic core behind import --all. VS Code and
// Cursor often carry the same extension, so equal slugs count once rather than
// claiming several imports that overwrite the same stored file.
func importThemePaths(paths []string) themeImportResult {
	imported, skipped := 0, 0
	var names []string
	seen := map[string]bool{}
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
		if t.Name == "imported" {
			t.Name = themeNameFromPath(p)
		}
		slug := theme.Slug(t.Name)
		if seen[slug] {
			skipped++
			continue // the same extension is often installed in VS Code and Cursor
		}
		seen[slug] = true
		if theme.Save(t) != nil {
			skipped++
			continue
		}
		imported++
		names = append(names, t.Name)
	}
	return themeImportResult{imported: imported, skipped: skipped, names: names}
}

func themeNameFromPath(path string) string {
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	words := strings.FieldsFunc(base, func(r rune) bool { return r == '-' || r == '_' || r == '.' })
	for i, word := range words {
		if word != "" {
			words[i] = strings.ToUpper(word[:1]) + word[1:]
		}
	}
	if len(words) == 0 {
		return "Imported"
	}
	return strings.Join(words, " ")
}

func themeUse(name string) int {
	if err := theme.EnsureBuiltins(); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: install built-in themes: %v\n", err)
		return 1
	}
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
	if err := theme.EnsureBuiltins(); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: install built-in themes: %v\n", err)
		return 1
	}
	names := theme.List()
	active := theme.Active()
	if jsonOut {
		return emitJSON(map[string]any{"themes": names, "items": theme.Summaries(), "active": active})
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
