package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/acpagent"
	"github.com/CommandemAI/commandem/internal/acpmodelcache"
	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/agentspec"
)

// acpModelCatalog is what an ACP agent's own session/new reply lists. It
// mirrors agents.ACPModelCatalog; a successful empty list is distinct from an
// error (unavailable).
type acpModelCatalog struct {
	Models      []string
	ModelLabels map[string]string
	Current     string
}

// acpModelsReader reads the agent's own model list through the ACP reader in
// internal/agents (initialize and session/new only, no prompt). A package
// variable so tests substitute a fake peer.
var acpModelsReader = func(ctx context.Context, p acpagent.Profile, account agentaccount.Profile) (acpModelCatalog, error) {
	cat, err := agents.ReadCustomACPModels(ctx, p, account.Name, account.RuntimeHome(p.Name))
	return acpModelCatalog{Models: cat.Models, ModelLabels: cat.ModelLabels, Current: cat.Current}, err
}

// acpModelWire is the same envelope `model --agent gemini --json` uses.
type acpModelWire struct {
	Agent         string            `json:"agent"`
	CatalogText   string            `json:"catalog_text"`
	Models        []string          `json:"models"`
	ModelLabels   map[string]string `json:"model_labels"`
	CatalogStatus string            `json:"catalog_status"` // available | empty | unavailable
	Current       string            `json:"current_model,omitempty"`
	// Additive: "live" when the agent was asked for this answer, "cache" when
	// it came from the model-list cache; FetchedAt (RFC 3339) is when the list
	// was actually read from the agent. Absent for an old consumer's purposes.
	CatalogSource string `json:"catalog_source,omitempty"`
	FetchedAt     string `json:"fetched_at,omitempty"`
}

// acpModelCache is the on-disk cache; a variable so tests inject a clock and
// directory. Created per call so a test's support directory is honored.
var acpModelCache = acpmodelcache.Default

// acpVersionProbe returns the agent CLI's version, or "" when it cannot be
// determined. It runs `<command> --version` only, so no session is opened. A
// variable so unit tests never run a real agent binary.
var acpVersionProbe = probeACPCLIVersion

// probeACPCLIVersion runs the preset's command with --version through the same
// bounded, output-capped runner `setup agents` uses (runCLIProbe).
func probeACPCLIVersion(ctx context.Context, command string) string {
	bin, err := exec.LookPath(command)
	if err != nil {
		return ""
	}
	if bin, err = filepath.Abs(bin); err != nil {
		return ""
	}
	out, reason := runCLIProbe(ctx, cliProbeCommand{Binary: bin, Args: []string{"--version"}, Env: cliProbeEnv("")}, nil)
	if reason != "" {
		return ""
	}
	line, _, _ := strings.Cut(strings.TrimSpace(out), "\n")
	line = strings.TrimSpace(line)
	if len(line) > 128 {
		return ""
	}
	return line
}

// acpPresetProfile is the profile discovery launches: the owner's saved one
// (their posture wins) or, with none, the documented recipe confined with no
// egress hosts guessed. Ok is false for an agent that is not a preset.
func acpPresetProfile(agent string) (acpagent.Profile, string, bool) {
	preset, ok := agentspec.LookupACPPreset(agent)
	if !ok {
		return acpagent.Profile{}, "", false
	}
	if saved, err := acpagent.Get(preset.Name); err == nil {
		return saved, preset.Label, true
	}
	return acpagent.Profile{Name: preset.Name, Label: preset.Label, Command: preset.Command,
		Args: append([]string{}, preset.Args...), Sandbox: acpagent.SandboxConfined}, preset.Label, true
}

func isACPPresetAgent(agent string) bool {
	_, ok := agentspec.LookupACPPreset(agent)
	return ok
}

// cmdModelACP prints the models an ACP preset agent reports. JSON always exits
// 0 with catalog_status unavailable and the reason when nothing could be read.
//
// Reading the list opens an agent session, and some agents keep every session
// they open, so a successful list is cached per agent, account and CLI version
// for acpmodelcache.DefaultTTL. refresh skips the cache read (it still writes).
const copilotNoModelList = "Copilot does not share its model list; type a model id"

func cmdModelACP(agent string, jsonOut bool, account agentaccount.Profile, refresh bool) int {
	profile, label, _ := acpPresetProfile(agent)
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	wire := acpModelWire{Agent: agent, Models: []string{}, ModelLabels: map[string]string{}}
	cache := acpModelCache()
	key := acpmodelcache.Key{Agent: agent, Account: account.Name, Version: acpVersionProbe(ctx, profile.Command)}
	fromCache := false
	if !refresh {
		if e, ok := cache.Read(key); ok {
			fromCache = true
			wire.CatalogSource, wire.FetchedAt, wire.CatalogStatus = "cache", e.FetchedAt, e.Status
			if e.Status == "empty" {
				wire.CatalogText = label + " reported no models."
			} else {
				wire.Models, wire.Current = e.Models, e.Current
				for id, name := range e.ModelLabels {
					wire.ModelLabels[id] = name
				}
			}
		}
	}
	if !fromCache {
		cat, err := acpModelsReader(ctx, profile, account)
		wire.CatalogSource = "live"
		if agent == "copilot" && errors.Is(err, agents.ErrACPModelListUnreported) {
			// The peer opened the session but omitted its catalog. Cache the
			// empty observation so routine refreshes do not repeat session/new.
			// The wire still presents this as unavailable below.
			err = nil
		}
		switch {
		case err != nil:
			wire.CatalogStatus, wire.CatalogText = "unavailable", err.Error()
		case len(cat.Models) == 0:
			wire.CatalogStatus, wire.CatalogText = "empty", label+" reported no models."
		default:
			wire.CatalogStatus, wire.Models, wire.Current = "available", cat.Models, cat.Current
			for id, name := range cat.ModelLabels {
				if name != "" && name != id {
					wire.ModelLabels[id] = name
				}
			}
		}
		if err == nil {
			// Keep successful observations only when the CLI version is known.
			entry := acpmodelcache.Entry{Status: wire.CatalogStatus, Models: wire.Models, Current: wire.Current}
			if len(wire.ModelLabels) > 0 {
				entry.ModelLabels = wire.ModelLabels
			}
			if stamp, werr := cache.Write(key, entry); werr == nil {
				wire.FetchedAt = stamp
			} else {
				wire.FetchedAt = time.Now().UTC().Format(time.RFC3339)
			}
		}
	}
	if agent == "copilot" && wire.CatalogStatus == "empty" {
		wire.CatalogStatus, wire.CatalogText = "unavailable", copilotNoModelList
	}
	if jsonOut {
		return emitJSON(wire)
	}
	if wire.CatalogStatus != "available" {
		fmt.Fprintf(os.Stderr, "commandem: %s models: %s\n", label, wire.CatalogText)
		return 1
	}
	for _, id := range wire.Models {
		fmt.Println(id)
	}
	if wire.CatalogSource == "cache" {
		fmt.Fprintf(os.Stderr, "(model list from the cache, fetched %s; --refresh asks the agent again)\n", wire.FetchedAt)
	}
	return 0
}
