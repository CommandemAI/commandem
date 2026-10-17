package theme

import (
	"errors"
	"os"
)

// Builtins are complete Commandem palettes available on every installation.
// Their names are prefixed so an imported editor theme cannot silently replace
// one. They use the same normalized Theme model as imports, which keeps the
// renderer and verification path identical.
func Builtins() []Theme {
	themes := []Theme{
		builtin("Commandem Midnight", "dark", "#0b1020", "#dbe7ff", "#7c9cff"),
		builtin("Commandem Carbon", "dark", "#15171a", "#e8eaed", "#8ab4f8"),
		builtin("Commandem Aurora", "dark", "#10221c", "#d7f5e8", "#4dd5a7"),
		builtin("Commandem Ember", "dark", "#211512", "#f3dfd3", "#ff8a5b"),
		builtin("Commandem Dusk", "dark", "#211a2d", "#ece1ff", "#c792ea"),
		builtin("Commandem Paper", "light", "#f7f5ef", "#272822", "#356ae6"),
		builtin("Commandem Glacier", "light", "#edf6fb", "#163449", "#007c9e"),
		builtin("Commandem Sandstone", "light", "#fbf3e4", "#3d3025", "#b55d2a"),
	}
	// Every built-in defaults to the glass capsule toolbar (owner decision
	// 2026-10-15, docs/toolbar-style-mockups.html: "Glass capsule default,
	// underline as the compact option") EXCEPT Carbon, which deliberately
	// opts into underline: it is modeled on IBM's Carbon Design System, the
	// flat, dense, enterprise-developer-tool aesthetic the mockup's
	// underline style was built for ("reads like Linear/VS Code... more
	// pro tool" vs the other seven palettes' softer, roomier names).
	for i := range themes {
		if themes[i].Name == "Commandem Carbon" {
			themes[i].Chrome = &Chrome{ToolbarStyle: ToolbarStyleUnderline}
		}
	}
	return themes
}

func builtin(name, appearance, background, foreground, accent string) Theme {
	darkANSI := []string{
		"#1a1d24", "#ff6b6b", "#63d48a", "#e7c75f", "#6ea8fe", "#d782ff", "#5ed3d3", "#d9dce3",
		"#747985", "#ff8585", "#7bea9f", "#f5da78", "#8bb9ff", "#e49bff", "#7ce5e5", "#ffffff",
	}
	lightANSI := []string{
		"#1f2430", "#b3261e", "#137333", "#7a5d00", "#185abc", "#7b1fa2", "#00796b", "#d6d9df",
		"#5f6368", "#d93025", "#188038", "#9a6d00", "#1967d2", "#8e24aa", "#00897b", "#ffffff",
	}
	ansi := darkANSI
	if appearance == "light" {
		ansi = lightANSI
	}
	return Theme{
		Name:       name,
		Appearance: appearance,
		Background: background,
		Foreground: foreground,
		Accent:     accent,
		EditorBG:   background,
		EditorFG:   foreground,
		TermBG:     background,
		TermFG:     foreground,
		ANSI:       append([]string(nil), ansi...),
		Status: Status{
			Good: ansi[2], Warn: ansi[3], Bad: ansi[1], Info: ansi[6],
		},
		Syntax: Syntax{
			Comment: ansi[8], String: ansi[2], Keyword: ansi[5], Number: ansi[3],
			Function: ansi[4], Type: ansi[6], Variable: foreground, Constant: ansi[3],
		},
		Surfaces: Surfaces{
			Base: background, Surface: blendHex(background, foreground, 0.06),
			Elevated: blendHex(background, foreground, 0.12),
			Sidebar:  blendHex(background, foreground, 0.03),
			Inset:    blendHex(background, "#000000", 0.06),
		},
		Source: "commandem:builtin",
	}
}

// EnsureBuiltins materializes the bundled palettes for the app, whose
// first-paint path reads normalized theme JSON directly without a subprocess.
// Existing files win so this never overwrites an imported or user-edited file.
func EnsureBuiltins() error {
	for _, th := range Builtins() {
		if _, err := os.Stat(Path(th.Name)); err == nil {
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := Save(th); err != nil {
			return err
		}
	}
	return nil
}
