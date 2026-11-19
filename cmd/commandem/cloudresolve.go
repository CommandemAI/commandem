package main

import (
	"fmt"
	"os"

	"github.com/CommandemAI/commandem/internal/claudebin"
)

// cmdResolveClaudeBin prints the resolved absolute path to the `claude`
// binary, one line, no trailing content -- the ONE place that resolution
// happens (claudebin.Path(), the same lookup every other verb already
// trusts), so a caller never re-implements or drifts from it.
//
// Built for the menubar app's in-app cloud-session dispatch (mission 276's
// sibling; the app's own SwiftTerm LocalProcess spawns `claude --cloud`
// directly, off-screen, with no external Terminal.app -- see
// menubar/Sources/CommandemMenuBar/CloudDispatch.swift). The app is a
// separate Swift process with no Go import path to internal/claudebin, and
// duplicating its lookup order (checking /opt/homebrew/bin before PATH, the
// COMMANDEM_CLAUDE_BIN override) in Swift would be exactly the
// dual-source-of-truth drift this codebase's doctrine avoids elsewhere.
// Hidden: an internal contract between the two processes, not a user verb.
func cmdResolveClaudeBin(args []string) int {
	path := claudebin.Path()
	if path == "" {
		fmt.Fprintln(os.Stderr, "commandem: "+claudebin.NotFoundMsg)
		return 1
	}
	fmt.Println(path)
	return 0
}
