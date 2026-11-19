package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/clitracking"
)

const (
	cliProbeTimeout     = 15 * time.Second
	cliProbeOutputLimit = 64 << 10
)

// These probes request only version/help, never authentication or a model turn.
// They do not establish account readiness or absence of vendor startup effects.
type cliProbeResult struct {
	Version string
	State   string
	Reason  string
}

type cliProbeCommand struct {
	Binary string
	Args   []string
	Env    []string
}

type cliProbeRunner func(context.Context, cliProbeCommand, io.Writer, io.Writer) error

func execCLIProbe(ctx context.Context, command cliProbeCommand, stdout, stderr io.Writer) error {
	cmd := exec.CommandContext(ctx, command.Binary, command.Args...)
	cmd.Env = command.Env
	cmd.Stdout, cmd.Stderr = stdout, stderr
	cmd.WaitDelay = 100 * time.Millisecond
	return cmd.Run()
}

// The shared cap bounds both pipes together, including concurrent writes.
// Overflow cancels the owned command; no partial output becomes valid evidence.
type cliProbeCapture struct {
	mu       sync.Mutex
	stdout   bytes.Buffer
	stderr   bytes.Buffer
	total    int
	overflow bool
	cancel   context.CancelFunc
}

type cliProbeStream struct {
	capture *cliProbeCapture
	stderr  bool
}

var errCLIProbeOverflow = errors.New("CLI probe output limit exceeded")

func (s cliProbeStream) Write(data []byte) (int, error) {
	c := s.capture
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.overflow || len(data) > cliProbeOutputLimit-c.total {
		c.overflow = true
		c.cancel()
		return 0, errCLIProbeOverflow
	}
	c.total += len(data)
	if s.stderr {
		return c.stderr.Write(data)
	}
	return c.stdout.Write(data)
}

func runCLIProbe(ctx context.Context, command cliProbeCommand, runner cliProbeRunner) (string, string) {
	if ctx == nil || !filepath.IsAbs(command.Binary) || strings.ContainsRune(command.Binary, '\x00') {
		return "", "invalid_probe_request"
	}
	ctx, cancel := context.WithTimeout(ctx, cliProbeTimeout)
	defer cancel()
	if ctx.Err() != nil {
		return "", "cancelled"
	}
	if runner == nil {
		runner = execCLIProbe
	}
	capture := &cliProbeCapture{cancel: cancel}
	err := runner(ctx, command, cliProbeStream{capture: capture}, cliProbeStream{capture: capture, stderr: true})
	capture.mu.Lock()
	defer capture.mu.Unlock()
	if capture.overflow {
		return "", "output_limit_exceeded"
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "", "timed_out"
	}
	if ctx.Err() != nil {
		return "", "cancelled"
	}
	if err != nil {
		return "", "process_failed"
	}
	if !utf8.Valid(capture.stdout.Bytes()) || !utf8.Valid(capture.stderr.Bytes()) {
		return "", "invalid_output"
	}
	// stderr is bounded but deliberately never parsed as a healthy version/help.
	return capture.stdout.String(), ""
}

func cliProbeEnv(agent string) []string {
	overrides := map[string]string{
		"DISABLE_AUTOUPDATER":         "1",
		"AGY_CLI_DISABLE_AUTO_UPDATE": "true",
		"COPILOT_AUTO_UPDATE":         "false",
	}
	env := make([]string, 0, len(os.Environ())+len(overrides))
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if _, replaced := overrides[key]; !replaced {
			env = append(env, entry)
		}
	}
	for _, key := range []string{"DISABLE_AUTOUPDATER", "AGY_CLI_DISABLE_AUTO_UPDATE", "COPILOT_AUTO_UPDATE"} {
		env = append(env, key+"="+overrides[key])
	}
	return env
}

