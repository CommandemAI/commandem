package main

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"

	privacydata "github.com/CommandemAI/commandem/internal/privacy"
	"github.com/CommandemAI/commandem/internal/secrets"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/terminals"
	"github.com/CommandemAI/commandem/internal/termshare"
	"github.com/spf13/cobra"
)

const blocksDefaultLast, blocksMaxLast = 20, 200

var blocksTabRe = regexp.MustCompile(`^[a-f0-9]{24}$`)

// blocksShareEntry mirrors one tab's entry in terminal-share.json (design
// 2.1, item 4). It is read here with the same rules as the read verb:
// an absent entry means owner tabs are not shared and agent-origin tabs are;
// a taken-over agent tab is an owner tab.
//
// Reconcile with slice B when it lands: replace blocksShared and
// blocksOrigin with termshare.EffectiveShared / EffectiveOrigin over
// termshare.LoadShare() (same file, same rules), and use terminals.Manager.Meta.
type blocksShareEntry struct {
	Shared      bool   `json:"shared"`
	TakenOverAt string `json:"taken_over_at"`
}

// blocksShareState loads terminal-share.json. Anything unreadable fails
// closed: nothing is shared.
func blocksShareState() map[string]blocksShareEntry {
	tabs := map[string]blocksShareEntry{}
	path := support.Path("terminal-share.json")
	if path == "" {
		return tabs
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return tabs
	}
	var f struct {
		Tabs map[string]blocksShareEntry `json:"tabs"`
	}
	if json.Unmarshal(b, &f) != nil || f.Tabs == nil {
		return tabs
	}
	return f.Tabs
}

func blocksShared(state map[string]blocksShareEntry, tab, origin string) bool {
	if e, ok := state[tab]; ok {
		return e.Shared
	}
	return origin == "agent"
}

func blocksOrigin(state map[string]blocksShareEntry, tab, origin string) string {
	if e, ok := state[tab]; ok && e.TakenOverAt != "" {
		return "owner"
	}
	if origin == "agent" {
		return "agent"
	}
	return "owner"
}

var blocksIdentRe = regexp.MustCompile(`[^A-Za-z0-9._:@/ -]`)

// blocksIdent bounds a requester name taken from the (forgeable) environment.
func blocksIdent(s string) string {
	s = strings.TrimSpace(blocksIdentRe.ReplaceAllString(s, ""))
	if len(s) > 64 {
		s = s[:64]
	}
	return s
}

// blocksPlain makes marks text safe to print: no control bytes or escape
// sequences, newlines and tabs flattened to spaces.
func blocksPlain(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return ' '
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) || r == utf8.RuneError:
			return -1
		}
		return r
	}, s)
	return s
}

// blocksReceipt appends one content-free access row. A refusal is refused
// even if the row cannot be written; a served read is released only after.
func blocksReceipt(project, tab, origin, text, result, reason string, unattended bool, redactions int) error {
	a := termshare.NewAccess(termshare.AccessBlocks, project, "", origin, text)
	if blocksTabRe.MatchString(tab) {
		a.Tab = tab
	}
	agent, lane := os.Getenv("COMMANDEM_CHAT_AGENT"), os.Getenv("COMMANDEM_CHAT_ADDRESS")
	a.Requester = termshare.Requester{Agent: blocksIdent(agent), Lane: blocksIdent(lane), Via: "cli"}
	a.Result, a.Reason, a.Unattended, a.Redactions = result, reason, unattended, redactions
	return termshare.AppendAccess(a)
}

func blocksRefuse(project, tab, origin, reason, msg string, unattended bool) int {
	_ = blocksReceipt(project, tab, origin, "", termshare.ResultRefused, reason, unattended, 0)
	fmt.Fprintln(os.Stderr, "commandem: terminal blocks "+msg)
	return 1
}

