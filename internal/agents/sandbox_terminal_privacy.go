package agents

import (
	"path/filepath"

	"github.com/CommandemAI/commandem/internal/support"
)

func terminalSandboxReadDenials() []string {
	root := support.Dir()
	if root == "" {
		return nil
	}
	// Session markers, nonces, evidence, scrollback, and saved commands carry private
	// command and output data. Sharing policy, the audit log, and pending
	// requests are owner-side records and have no direct agent reader.
	return []string{
		filepath.Join(root, "terminal-sessions"),
		filepath.Join(root, "terminal-evidence"),
		filepath.Join(root, "terminal-scrollback"),
		filepath.Join(root, "terminal-commands.json"),
		filepath.Join(root, "terminal-share.json"),
		filepath.Join(root, "terminal-access.jsonl"),
		filepath.Join(root, "terminal-requests"),
	}
}