func cliProbeRequest(agent, resolved string, help bool) (cliProbeCommand, []string, string) {
	target, ok := clitracking.Lookup(agent)
	if !ok {
		return cliProbeCommand{}, nil, "unknown_agent"
	}
	if target.Binary == "" {
		return cliProbeCommand{}, nil, "no_standalone_cli"
	}
	if resolved == "" {
		return cliProbeCommand{}, nil, "not_found"
	}
	if !filepath.IsAbs(resolved) || strings.ContainsRune(resolved, '\x00') {
		return cliProbeCommand{}, nil, "invalid_executable"
	}
	args := append([]string(nil), target.VersionArgs...)
	if help {
		args = append([]string(nil), target.HelpArgs...)
	}
	if len(args) == 0 {
		return cliProbeCommand{}, nil, "unsupported_probe"
	}
	if agent == "grok" {
		args = append([]string{"--no-auto-update"}, args...)
	}
	return cliProbeCommand{Binary: resolved, Args: args, Env: cliProbeEnv(agent)}, target.Identity.HelpContainsAll, ""
}

func probeCLIInstalledVersion(ctx context.Context, agent, resolved string, runner cliProbeRunner) cliProbeResult {
	command, identity, reason := cliProbeRequest(agent, resolved, false)
	if reason != "" {
		return cliProbeResult{State: "unknown", Reason: reason}
	}
	output, reason := runCLIProbe(ctx, command, runner)
	if reason != "" {
		return cliProbeResult{State: "unknown", Reason: reason}
	}
	version := parseCLIProbeVersion(agent, output)
	if version == "" {
		return cliProbeResult{State: "unknown", Reason: "unrecognized_version"}
	}
	if len(identity) > 0 {
		help := probeCLIHelpSmoke(ctx, agent, resolved, runner)
		if help.State != "ok" {
			return help
		}
	}
	return cliProbeResult{State: "ok", Version: version}
}

func probeCLIHelpSmoke(ctx context.Context, agent, resolved string, runner cliProbeRunner) cliProbeResult {
	command, identity, reason := cliProbeRequest(agent, resolved, true)
	if reason != "" {
		return cliProbeResult{State: "unknown", Reason: reason}
	}
	output, reason := runCLIProbe(ctx, command, runner)
	if reason != "" {
		return cliProbeResult{State: "unknown", Reason: reason}
	}
	if strings.TrimSpace(output) == "" {
		return cliProbeResult{State: "unknown", Reason: "empty_help"}
	}
	if !regexp.MustCompile(`(?im)^\s*(?:usage|options|commands):(?:\s|$)`).MatchString(output) {
		return cliProbeResult{State: "unknown", Reason: "unrecognized_help"}
	}
	for _, token := range identity {
		// Identity declarations contain command words, not arbitrary substrings:
		// "configure" must not be satisfied by "unconfigured".
		if !regexp.MustCompile(`(?m)^\s*` + regexp.QuoteMeta(token) + `(?:\s|$)`).MatchString(output) {
			return cliProbeResult{State: "unknown", Reason: "identity_mismatch"}
		}
	}
	flags, commands, supported := cliProbeHelpContract(agent)
	if !supported {
		return cliProbeResult{State: "unknown", Reason: "help_contract_unqualified"}
	}
	for _, flag := range flags {
		// Require an option row (optionally beginning with its short alias),
		// not a flag mentioned in prose or a longer option with this prefix.
		pattern := `(?m)^[ \t]*(?:-[A-Za-z0-9?],[ \t]*)?` + regexp.QuoteMeta(flag) + `(?:[ \t,=]|$)`
		if !regexp.MustCompile(pattern).MatchString(output) {
			return cliProbeResult{State: "unknown", Reason: "help_contract_mismatch"}
		}
	}
	for _, command := range commands {
		// gh uses "command:" rows; clap/Cobra also use whitespace columns.
		pattern := `(?m)^[ \t]*` + regexp.QuoteMeta(command) + `(?:[ \t:]|$)`
		if !regexp.MustCompile(pattern).MatchString(output) {
			return cliProbeResult{State: "unknown", Reason: "help_contract_mismatch"}
		}
	}
	return cliProbeResult{State: "ok"}
}

