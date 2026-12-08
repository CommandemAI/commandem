package agents

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roles"
	"github.com/CommandemAI/commandem/internal/support"
)

// TierInput is independent of files, environment, and the permission broker.
type TierInput struct {
	Pref           string
	Super, Worker  roles.Binding
	SessionModel   string
	Subagent       bool
	PermissionMode string
	ToolName       string
	ToolInput      map[string]any
}

func TierDecision(in TierInput) (bool, string) {
	if in.Pref != "delegate" || roles.ModelFamily(in.SessionModel) == "" {
		return false, ""
	}
	if in.Subagent {
		if roles.ModelFamily(in.Worker.Model) != "" && roles.ModelFamily(in.Worker.Model) == roles.ModelFamily(in.Super.Model) {
			return true, "worker binding is the super model; change it in Agents & models > Roles"
		}
		return false, ""
	}
	if in.PermissionMode == "plan" || roles.ModelFamily(in.SessionModel) != roles.ModelFamily(in.Super.Model) {
		return false, ""
	}
	mutates := false
	switch in.ToolName {
	case "Edit", "Write", "MultiEdit", "NotebookEdit":
		mutates = true
	case "Bash":
		command, _ := in.ToolInput["command"].(string)
		mutates = tierBashMutates(command)
	}
	if !mutates {
		return false, ""
	}
	reason := "edits are reserved for the worker role (" + in.Worker.String() + "); "
	if in.Worker.Agent != "claude" {
		return true, reason + "run commandem handoff --role worker"
	}
	return true, reason + "if a worker subagent already edited this session, resume it with SendMessage, otherwise spawn the worker subagent"
}

var tierBoundary = regexp.MustCompile(`(?:^|[;|&()\n])\s*(?:[A-Za-z_][A-Za-z0-9_]*=\S+\s+)*(?:sudo\s+)?(?:\S*/)?(cp|mv|rm|mkdir|touch|chmod|sd|tee)\b`)
var tierSed = regexp.MustCompile(`(?:^|[;|&()\n])\s*(?:\S*/)?sed\s+[^;|&\n]*\s*-i(?:\S*|\s|$)`)
var tierOutput = regexp.MustCompile(`(?:^|\s)-o(?:\s+\S+|\S+)`)
var tierRedirect = regexp.MustCompile(`>{1,2}\s*([^\s;|()]+)`)
var tierFD = regexp.MustCompile(`^&(?:[0-9]+|-)$`)
var tierCommands = regexp.MustCompile(`[;|&()\n]+`)

// Replace quoted contents with a token: mutation-looking text in arguments is
// ignored, while a quoted redirect target still counts as a real file.
func tierStripQuotes(s string) string {
	var out strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\'' && s[i] != '"' {
			out.WriteByte(s[i])
			continue
		}
		quote := s[i]
		start := i + 1
		i++
		for i < len(s) && s[i] != quote {
			if quote == '"' && s[i] == '\\' && i+1 < len(s) {
				i++
			}
			i++
		}
		if s[start:i] == "/dev/null" {
			out.WriteString("/dev/null")
		} else {
			out.WriteString("QUOTED")
		}
	}
	return out.String()
}
func tierBashMutates(command string) bool {
	s := tierStripQuotes(command)
	if strings.Contains(s, "<<") || tierBoundary.MatchString(s) || tierSed.MatchString(s) {
		return true
	}
	for _, m := range tierRedirect.FindAllStringSubmatch(s, -1) {
		if m[1] != "/dev/null" && !tierFD.MatchString(m[1]) {
			return true
		}
	}
	for _, part := range tierCommands.Split(s, -1) {
		fields := strings.Fields(part)
		if len(fields) == 0 {
			continue
		}
		name := filepath.Base(fields[0])
		if name == "rg" || name == "grep" {
			continue
		}
		if tierOutput.MatchString(part) {
			return true
		}
	}
	return false
}

type TierConfig struct {
	Mode          string
	ReadCap       int
	Super, Worker roles.Binding
}

