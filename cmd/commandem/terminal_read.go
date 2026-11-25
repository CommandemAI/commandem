package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/terminals"
	"github.com/CommandemAI/commandem/internal/termshare"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	privacydata "github.com/CommandemAI/commandem/internal/privacy"
)

// registerTerminalReadFlags adds the evidence flags slice B needs. They are
// registered next to the router's flags (one call in registerTerminalFlags).
func registerTerminalReadFlags(fs *pflag.FlagSet) {
	fs.Int("exit", 0, "evidence --save: the command's exit code.")
	fs.String("duration", "", "evidence --save: how long the command ran (e.g. 12.4s).")
	fs.String("cwd", "", "evidence --save: where the command ran.")
}

var terminalTabRe = regexp.MustCompile(`^[a-f0-9]{24}$`)

func terminalFail(code int, format string, a ...any) int {
	fmt.Fprintf(os.Stderr, "commandem: "+format+"\n", a...)
	return code
}

// holderSource adapts one project's terminals.Manager to termshare.Source.
type holderSource struct {
	m             terminals.Manager
	project, root string
}

func (h holderSource) Lookup(id string) (termshare.TabInfo, error) {
	if !terminalTabRe.MatchString(id) {
		return termshare.TabInfo{}, termshare.ErrTabGone
	}
	// Protected state first: under a sandbox that denies reads of it, say so
	// instead of reporting the tab as gone.
	if _, err := os.Stat(filepath.Join(h.m.Root, id+".json")); termshare.IsSandboxed(err) {
		return termshare.TabInfo{}, termshare.ErrSandboxed
	}
	s, err := h.m.Find(h.project, h.root, id)
	if err != nil {
		if termshare.IsSandboxed(err) {
			return termshare.TabInfo{}, termshare.ErrSandboxed
		}
		return termshare.TabInfo{}, termshare.ErrTabGone
	}
	meta := h.m.Meta(id)
	return termshare.TabInfo{ID: s.ID, Origin: meta.Origin, Label: meta.Label, Running: s.State == "running"}, nil
}

func (h holderSource) Hardcopy(ctx context.Context, id string) (string, error) {
	return h.m.Hardcopy(ctx, h.project, h.root, id)
}

// terminalRow is one tab in `terminal ls` and the MCP list tool.
type terminalRow struct {
	ID        string `json:"id"`
	State     string `json:"state"`
	Origin    string `json:"origin"`
	Label     string `json:"label,omitempty"`
	Shared    bool   `json:"shared"`
	CreatedAt string `json:"created_at"`
}

func terminalRows(project, root string) ([]terminalRow, error) {
	m := terminals.Default()
	list, err := m.List(project, root)
	if err != nil {
		return nil, err
	}
	share, err := termshare.LoadShare()
	if err != nil {
		return nil, err
	}
	rows := []terminalRow{}
	for _, s := range list {
		meta := m.Meta(s.ID)
		rows = append(rows, terminalRow{
			ID: s.ID, State: s.State,
			Origin:    termshare.EffectiveOrigin(share, s.ID, meta.Origin),
			Label:     termshare.CleanIdent(meta.Label),
			Shared:    termshare.EffectiveShared(share, s.ID, meta.Origin),
			CreatedAt: s.CreatedAt.UTC().Format(time.RFC3339),
		})
	}
	return rows, nil
}

// terminalRequesterEnv is the requester a verb reports in the access log. The
// chat proxy exports it, and an agent can forge it, so it is a label and not
// an identity.
func terminalRequesterEnv() (agent, lane string) {
	return os.Getenv("COMMANDEM_CHAT_AGENT"), os.Getenv("COMMANDEM_CHAT_ADDRESS")
}

func terminalRestricted(cfg *registry.ProjectConfig) bool {
	return cfg.Privacy.EffectiveClassification() == privacydata.ClassificationRestricted
}

// terminalProject resolves the positional pattern. Terminal holders exist only
// on macOS.
func terminalProject(args []string) (*registry.ProjectConfig, int) {
	if runtime.GOOS != "darwin" {
		return nil, terminalFail(1, "persistent terminal holders require macOS screen")
	}
	if len(args) < 2 {
		return nil, terminalFail(2, "usage: commandem terminal %s <pattern> [flags]", args[0])
	}
	return resolveConfig(args[1])
}

