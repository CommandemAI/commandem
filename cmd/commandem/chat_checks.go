package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/CommandemAI/commandem/internal/chatchecks"
	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/missiongrade"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/spf13/cobra"
)

func persistentChatChecksRefused() bool {
	return os.Getenv("COMMANDEM_CHAT_INCOGNITO") == "1" || os.Getenv("COMMANDEM_PRIVACY_MODE") == "incognito" || os.Getenv("COMMANDEM_PRIVACY_MODE") == "strict"
}
func cmdChatCheck(cmd *cobra.Command, args []string) int {
	signalContext, stop := signal.NotifyContext(cmd.Context(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	ctx, cancel := context.WithTimeout(signalContext, 240*time.Second)
	defer cancel()
	if len(args) < 3 {
		fmt.Fprintln(os.Stderr, "commandem: gate <chat-create|chat-check|chat-debrief> <project> --id <Mission-or-scope>")
		return 2
	}
	if persistentChatChecksRefused() {
		fmt.Fprintln(os.Stderr, "commandem: persistent chat checks are unavailable in incognito/strict retention")
		return 1
	}
	action := args[0]
	if action != "create" && action != "check" && action != "debrief" {
		fmt.Fprintln(os.Stderr, "commandem: unknown chat-check action")
		return 2
	}
	if action != "debrief" && (os.Getenv("COMMANDEM_AGENT_RUN") == "1" || os.Getenv("COMMANDEM_PLUGIN") == "1") {
		fmt.Fprintln(os.Stderr, "commandem: chat check creation and execution are owner actions")
		return 1
	}
	cfg, code := resolveConfig(args[1])
	if code != 0 {
		return code
	}
	history := chatchecks.Default()
	if action == "create" {
		if len(args) != 5 {
			fmt.Fprintln(os.Stderr, "commandem: create requires project, durable Mission id, provider and account")
			return 2
		}
		manifest, err := registry.LoadManifest(cfg.WorkingDir)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem: Mission source unavailable:", err)
			return 1
		}
		id := args[2]
		exists := false
		for _, m := range manifest.Missions {
			if m.Id == id {
				exists = true
			}
		}
		if !exists || !strings.HasPrefix(id, "m-") {
			fmt.Fprintln(os.Stderr, "commandem: choose an existing durable Mission id")
			return 1
		}
		contracts, err := opLoadGateCatalog(*cfg)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem:", err)
			return 1
		}
		c, err := opMissionGate(contracts, cfg.Name, cfg.Name+"@"+id, time.Now())
		if err != nil || c == nil {
			fmt.Fprintln(os.Stderr, "commandem: a reviewed, preflighted Mission gate is required")
			return 1
		}
		paths, err := gatePathForChat(*cfg, c.ID, c.Revision)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem:", err)
			return 1
		}
		v, err := history.Create(ctx, cfg.Name, cfg.WorkingDir, cfg.Name+"@"+id, args[3], args[4], paths, false)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem:", err)
			return 1
		}
		return emitJSON(v)
	}
	if len(args) != 3 {
		return 2
	}
	v, err := history.Load(args[2])
	if err != nil || v.Project != cfg.Name {
		fmt.Fprintln(os.Stderr, "commandem: chat check scope does not belong to this project")
		return 1
	}
	currentRoot, rootErr := filepath.EvalSymlinks(cfg.WorkingDir)
	if rootErr != nil || currentRoot != v.Root {
		fmt.Fprintln(os.Stderr, "commandem: project registration changed; create a new chat check scope")
		return 1
	}
	if action == "debrief" {
		d, err := history.Debrief(ctx, v.ID)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem:", err)
			return 1
		}
		return emitJSON(d)
	}
	a, err := history.Check(ctx, v.ID, nil)
	if a.ID == "" {
		fmt.Fprintln(os.Stderr, "commandem: chat check:", err)
		return 1
	}
	if code := emitJSON(a); code != 0 {
		return code
	}
	if err != nil || (a.Status != "verified" && a.TrustState != string(missiongrade.TrustStateVerified)) {
		return 1
	}
	return 0
}

func gatePathForChat(cfg registry.ProjectConfig, id, revision string) (string, error) {
	paths, err := gatecontract.ContractPaths(cfg.WorkingDir)
	if err != nil {
		return "", err
	}
	for _, path := range paths {
		c, err := gatecontract.Load(path)
		if err != nil {
			return "", err
		}
		if c.ID == id && c.Revision == revision {
			return path, nil
		}
	}
	return "", fmt.Errorf("selected Mission gate file changed; retry the owner action")
}
