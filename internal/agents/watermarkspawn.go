package agents

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/CommandemAI/commandem/internal/watermarkhook"
)

// watermarkChatArgs is called after permission/tier argv construction. The
// optional hook is scoped to this actual physical working folder, never a
// guessed ancestor, and has no authority in ephemeral or unattended sessions.
func watermarkChatArgs(opts ChatOpts, args []string) ([]string, error) {
	privacy := strings.TrimSpace(opts.PrivacyMode)
	if opts.WorkingDir == "" || opts.Incognito || opts.Unattended ||
		(privacy != "" && privacy != "standard") ||
		os.Getenv("COMMANDEM_AGENT_RUN") == "1" || os.Getenv("COMMANDEM_PLUGIN") == "1" {
		return args, nil
	}
	// Resolve before Abs/Clean so a literal symlink/../ component retains OS
	// semantics. No project or hook state is changed by this lookup.
	root, err := filepath.EvalSymlinks(opts.WorkingDir)
	if err == nil {
		root, err = filepath.Abs(root)
	}
	if err != nil {
		// No resolvable folder means no binding can apply; never fail chat.
		fmt.Fprintln(os.Stderr, "commandem: watermark hook skipped; working folder is unavailable")
		return args, nil
	}
	self, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("chat: watermark receiver is unavailable")
	}
	command, err := watermarkhook.Spawn(root, self)
	if err != nil {
		return nil, fmt.Errorf("chat: configured watermark hook is unavailable; rebind it or select Off in project Properties")
	}
	return watermarkHookArgs(args, command)
}