// Official references checked 2026-10-30. These are deliberately small syntax
// contracts, not signed vendor identity or proof of account/model readiness.
// An older/different help layout is unknown; never invoke a model to recover.
func cliProbeHelpContract(agent string) (flags, commands []string, qualified bool) {
	switch agent {
	case "claude": // https://code.claude.com/docs/en/cli-reference
		return []string{"--input-format", "--output-format"}, nil, true
	case "codex": // https://learn.chatgpt.com/docs/cli/reference
		return nil, []string{"app-server", "login"}, true
	case "gemini": // https://geminicli.com/docs/cli/cli-reference/
		return []string{"--model", "--output-format"}, nil, true
	case "grok": // https://docs.x.ai/build/cli/headless-scripting
		return []string{"--no-auto-update", "--output-format"}, nil, true
	case "copilot": // https://docs.github.com/en/copilot/reference/copilot-cli-reference/cli-command-reference
		return []string{"--acp", "--model"}, nil, true
	case "antigravity": // https://antigravity.google/docs/cli/reference
		return []string{"--output-format", "--disable-slash-commands"}, nil, true
	case "aider": // https://aider.chat/docs/config/options
		return []string{"--model", "--message"}, nil, true
	case "muse": // verified against installed muse 1.4.15 `muse --help`
		return nil, []string{"serve", "exec", "login"}, true
	case "gh": // https://cli.github.com/manual/gh
		return nil, []string{"auth", "repo", "release"}, true
	case "goose":
		// Existing registry-owned configure/session/recipe identity is checked
		// above; preserve the qualified Goose-versus-migration-tool contract.
		return nil, nil, true
	default:
		return nil, nil, false
	}
}

var cliProbeSemver = `([0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?)`

func parseCLIProbeVersion(agent, output string) string {
	prefix, suffix := "", ""
	switch agent {
	case "claude":
		prefix, suffix = `(?:Claude Code\s+)?v?`, `(?:\s+\(Claude Code\))?`
	case "codex":
		prefix = `codex(?:-cli)?\s+v?`
	case "gemini":
		prefix = `(?:gemini(?:-cli)?\s+)?v?`
	case "grok":
		prefix = `(?:grok(?:-cli)?|Grok Build)\s+v?`
		suffix = `(?:\s+\([0-9a-f]{7,40}\))?`
	case "antigravity":
		prefix = `(?:(?:Antigravity(?: CLI)?|agy)\s+)?v?`
	case "copilot":
		prefix = `(?:(?:GitHub Copilot(?: CLI)?|copilot)\s+)?v?`
	case "aider":
		prefix = `aider\s+v?`
	case "muse":
		// `muse --version` prints "Muse Code 1.4.15 (1.4.15-R8339.1)".
		prefix = `Muse Code\s+v?`
		suffix = `(?:\s+\([0-9A-Za-z.+-]+\))?`
	case "goose":
		prefix = `(?:goose\s+)?v?`
	case "gh":
		prefix, suffix = `gh version\s+`, `(?:\s+\([^\r\n]*\))?`
	default:
		return ""
	}
	// One anchored version line is accepted; extra nonempty stdout is unknown.
	line := strings.TrimSpace(output)
	var releaseURL string
	if agent == "gh" {
		if first, rest, ok := strings.Cut(line, "\n"); ok {
			line, releaseURL = strings.TrimSuffix(first, "\r"), strings.TrimSpace(rest)
		}
	}
	if agent == "copilot" {
		// Copilot 1.0.109 prints "GitHub Copilot CLI 1.0.109." followed by an
		// update hint. Accept exactly that hint and the trailing period;
		// any other extra line still reads as unknown.
		if first, rest, ok := strings.Cut(line, "\n"); ok {
			if strings.TrimSpace(rest) != "Run 'copilot update' to check for updates." {
				return ""
			}
			line = strings.TrimSuffix(first, "\r")
		}
		line = strings.TrimSuffix(line, ".")
	}
	if strings.ContainsAny(line, "\r\n") {
		return ""
	}
	match := regexp.MustCompile(`^` + prefix + cliProbeSemver + suffix + `$`).FindStringSubmatch(line)
	if len(match) != 2 {
		return ""
	}
	if releaseURL != "" && releaseURL != "https://github.com/cli/cli/releases/tag/v"+match[1] {
		return ""
	}
	return match[1]
}
