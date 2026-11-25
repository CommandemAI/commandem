// Command fakeclaude supplies local, deterministic stream-json turns for tests.
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	sessionID = "fake-claude-a1-session"
	toolUseID = "fake-claude-a1-tool"
	bashInput = "printf '%s\\n' commandem-approval-fixture"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "fakeclaude:", err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) == 2 && os.Args[1] == "--version" {
		fmt.Println("0.0.0 (fake Claude Code)")
		return nil
	}
	input := bufio.NewScanner(os.Stdin)
	input.Buffer(make([]byte, 4096), 1<<20)
	var turn struct {
		Type string `json:"type"`
	}
	if !input.Scan() || json.Unmarshal(input.Bytes(), &turn) != nil || turn.Type != "user" {
		return errors.New("expected one stream-json user turn")
	}
	out := json.NewEncoder(os.Stdout)
	if err := out.Encode(map[string]any{"type": "system", "subtype": "init", "session_id": sessionID, "model": "claude-fake"}); err != nil {
		return err
	}
	mode := os.Getenv("COMMANDEM_FAKE_CLAUDE_MODE")
	if path := os.Getenv("COMMANDEM_FAKE_CLAUDE_MODE_FILE"); path != "" {
		value, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		mode = strings.TrimSpace(string(value))
	}
	if err := recordProof(mode, "start", ""); err != nil {
		return err
	}
	var text string
	switch mode {
	case "", "hello":
		text = "Hello from the fake Claude."
		if os.Getenv("COMMANDEM_FAKE_CLAUDE_PROOF") != "" {
			if err := writeHelloHistory(text); err != nil {
				return err
			}
		}
	case "approve":
		if err := approvalTurn(out, os.Args[1:]); err != nil {
			return err
		}
		text = "Finished the sample approval turn."
	case "long":
		return heartbeat(out)
	default:
		return errors.New("expected hello, approve, or long mode")
	}
	if err := message(out, "assistant", map[string]any{"type": "text", "text": text}); err != nil {
		return err
	}
	return out.Encode(map[string]any{
		"type": "result", "subtype": "success", "session_id": sessionID,
		"result": text, "stop_reason": "end_turn", "total_cost_usd": 0,
	})
}

func recordProof(mode, event, decision string) error {
	path := os.Getenv("COMMANDEM_FAKE_CLAUDE_PROOF")
	if path == "" {
		return nil
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	err = json.NewEncoder(file).Encode(map[string]any{
		"pid": os.Getpid(), "mode": mode, "event": event, "decision": decision,
	})
	return errors.Join(err, file.Close())
}

var historyPathEncoding = regexp.MustCompile(`[^A-Za-z0-9]`)

func writeHelloHistory(text string) error {
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	dir := filepath.Join(home, ".claude", "projects", historyPathEncoding.ReplaceAllString(cwd, "-"))
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	file, err := os.OpenFile(filepath.Join(dir, sessionID+".jsonl"), os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	out := json.NewEncoder(file)
	for _, row := range []struct{ role, text string }{
		{"user", "Run the synthetic Windows smoke turn."}, {"assistant", text},
	} {
		if err := out.Encode(map[string]any{
			"type": row.role, "sessionId": sessionID, "cwd": cwd, "uuid": "fake-" + row.role,
			"timestamp": time.Now().UTC().Format(time.RFC3339Nano),
			"message": map[string]any{"role": row.role, "content": []map[string]string{
				{"type": "text", "text": row.text},
			}},
		}); err != nil {
			return errors.Join(err, file.Close())
		}
	}
	return file.Close()
}

func message(out *json.Encoder, role string, block map[string]any) error {
	return out.Encode(map[string]any{
		"type": role, "message": map[string]any{"role": role, "content": []any{block}},
	})
}

func heartbeat(out *json.Encoder) error {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for range ticker.C {
		if err := out.Encode(map[string]any{
			"type": "stream_event", "event": map[string]any{
				"type": "content_block_delta", "delta": map[string]string{"type": "text_delta", "text": "heartbeat\n"},
			},
		}); err != nil {
			return err
		}
	}
	return nil
}

func approvalTurn(out *json.Encoder, args []string) error {
	argv, err := permissionHook(args)
	if err != nil {
		return err
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	input := map[string]string{"command": bashInput}
	payload, err := json.Marshal(map[string]any{
		"hook_event_name": "PreToolUse", "session_id": sessionID, "cwd": cwd,
		"tool_name": "Bash", "tool_use_id": toolUseID, "tool_input": input,
	})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Stdin = bytes.NewReader(payload)
	reply, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("permission hook: %w", err)
	}
	var envelope struct {
		Hook struct {
			Decision string `json:"permissionDecision"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal(reply, &envelope); err != nil {
		return fmt.Errorf("permission hook reply: %w", err)
	}
	decision := envelope.Hook.Decision
	if decision != "allow" && decision != "deny" {
		return errors.New("permission hook returned no explicit decision")
	}
	if err := recordProof("approve", "hook-decision", decision); err != nil {
		return err
	}
	if err := message(out, "assistant", map[string]any{
		"type": "tool_use", "id": toolUseID, "name": "Bash", "input": input,
	}); err != nil {
		return err
	}
	// Only the hook runs. The Bash input is a fixture, never a subprocess.
	return message(out, "user", map[string]any{
		"type": "tool_result", "tool_use_id": toolUseID, "content": "fixture hook decision: " + decision,
		"is_error": decision == "deny",
	})
}

func permissionHook(args []string) ([]string, error) {
	for i := 0; i+1 < len(args); i++ {
		if args[i] != "--settings" {
			continue
		}
		argv, err := bashHookCommand(args[i+1])
		if err != nil || argv != nil {
			return argv, err
		}
		i++
	}
	return nil, errors.New("expected a Commandem Bash PreToolUse hook in --settings")
}

// The proxy supplies two shell-quoted paths and fixed literal flags. Accept
// only that command shape and use exec directly so the fixture needs no shell.
var hookCommandPattern = regexp.MustCompile(`^'((?:[^']|'\\'')*)' __chat-permission-hook --sock '((?:[^']|'\\'')*)'$`)

func bashHookCommand(settings string) ([]string, error) {
	var conf struct {
		Hooks struct {
			PreToolUse []struct {
				Matcher string
				Hooks   []struct{ Type, Command string }
			}
		}
	}
	if err := json.Unmarshal([]byte(settings), &conf); err != nil {
		return nil, fmt.Errorf("parse inline --settings: %w", err)
	}
	for _, entry := range conf.Hooks.PreToolUse {
		if !strings.Contains("|"+entry.Matcher+"|", "|Bash|") {
			continue
		}
		for _, hook := range entry.Hooks {
			if hook.Type != "command" {
				continue
			}
			parts := hookCommandPattern.FindStringSubmatch(hook.Command)
			if parts == nil {
				continue
			}
			exe := strings.ReplaceAll(parts[1], `'\''`, "'")
			socket := strings.ReplaceAll(parts[2], `'\''`, "'")
			if !filepath.IsAbs(exe) || socket == "" {
				return nil, errors.New("permission hook paths are invalid")
			}
			return []string{exe, "__chat-permission-hook", "--sock", socket}, nil
		}
	}
	return nil, nil
}