func LoadTierConfig(dir string) TierConfig {
	prefs, _ := support.LoadPreferences()
	cfg, _ := registry.LoadManifest(dir)
	mode, cap := roles.Enforcement(cfg, prefs)
	super, _ := roles.Resolve(cfg, prefs, roles.Super)
	worker, _ := roles.Resolve(cfg, prefs, roles.Worker)
	return TierConfig{mode, cap, super, worker}
}

// EnsureWorkerSubagent uses exclusive creation, preserving all user-owned files.
func EnsureWorkerSubagent(dir string, worker roles.Binding) (bool, error) {
	if worker.Agent != "claude" {
		return false, nil
	}
	path := filepath.Join(dir, ".claude", "agents", "worker.md")
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return false, err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if os.IsExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	model, _ := json.Marshal(worker.Model)
	_, err = fmt.Fprintf(f, "---\nname: worker\nmodel: %s\ndescription: implements a change handed to it by the planning session; edits files, runs the focused tests, reports the diff\ntools: Read, Edit, Write, Bash, Grep, Glob\n---\nIf the task needs architecture or a judgment call, reply ESCALATE: <question> and stop.\n", model)
	closeErr := f.Close()
	if err != nil {
		return true, err
	}
	return true, closeErr
}

// TierSessionModelEnv conveys the selected model to the tier enforcement hook.
const TierSessionModelEnv = "COMMANDEM_TIER_SESSION_MODEL"

// TierSpawn returns child environment and an independent PreToolUse hook. An
// allowed tier decision emits no permission override, preserving native gates.
func TierSpawn(dir, model string) ([]string, string, error) {
	cfg := LoadTierConfig(dir)
	env := []string{TierSessionModelEnv + "=" + model, "CLAUDE_CODE_SUBAGENT_MODEL=" + cfg.Worker.Model, "COMMANDEM_TIER_PROJECT=" + dir}
	if cfg.Mode != "delegate" && cfg.ReadCap <= 0 {
		return env, "", nil
	}
	if cfg.Mode == "delegate" {
		created, err := EnsureWorkerSubagent(dir, cfg.Worker)
		if err != nil {
			return nil, "", fmt.Errorf("create worker subagent: %w", err)
		}
		if created {
			fmt.Fprintln(os.Stderr, "commandem: created .claude/agents/worker.md for the worker role")
		}
		fmt.Fprintf(os.Stderr, "commandem: token tiering: super %s delegates edits to worker %s\n", cfg.Super, cfg.Worker)
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, "", err
	}
	return env, shellQuote(exe) + " __chat-permission-hook --tier-only", nil
}
func AddTierHook(settings, command string) string {
	if command == "" {
		return settings
	}
	var cfg map[string]any
	if json.Unmarshal([]byte(settings), &cfg) != nil {
		cfg = map[string]any{}
	}
	hooks, _ := cfg["hooks"].(map[string]any)
	if hooks == nil {
		hooks = map[string]any{}
		cfg["hooks"] = hooks
	}
	existing, _ := hooks["PreToolUse"].([]any)
	hooks["PreToolUse"] = append([]any{map[string]any{"matcher": "Read|Edit|Write|MultiEdit|NotebookEdit|Bash", "hooks": []any{map[string]any{"type": "command", "command": command, "timeout": 30}}}}, existing...)
	b, _ := json.Marshal(cfg)
	return string(b)
}
func TierHookArgs(args []string, command string) []string {
	if command == "" {
		return args
	}
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "--settings" {
			args[i+1] = AddTierHook(args[i+1], command)
			return args
		}
	}
	return append(args, "--settings", AddTierHook("", command))
}