// cmdTerminalBlocks prints the recent command blocks (command, directory, exit
// code, duration) of one terminal tab, built from the marks file its shell
// integration appends to. It applies the same gate as `terminal read`: a
// plugin or restricted project is refused, only a shared tab (or an
// agent-origin one) is served, command text and directories are masked
// whatever COMMANDEM_NO_REDACT says, and a content-free row is logged before
// anything is released. An unattended run may read (owner decision 3) and the
// row says so.
func cmdTerminalBlocks(cmd *cobra.Command, args []string) int {
	if runtime.GOOS != "darwin" {
		fmt.Fprintln(os.Stderr, "commandem: persistent terminal holders require macOS screen")
		return 1
	}
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem terminal blocks <pattern> --tab <id> [--last N] [--json]")
		return 2
	}
	tab, _ := cmd.Flags().GetString("tab")
	last, _ := cmd.Flags().GetInt("last")
	asJSON, _ := cmd.Flags().GetBool("json")
	if !blocksTabRe.MatchString(tab) {
		fmt.Fprintln(os.Stderr, "commandem: terminal blocks needs --tab <id> (see: commandem open --shell-session list <pattern>)")
		return 2
	}
	if last < 0 || last > blocksMaxLast {
		fmt.Fprintf(os.Stderr, "commandem: --last must be between 1 and %d\n", blocksMaxLast)
		return 2
	}
	if last == 0 {
		last = blocksDefaultLast
	}
	cfg, code := resolveConfig(args[0])
	if cfg == nil {
		return code
	}
	unattended := os.Getenv("COMMANDEM_AGENT_RUN") == "1"
	if os.Getenv("COMMANDEM_PLUGIN") == "1" {
		return blocksRefuse(cfg.Name, tab, "", "plugin", "refused: plugins cannot read terminals", unattended)
	}
	if cfg.Privacy.EffectiveClassification() == privacydata.ClassificationRestricted {
		return blocksRefuse(cfg.Name, tab, "", "restricted_project", "refused: terminals of a restricted project are never readable by agents", unattended)
	}
	m := terminals.Default()
	list, err := m.List(cfg.Name, cfg.WorkingDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: terminal:", err)
		return 1
	}
	var found *terminals.Session
	for i := range list {
		if list[i].ID == tab && list[i].State == "running" {
			found = &list[i]
		}
	}
	if found == nil {
		return blocksRefuse(cfg.Name, tab, "", "tab_gone", "refused: no such running terminal in this project", unattended)
	}
	state := blocksShareState()
	origin := blocksOrigin(state, tab, found.Origin)
	if !blocksShared(state, tab, found.Origin) {
		return blocksRefuse(cfg.Name, tab, origin, "not_shared", "refused: this terminal is not shared with agents; the owner turns that on from its tab menu or `commandem terminal share`", unattended)
	}
	if found.Integration != "zsh" && found.Integration != "bash" && found.Integration != "fish" {
		fmt.Fprintf(os.Stderr, "commandem: terminal: this tab has no command marks (integration %q)\n", found.Integration)
		return 1
	}
	marks, err := m.ReadMarks(tab)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: terminal:", err)
		return 1
	}
	blocks := terminals.BuildBlocks(marks)
	if len(blocks) > last {
		blocks = blocks[len(blocks)-last:]
	}
	if blocks == nil {
		blocks = []terminals.Block{}
	}
	redactions := 0
	var text strings.Builder
	for i := range blocks {
		cmdText, n1 := secrets.Redact(blocksPlain(blocks[i].Command))
		cwd, n2 := secrets.Redact(blocksPlain(blocks[i].Cwd))
		blocks[i].Command, blocks[i].Cwd = cmdText, cwd
		redactions += n1 + n2
		text.WriteString(cmdText + "\n" + cwd + "\n")
	}
	if err := blocksReceipt(cfg.Name, tab, origin, text.String(), termshare.ResultServed, "", unattended, redactions); err != nil {
		fmt.Fprintln(os.Stderr, "commandem: terminal blocks: the access log is unavailable:", err)
		return 1
	}
	if asJSON {
		return emitJSON(map[string]any{"tab": tab, "integration": found.Integration, "redactions": redactions, "blocks": blocks})
	}
	if len(blocks) == 0 {
		fmt.Println("no commands recorded yet")
		return 0
	}
	for _, b := range blocks {
		status := "running"
		if b.Exit != nil {
			status = fmt.Sprintf("exit %d", *b.Exit)
		} else if !b.Running {
			status = "interrupted"
		}
		fmt.Printf("%s  %-9s %8s  %s\n", time.UnixMilli(b.StartedMs).Format("15:04:05"), status,
			(time.Duration(b.DurationMs) * time.Millisecond).String(), b.Command)
	}
	return 0
}