func terminalLs(cmd *cobra.Command, args []string) int {
	cfg, code := terminalProject(args)
	if cfg == nil {
		return code
	}
	rows, err := terminalRows(cfg.Name, cfg.WorkingDir)
	if err != nil {
		if termshare.IsSandboxed(err) {
			return terminalFail(1, "terminal ls: %v", termshare.ErrSandboxed)
		}
		return terminalFail(1, "terminal: %v", err)
	}
	// A listing is not logged: it returns no terminal text, and a row per call
	// would let cheap listings push read receipts out of the capped log.
	if asJSON, _ := cmd.Flags().GetBool("json"); asJSON {
		return emitJSON(map[string]any{"terminals": rows})
	}
	if len(rows) == 0 {
		fmt.Println("no terminals")
	}
	for _, r := range rows {
		shared := "private"
		if r.Shared {
			shared = "shared"
		}
		fmt.Printf("%s  %-8s %-6s %-8s %s\n", r.ID, r.State, r.Origin, shared, r.Label)
	}
	return 0
}

func terminalRead(cmd *cobra.Command, args []string) int {
	cfg, code := terminalProject(args)
	if cfg == nil {
		return code
	}
	tab, _ := cmd.Flags().GetString("tab")
	if !terminalTabRe.MatchString(tab) {
		return terminalFail(2, "terminal read needs --tab <terminal id> (see `commandem terminal ls`)")
	}
	lines, _ := cmd.Flags().GetInt("lines")
	agent, lane := terminalRequesterEnv()
	ctx, cancel := context.WithTimeout(cmd.Context(), 15*time.Second)
	defer cancel()
	res, err := termshare.Read(ctx, holderSource{terminals.Default(), cfg.Name, cfg.WorkingDir}, termshare.ReadRequest{
		Project: cfg.Name, Tab: tab, Lines: lines, Via: "cli", Agent: agent, Lane: lane,
		Unattended: os.Getenv("COMMANDEM_AGENT_RUN") == "1",
		Plugin:     os.Getenv("COMMANDEM_PLUGIN") == "1",
		Restricted: terminalRestricted(cfg),
	})
	var refusal *termshare.Refusal
	if errors.As(err, &refusal) {
		return terminalFail(1, "terminal read %s", refusal.Error())
	}
	if err != nil {
		return terminalFail(1, "%v", err)
	}
	if asJSON, _ := cmd.Flags().GetBool("json"); asJSON {
		return emitJSON(map[string]any{"terminal_read": res})
	}
	fmt.Println(res.Text)
	return 0
}

func terminalShare(cmd *cobra.Command, args []string) int {
	on, _ := cmd.Flags().GetBool("on")
	off, _ := cmd.Flags().GetBool("off")
	tab, _ := cmd.Flags().GetString("tab")
	if on == off || !terminalTabRe.MatchString(tab) {
		return terminalFail(2, "usage: commandem terminal share <pattern> --tab <terminal id> --on|--off")
	}
	// Refuse before touching anything: no project lookup, no file read.
	if why := termshare.ShareRefusal(os.Getenv, os.Getppid()); why != "" {
		return terminalFail(1, "terminal share refused: %s", why)
	}
	cfg, code := terminalProject(args)
	if cfg == nil {
		return code
	}
	src := holderSource{terminals.Default(), cfg.Name, cfg.WorkingDir}
	if info, err := src.Lookup(tab); err != nil || !info.Running {
		return terminalFail(1, "no such running terminal in %s", cfg.Name)
	}
	if err := termshare.SetShared(tab, on, "cli"); err != nil {
		return terminalFail(1, "terminal share: %v", err)
	}
	if asJSON, _ := cmd.Flags().GetBool("json"); asJSON {
		return emitJSON(map[string]any{"terminal_share": map[string]any{"tab": tab, "shared": on, "changed_by": "cli"}})
	}
	if on {
		fmt.Printf("Terminal %s is shared with agents.\n", tab)
	} else {
		fmt.Printf("Terminal %s is no longer shared.\n", tab)
	}
	return 0
}

