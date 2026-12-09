// Package agentinstall is the ONE vetted install catalog behind `commandem
// setup agents`: per agent, how it is installed (npm package, a vendor script,
// or manual only), where its docs live, which binary it provides, and how far
// Commandem supports it. It also holds the small, pure install primitives
// (registry lookup, pinned npm argv, bounded script download with sha256,
// install receipts). It never installs anything itself and never reads
// credentials; the verb owns confirmation and execution.
//
// Nothing here is a trust anchor. A catalog entry names the source Commandem
// will show the owner before running; it does not certify that source.
package agentinstall

import (
	"path"
	"strings"
)

// Support is how far Commandem drives an agent. The strings are a wire
// vocabulary (setup agents --json), so they are stable.
type Support string

const (
	SupportFull         Support = "full"
	SupportExperimental Support = "experimental"
	SupportOpenOnly     Support = "open-only"
	SupportNone         Support = "not-supported"
)

// Method is the installer family. Manual means Commandem has no vetted
// automated route and only shows the vendor's documented one.
type Method string

const (
	MethodNPM    Method = "npm"
	MethodScript Method = "script"
	MethodManual Method = "manual"
)

type Entry struct {
	ID     string
	Label  string
	Binary string
	Method Method

	// npm: the package and the publisher the catalog expects. An empty
	// NPMPublisher means "not pinned": the registry's reported publisher is
	// shown but nothing is compared.
	NPMPackage   string
	NPMPublisher string

	// script: the installer URL, environment that asks it not to edit shell
	// profiles, and where it is expected to put the binary (relative to HOME).
	ScriptURL string
	// ScriptSHA256 is the reviewed hash of ScriptURL's content. Empty means no
	// route has been reviewed: the script is not run unattended and the
	// first-run card shows the official link instead. A vendor change makes the
	// hash mismatch and the install refuse, which is the intended fail-safe.
	ScriptSHA256       string
	ScriptEnv          []string
	ExpectedHomeBinary string
	// EditsShellProfile is true when the vendor script itself edits the user's
	// shell profile (adds the binary to PATH, may remove old aliases). The plan
	// must say so, naming the file, before the owner confirms.
	EditsShellProfile bool

	// manual: the vendor's documented route, shown, never run.
	ManualHint string

	DocsURL     string
	Support     Support
	SupportNote string
}

// ScriptReviewed reports whether a script entry carries a reviewed hash.
func (e Entry) ScriptReviewed() bool { return e.Method == MethodScript && e.ScriptSHA256 != "" }

