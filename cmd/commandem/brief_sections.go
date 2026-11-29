package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/brief"
)

// exitBriefConflict is the exit code of a section write whose --expect-hash no
// longer matches the file, so a shell can tell "re-read and retry" from a
// plain failure.
const exitBriefConflict = 3

// briefSectionsRequested reports whether any section flag is set.
func briefSectionsRequested(cmd *cobra.Command) bool {
	for _, f := range []string{"sections", "section-set", "section-add", "section-delete"} {
		if cmd.Flags().Changed(f) {
			return true
		}
	}
	return false
}

// cmdBriefSections serves `brief --sections` and the hash-guarded section
// writes. It touches only the directives.md source, never a project's
// CLAUDE.md (propagation stays the explicit `brief --apply`).
func cmdBriefSections(cmd *cobra.Command) int {
	fl := cmd.Flags()
	asJSON, _ := fl.GetBool("json")
	fail := func(code int, err error) int {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return code
	}
	emit := func(key string, v any) int {
		b, err := json.MarshalIndent(map[string]any{key: v}, "", "  ")
		if err != nil {
			return fail(1, err)
		}
		fmt.Println(string(b))
		return 0
	}

	if listing, _ := fl.GetBool("sections"); listing {
		doc, err := brief.ReadSections()
		if err != nil {
			return fail(1, err)
		}
		if asJSON {
			b, _ := json.MarshalIndent(doc, "", "  ")
			fmt.Println(string(b))
			return 0
		}
		for _, s := range doc.Sections {
			fmt.Printf("  %-32s %s\n", s.ID, s.Title)
		}
		fmt.Printf("commandem: hash %s\n", doc.Hash)
		return 0
	}

	edit := brief.SectionEdit{}
	switch {
	case fl.Changed("section-set"):
		edit.Action = "replace"
		edit.ID, _ = fl.GetString("section-set")
		edit.Title, _ = fl.GetString("title")
	case fl.Changed("section-add"):
		edit.Action = "add"
		edit.Title, _ = fl.GetString("section-add")
	case fl.Changed("section-delete"):
		edit.Action = "delete"
		edit.ID, _ = fl.GetString("section-delete")
		if yes, _ := fl.GetBool("yes"); !yes {
			return fail(1, errors.New("deleting a directive section needs --yes (the previous file is kept as directives.md.bak)"))
		}
	}
	if edit.Action != "delete" {
		src, _ := fl.GetString("body-file")
		if src == "" {
			return fail(1, errors.New("--body-file <path|-> is required with --section-set and --section-add"))
		}
		var b []byte
		var err error
		if src == "-" {
			b, err = io.ReadAll(os.Stdin)
		} else {
			b, err = os.ReadFile(src)
		}
		if err != nil {
			return fail(1, fmt.Errorf("read body: %w", err))
		}
		edit.Body = string(b)
	}
	hash, _ := fl.GetString("expect-hash")
	res, err := brief.WriteSection(hash, edit)
	switch {
	case errors.Is(err, brief.ErrSectionConflict):
		return fail(exitBriefConflict, err)
	case err != nil:
		return fail(1, err)
	}
	if asJSON {
		return emit("written", res)
	}
	fmt.Printf("commandem: %s section %q; previous file kept at %s\n", res.Action, res.ID, res.Backup)
	fmt.Println("commandem: run `commandem brief --apply` to propagate it into your projects.")
	return 0
}