// parseSince accepts Go durations plus a day suffix (7d).
func parseSince(s string) (time.Duration, error) {
	if strings.HasSuffix(s, "d") {
		n, err := strconv.Atoi(strings.TrimSuffix(s, "d"))
		if err != nil || n < 0 {
			return 0, fmt.Errorf("bad --since %q", s)
		}
		return time.Duration(n) * 24 * time.Hour, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil || d < 0 {
		return 0, fmt.Errorf("bad --since %q (try 24h or 7d)", s)
	}
	return d, nil
}

func terminalLog(cmd *cobra.Command, args []string) int {
	cfg, code := terminalProject(args)
	if cfg == nil {
		return code
	}
	var since time.Time
	if s, _ := cmd.Flags().GetString("since"); s != "" {
		d, err := parseSince(s)
		if err != nil {
			return terminalFail(2, "%v", err)
		}
		since = time.Now().Add(-d)
	}
	rows, err := termshare.ReadAccess(cfg.Name, since)
	if err != nil {
		return terminalFail(1, "terminal log: %v", err)
	}
	if asJSON, _ := cmd.Flags().GetBool("json"); asJSON {
		return emitJSON(map[string]any{"terminal_access": rows})
	}
	if len(rows) == 0 {
		fmt.Println("no terminal access recorded")
	}
	for _, r := range rows {
		un := ""
		if r.Unattended {
			un = " unattended"
		}
		fmt.Printf("%s  %-5s %-7s %-18s %s %d lines %d bytes%s\n", logSafe(r.At), logSafe(r.Kind), logSafe(r.Result), logSafe(r.Reason), logSafe(r.Requester.Via), r.Lines, r.Bytes, un)
	}
	return 0
}

func terminalEvidence(cmd *cobra.Command, args []string) int {
	if os.Getenv("COMMANDEM_PLUGIN") == "1" {
		return terminalFail(1, "terminal evidence is not available to plugins")
	}
	if len(args) < 2 {
		return terminalFail(2, "usage: commandem terminal evidence <pattern> --save [--exit N --duration D --cwd DIR] -- COMMAND  (output on stdin)\n       commandem terminal evidence <pattern> <te-id>")
	}
	save, _ := cmd.Flags().GetBool("save")
	asJSON, _ := cmd.Flags().GetBool("json")
	if !save {
		if len(args) != 3 {
			return terminalFail(2, "terminal evidence needs --save or an evidence id")
		}
		cfg, code := resolveConfig(args[1])
		if cfg == nil {
			return code
		}
		h, text, err := termshare.LoadEvidence(cfg.Name, args[2])
		if err != nil {
			return terminalFail(1, "%v", err)
		}
		if asJSON {
			return emitJSON(map[string]any{"terminal_evidence": map[string]any{"header": h, "output": text}})
		}
		fmt.Printf("$ %s\nexit %d, %dms, %s\n%s\n", h.Command, h.Exit, h.DurationMS, h.Cwd, text)
		return 0
	}
	cfg, code := resolveConfig(args[1])
	if cfg == nil {
		return code
	}
	if fi, err := os.Stdin.Stat(); err == nil && fi.Mode()&os.ModeCharDevice != 0 {
		return terminalFail(2, "terminal evidence --save reads the command's output from stdin")
	}
	// Read a little past the stored cap so truncation is reported honestly.
	in, err := io.ReadAll(io.LimitReader(os.Stdin, 1<<20))
	if err != nil {
		return terminalFail(1, "terminal evidence: %v", err)
	}
	var command string
	if dash := cmd.ArgsLenAtDash(); dash >= 0 && dash <= len(args) {
		command = strings.Join(args[dash:], " ")
	}
	exit, _ := cmd.Flags().GetInt("exit")
	cwd, _ := cmd.Flags().GetString("cwd")
	var durMS int64
	if s, _ := cmd.Flags().GetString("duration"); s != "" {
		d, err := time.ParseDuration(s)
		if err != nil || d < 0 {
			return terminalFail(2, "bad --duration %q", s)
		}
		durMS = d.Milliseconds()
	}
	h, err := termshare.SaveEvidence(cfg.Name, termshare.EvidenceInput{
		Command: command, Exit: exit, DurationMS: durMS, Cwd: cwd, Output: string(in)})
	if err != nil {
		return terminalFail(1, "terminal evidence: %v", err)
	}
	if asJSON {
		return emitJSON(map[string]any{"terminal_evidence": h})
	}
	fmt.Println(h.ID)
	return 0
}

// terminalReadJSON is the MCP read result body.
func terminalReadJSON(res termshare.ReadResult) string {
	b, _ := json.MarshalIndent(map[string]any{"terminal_read": res}, "", "  ")
	return string(b)
}

// logSafe makes a log field printable: C0, DEL and C1 control bytes become
// U+FFFD, so a row written by another process cannot move the cursor or write
// the clipboard through the owner's terminal.
func logSafe(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) {
			return 0xFFFD
		}
		return r
	}, s)
}