// TranscriptModel streams records; malformed lines are ignored and no complete
// transcript is retained in memory. The last assistant model is authoritative.
func TranscriptModel(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	r := bufio.NewReader(f)
	model := ""
	for {
		line, err := r.ReadBytes('\n')
		var row struct {
			Type    string `json:"type"`
			Message struct {
				Model string `json:"model"`
			} `json:"message"`
		}
		if json.Unmarshal(line, &row) == nil && row.Type == "assistant" && row.Message.Model != "" {
			model = row.Message.Model
		}
		if err != nil {
			break
		}
	}
	return model
}
func TierReadWarning(dir, tool string, input map[string]any, cap int) string {
	if cap <= 0 || tool != "Read" {
		return ""
	}
	if _, ok := input["offset"]; ok {
		return ""
	}
	if _, ok := input["limit"]; ok {
		return ""
	}
	path, _ := input["file_path"].(string)
	if path == "" {
		return ""
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(dir, path)
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	// ReadLine avoids Scanner's token ceiling on generated one-line files.
	r := bufio.NewReader(f)
	lines := 0
	for {
		_, prefix, err := r.ReadLine()
		if err != nil {
			break
		}
		if !prefix {
			lines++
		}
		if lines > cap {
			return fmt.Sprintf("WARN: Read exceeds roles.read_cap_lines=%d; use a ranged read with offset and limit to keep context small", cap)
		}
	}
	return ""
}
func AuditTierDeny(project, tool, reason string) {
	appendAudit(auditEntry{Project: project, Tool: tool, Kind: "tier", Decision: "deny", Reason: reason})
}
func LogUnknownTierModelOnce(session string) {
	// Hooks are separate processes, so an exclusive marker makes this once per
	// session across tool invocations, rather than once per short-lived process.
	if session == "" {
		session = "unknown"
	}
	safe := regexp.MustCompile(`[^a-zA-Z0-9_-]`).ReplaceAllString(session, "_")
	path := support.Path("tier-unknown-" + safe)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err == nil {
		f.Close()
		fmt.Fprintln(os.Stderr, "commandem: token tiering: session model unknown; edit delegation gate allows this session")
	}
}

// CountDelegatedEdits folds only tier refusals in the rolling seven-day window.
func CountDelegatedEdits(r io.Reader, now time.Time) int { return countDelegatedEdits(r, now, "") }
func countDelegatedEdits(r io.Reader, now time.Time, project string) int {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 4096), 1<<20)
	count := 0
	for scanner.Scan() {
		var e auditEntry
		if json.Unmarshal(scanner.Bytes(), &e) != nil {
			continue
		}
		ts, err := time.Parse(time.RFC3339, e.TS)
		if (project == "" || e.Project == project) && err == nil && e.Kind == "tier" && e.Decision == "deny" && !ts.Before(now.Add(-7*24*time.Hour)) && !ts.After(now) {
			count++
		}
	}
	return count
}
func DelegatedEdits(now time.Time) int { return ProjectDelegatedEdits(now, "") }
func ProjectDelegatedEdits(now time.Time, project string) int {
	f, err := os.Open(support.Path("policy_audit.jsonl"))
	if err != nil {
		return 0
	}
	defer f.Close()
	return countDelegatedEdits(f, now, project)
}

// AuditRoleRouting records routing decisions alongside edit delegation.
func AuditRoleRouting(project, kind, reason string) {
	appendAudit(auditEntry{Project: project, Tool: "role", Kind: kind, Decision: "route", Reason: reason})
}

// CountRoleRouting ignores malformed, stale and future audit entries.
func CountRoleRouting(r io.Reader, now time.Time, project string) (demotions, escalations int) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 4096), 1<<20)
	for scanner.Scan() {
		var e auditEntry
		if json.Unmarshal(scanner.Bytes(), &e) != nil || (project != "" && e.Project != project) {
			continue
		}
		ts, err := time.Parse(time.RFC3339, e.TS)
		if err != nil || ts.Before(now.Add(-7*24*time.Hour)) || ts.After(now) || e.Decision != "route" {
			continue
		}
		switch e.Kind {
		case "demote":
			demotions++
		case "escalate":
			escalations++
		}
	}
	return
}
func RoleRoutingCounts(now time.Time, project string) (int, int) {
	f, err := os.Open(support.Path("policy_audit.jsonl"))
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	return CountRoleRouting(f, now, project)
}