// Catalog returns independent values in stable display order.
func Catalog() []Entry {
	return []Entry{
		{ID: "claude", Label: "Claude Code", Binary: "claude", Method: MethodNPM, NPMPackage: "@anthropic-ai/claude-code",
			DocsURL: "https://docs.claude.com/en/docs/claude-code/setup", Support: SupportFull,
			SupportNote: "Chat, autopilot, approvals and the guardrail floor all work through Commandem."},
		{ID: "codex", Label: "OpenAI Codex", Binary: "codex", Method: MethodNPM, NPMPackage: "@openai/codex",
			DocsURL: "https://github.com/openai/codex", Support: SupportFull,
			SupportNote: "Chat, autopilot and approvals work under Codex's own sandbox."},
		{ID: "gemini", Label: "Gemini", Binary: "gemini", Method: MethodNPM, NPMPackage: "@google/gemini-cli",
			DocsURL: "https://github.com/google-gemini/gemini-cli", Support: SupportFull,
			SupportNote: "Chat and approvals work; account status is local configuration only."},
		{ID: "antigravity", Label: "Antigravity", Binary: "agy", Method: MethodScript,
			// Reviewed 2026-12-09 (242 lines): no sudo; writes ~/.local/bin/agy and
			// ~/.cache/antigravity/staging; fetches the latest binary from the vendor
			// manifest and checks its sha512; clears the quarantine attribute; then
			// runs "agy install", which edits the shell profile.
			ScriptURL:          "https://antigravity.google/cli/install.sh",
			ScriptSHA256:       "62966c07365423bd4dc209355060744058fb30d60f5323e2d360e39de64e5042",
			ExpectedHomeBinary: ".local/bin/agy",
			EditsShellProfile:  true,
			DocsURL:            "https://antigravity.google/docs/install/?tab=cli", Support: SupportFull,
			SupportNote: "Chat works with Antigravity's native headless permissions; it updates itself."},
		{ID: "grok", Label: "Grok Build", Binary: "grok", Method: MethodNPM, NPMPackage: "@xai-official/grok", NPMPublisher: "xai-security",
			DocsURL: "https://x.ai/cli", Support: SupportExperimental,
			SupportNote: "Experimental: interactive chat with approvals only; no autopilot, resume or steering."},
		{ID: "copilot", Label: "Copilot CLI (ACP, preview)", Binary: "copilot", Method: MethodNPM, NPMPackage: "@github/copilot",
			DocsURL: "https://github.com/github/copilot-cli", Support: SupportExperimental,
			SupportNote: "Preview: chat through GitHub's ACP server (copilot --acp), registered as acp:copilot. Native permission coverage is unverified."},
		{ID: "opencode", Label: "OpenCode (ACP, preview)", Binary: "opencode", Method: MethodManual,
			ManualHint: "npm i -g opencode-ai, or brew install sst/tap/opencode (see the OpenCode docs).",
			DocsURL:    "https://opencode.ai/docs/acp/", Support: SupportExperimental,
			SupportNote: "Preview: chat through OpenCode's ACP server (opencode acp), registered as acp:opencode. Installed-version compatibility is unverified."},
		{ID: "cursor", Label: "Cursor CLI (ACP, preview)", Binary: "cursor-agent", Method: MethodManual,
			ManualHint: "Install the Cursor CLI from cursor.com/cli; Commandem does not run its installer.",
			DocsURL:    "https://cursor.com/docs/cli/acp", Support: SupportExperimental,
			SupportNote: "Preview: chat through Cursor's ACP server (cursor-agent acp), registered as acp:cursor. Native permission coverage is unverified."},
		{ID: "goose", Label: "Block Goose", Binary: "goose", Method: MethodManual,
			ManualHint: "brew install block-goose-cli (not pressly/goose, which shares the name).",
			DocsURL:    "https://github.com/aaif-goose/goose", Support: SupportOpenOnly,
			SupportNote: "Commandem can open a project in it; chat and autopilot are not wired."},
		{ID: "aider", Label: "Aider", Binary: "aider", Method: MethodManual,
			ManualHint: "pipx install aider-chat",
			DocsURL:    "https://aider.chat/docs/install.html", Support: SupportOpenOnly,
			SupportNote: "Commandem can open a project in it; chat and autopilot are not wired."},
		{ID: "muse", Label: "Meta Muse", Binary: "muse", Method: MethodScript,
			ScriptURL: "https://dev.meta.ai/install.sh", ScriptEnv: []string{"MUSE_NO_MODIFY_PATH=1"},
			ExpectedHomeBinary: ".local/bin/muse",
			DocsURL:            "https://dev.meta.ai", Support: SupportExperimental,
			SupportNote: "Experimental: interactive chat with approvals and read-only plan mode; no autopilot, bypass or named accounts. Not yet verified against a signed-in session."},
	}
}

func Lookup(id string) (Entry, bool) {
	for _, e := range Catalog() {
		if strings.EqualFold(e.ID, id) {
			return e, true
		}
	}
	return Entry{}, false
}

// ShellProfile names the profile file a vendor script would edit for the
// given $SHELL, as a home-relative path, or "your shell profile" when the
// shell is unknown.
func ShellProfile(shell string) string {
	switch path.Base(shell) {
	case "zsh":
		return "~/.zshrc"
	case "bash":
		return "~/.bash_profile"
	case "fish":
		return "~/.config/fish/config.fish"
	}
	return "your shell profile"
}
