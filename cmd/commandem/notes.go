package main

// `polaris notes` is a per-project scratchpad stored in the support
// directory. Notes are timestamped markdown lines appended to a
// per-project file; show mode cats the file, clear mode deletes it,
// and bare `polaris notes` lists all projects with notes.

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/example-org/private-repo/internal/store"
	"github.com/example-org/private-repo/internal/support"
)

func cmdNotes(cmd *cobra.Command, args []string) int {
	clear, _ := cmd.Flags().GetBool("clear")
	positional := args

	notesDir := support.Path("notes")
	if notesDir == "" {
		fmt.Fprintln(os.Stderr, "commandem: could not resolve support directory.")
		return 1
	}

	// No pattern: list all projects with notes.
	if len(positional) == 0 {
		return listAllNotes(notesDir)
	}

	// Resolve the project.
	pattern := positional[0]
	p, code := resolveProject(pattern)
	if p == nil {
		return code
	}
	slug := slugFromName(p.Name)
	path := filepath.Join(notesDir, slug+".md")

	// Clear mode.
	if clear {
		if err := os.Remove(path); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				fmt.Printf("No notes for %s (nothing to clear).\n", p.Name)
				return 0
			}
			fmt.Fprintf(os.Stderr, "commandem: remove notes: %v\n", err)
			return 1
		}
		fmt.Printf("Cleared notes for %s.\n", p.Name)
		return 0
	}

	// Append mode: remaining positionals are the note text.
	if len(positional) > 1 {
		text := strings.Join(positional[1:], " ")
		ts := time.Now().Format("2006-01-02 15:04")
		line := fmt.Sprintf("- [%s] %s", ts, text)
		if err := store.AppendLine(path, []byte(line), 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: write note: %v\n", err)
			return 1
		}
		fmt.Printf("Note added to %s.\n", p.Name)
		return 0
	}

	// Show mode: print the notes file.
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			fmt.Printf("No notes for %s.\n", p.Name)
			return 0
		}
		fmt.Fprintf(os.Stderr, "commandem: read notes: %v\n", err)
		return 1
	}
	content := strings.TrimSpace(string(data))
	if content == "" {
		fmt.Printf("No notes for %s.\n", p.Name)
		return 0
	}
	fmt.Printf("%s\n%s\n", p.Name, content)
	return 0
}

// listAllNotes scans the notes directory and prints projects that have
// non-empty note files.
func listAllNotes(notesDir string) int {
	entries, err := os.ReadDir(notesDir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			fmt.Println("No notes for any project.")
			return 0
		}
		fmt.Fprintf(os.Stderr, "commandem: read notes dir: %v\n", err)
		return 1
	}
	found := 0
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".md" {
			continue
		}
		path := filepath.Join(notesDir, e.Name())
		data, err := os.ReadFile(path)
		if err != nil || len(strings.TrimSpace(string(data))) == 0 {
			continue
		}
		name := strings.TrimSuffix(e.Name(), ".md")
		lines := strings.Split(strings.TrimSpace(string(data)), "\n")
		fmt.Printf("%s (%d note(s))\n", name, len(lines))
		found++
	}
	if found == 0 {
		fmt.Println("No notes for any project.")
	}
	return 0
}
