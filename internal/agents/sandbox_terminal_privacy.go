package agents

import (
	"os"
	"path/filepath"

	"github.com/CommandemAI/commandem/internal/support"
)

func terminalSandboxReadDenials() []string {
	// Every chat's scratch (and its push signing key) lives under the app
	// TMPDIR's chat folder, which sandboxed agents are granted. Deny the whole
	// folder to every provider sandbox built from this list; the Claude chat
	// floor re-allows only its own scratch (final review 2026-12-09).
	var chats []string
	if resolved, err := filepath.EvalSymlinks(os.TempDir()); err == nil {
		chats = append(chats, filepath.Join(resolved, "cmdm-chats"))
	} else {
		chats = append(chats, chatScratchBase())
	}
	root := support.Dir()
	if root == "" {
		return chats
	}
	// Session markers, nonces, evidence, scrollback, and saved commands carry private
	// command and output data. Sharing policy, the audit log, and pending
	// requests are owner-side records and have no direct agent reader.
	return append(chats,
		filepath.Join(root, "terminal-sessions"),
		filepath.Join(root, "terminal-evidence"),
		filepath.Join(root, "terminal-scrollback"),
		filepath.Join(root, "terminal-commands.json"),
		filepath.Join(root, "terminal-share.json"),
		filepath.Join(root, "terminal-access.jsonl"),
		filepath.Join(root, "terminal-requests"),
	)
}
