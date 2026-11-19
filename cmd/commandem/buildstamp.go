package main

import (
	"runtime/debug"

	"github.com/CommandemAI/commandem/internal/agents"
)

// Every receipt records the binary that wrote it (stage 1 Links). The full VCS
// revision comes from the toolchain's build info; it is empty for a binary
// built without VCS stamping, which reads honestly as unknown.
func init() {
	commit := ""
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, s := range bi.Settings {
			if s.Key == "vcs.revision" {
				commit = s.Value
			}
		}
	}
	agents.SetBuildStamp(resolveVersion(), commit)
}
