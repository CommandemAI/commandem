package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

type chatOpenRequest struct {
	Project   string `json:"project"`
	Agent     string `json:"agent"`
	Account   string `json:"account"`
	Model     string `json:"model"`
	Title     string `json:"title"`
	Prompt    string `json:"prompt"`
	Send      bool   `json:"send"`
	ExpiresAt int64  `json:"expires_at"`
}

func chatOpenCommand() *cobra.Command {
	return leafCobra("open [flags] <project>", "Open a visible tab in the running macOS app from the owner Terminal.", func(fs *pflag.FlagSet) {
		fs.String("agent", "", "Agent to launch (required).")
		fs.String("account", "default", "Account to use in the new tab.")
		fs.String("model", "", "Model to use in the new tab.")
		fs.String("title", "", "Name the new tab.")
		fs.String("prompt-file", "", "UTF-8 file to load into the composer.")
		fs.Bool("send", false, "Send the prompt as the first turn.")
		fs.Bool("dry-run", false, "Validate the request without opening a tab.")
		fs.Bool("json", false, "Emit machine-readable JSON.")
	}, cmdChatOpen)
}

func cmdChatOpen(cmd *cobra.Command, args []string) int {
	fail := func(err error) int {
		fmt.Fprintf(os.Stderr, "commandem: chat open: %v\n", err)
		return 1
	}
	for _, marker := range []string{"COMMANDEM_AGENT_RUN", "POLARIS_AGENT_RUN", "COMMANDEM_PLUGIN", "POLARIS_PLUGIN"} {
		if os.Getenv(marker) != "" {
			return fail(fmt.Errorf("unavailable in unattended runs or plugins"))
		}
	}
	str := func(key string) string { value, _ := cmd.Flags().GetString(key); return value }
	flag := func(key string) bool { value, _ := cmd.Flags().GetBool(key); return value }
	if !flag("dry-run") {
		if os.Getenv(chatLaneMarkerEnv) != "" {
			return fail(fmt.Errorf("not available from a chat yet"))
		}
		origin, err := preflightAdmiralLaneControl()
		if err != nil {
			return fail(err)
		}
		if origin != admiralLaneOwner {
			return fail(fmt.Errorf("not available from a chat yet"))
		}
		if runtime.GOOS != "darwin" {
			return fail(fmt.Errorf("requires the running Commandem macOS app"))
		}
	}
	if len(args) != 1 || strings.TrimSpace(args[0]) == "" {
		return fail(fmt.Errorf("expected one project name"))
	}
	r := chatOpenRequest{Project: args[0], Agent: str("agent"), Account: str("account"), Model: str("model"), Title: str("title"), Send: flag("send")}
	if !agentaccount.Supports(r.Agent) {
		return fail(fmt.Errorf("select a supported named-account agent with --agent"))
	}
	profile, err := agentaccount.Resolve(r.Agent, r.Account)
	if err != nil {
		return fail(err)
	}
	r.Account = profile.Name
	if r.Send && str("prompt-file") == "" {
		return fail(fmt.Errorf("--send requires --prompt-file"))
	}
	if path := str("prompt-file"); path != "" {
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			return fail(fmt.Errorf("prompt must be a regular file"))
		}
		f, err := os.Open(path)
		if err != nil {
			return fail(err)
		}
		defer f.Close()
		info, err = f.Stat()
		if err != nil || !info.Mode().IsRegular() {
			return fail(fmt.Errorf("prompt must be a regular file"))
		}
		const limit = 64 << 10
		data, err := io.ReadAll(io.LimitReader(f, limit+1))
		if err != nil || len(data) > limit || !utf8.Valid(data) || strings.TrimSpace(string(data)) == "" {
			return fail(fmt.Errorf("prompt must be nonempty UTF-8 of at most 64 KiB"))
		}
		r.Prompt = string(data)
	}
	result := map[string]any{"project": r.Project, "agent": r.Agent, "account": r.Account, "send": r.Send, "dry_run": flag("dry-run")}
	if !flag("dry-run") {
		root, err := admiralStaffSupportRoot()
		if err != nil {
			return fail(err)
		}
		address, err := requestChatOpen(cmd.Context(), root, r)
		if err != nil {
			return fail(err)
		}
		result["address"] = address
	}
	if flag("json") {
		return emitJSON(map[string]any{"chat_open": result})
	}
	if address, ok := result["address"]; ok {
		fmt.Println(address)
	} else {
		fmt.Printf("Would open %s with %s account %s.\n", r.Project, r.Agent, r.Account)
	}
	return 0
}

func requestChatOpen(parent context.Context, root string, r chatOpenRequest) (string, error) {
	ctx, cancel := context.WithTimeout(parent, 20*time.Second)
	defer cancel()
	dir := filepath.Join(root, "chat-open-requests")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
		return "", fmt.Errorf("unsafe chat-open request directory")
	}
	req, err := os.MkdirTemp(dir, "request-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(req)
	r.ExpiresAt = time.Now().Add(20 * time.Second).Unix()
	data, err := json.Marshal(r)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(req, "request.json"), data, 0o600); err != nil {
		return "", err
	}
	target := "commandem://chat/new?request=" + filepath.Base(req)
	if err := exec.CommandContext(ctx, "/usr/bin/open", "-g", "-b", staffLaunchBundleID, target).Run(); err != nil {
		return "", fmt.Errorf("could not signal Commandem: %w", err)
	}
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		if key, err := os.ReadFile(filepath.Join(req, "tab")); err == nil && len(key) > 0 && len(key) < 1024 {
			snapshot, err := chatlanes.Read(filepath.Join(root, "chat_processes.json"))
			if err == nil && snapshot.SourceStatus == chatlanes.SourceAvailable && len(snapshot.Warnings) == 0 {
				for _, lane := range snapshot.Lanes {
					if deref(lane.Project) == r.Project && deref(lane.PreferenceKey) == string(key) &&
						deref(lane.Agent) == r.Agent && deref(lane.Account) == r.Account &&
						announce.ValidLaneAddress(deref(lane.Address)) && lane.PID != nil && lane.Lstart != nil && admiralProcessMatches(int(*lane.PID), *lane.Lstart) {
						return *lane.Address, nil
					}
				}
			}
		}
		select {
		case <-ctx.Done():
			return "", fmt.Errorf("the app did not confirm a matching lane before the deadline; check the app before retrying")
		case <-tick.C:
		}
	}
}
