package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/CommandemAI/commandem/internal/acpagent"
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

// acpModelsReader is the seam for the reserved ACP reader
// (agents.ReadCustomACPModels in internal/agents). It owns a scratch working
// directory, reuses the profile's launch posture, sends only initialize and
// session/new, then closes. Until that lands it reports an honest unknown;
// tests replace it with a fake ACP peer.
var acpModelsReader = func(context.Context, acpagent.Profile) (acpModelCatalog, error) {
	return acpModelCatalog{}, errors.New("this build cannot read the agent's model list yet")
}

// acpModelWire is the same envelope `model --agent gemini --json` uses.
type acpModelWire struct {
	Agent         string            `json:"agent"`
	CatalogText   string            `json:"catalog_text"`
	Models        []string          `json:"models"`
	ModelLabels   map[string]string `json:"model_labels"`
	CatalogStatus string            `json:"catalog_status"` // available | empty | unavailable
	Current       string            `json:"current_model,omitempty"`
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
func cmdModelACP(agent string, jsonOut bool) int {
	profile, label, _ := acpPresetProfile(agent)
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	wire := acpModelWire{Agent: agent, Models: []string{}, ModelLabels: map[string]string{}}
	cat, err := acpModelsReader(ctx, profile)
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
	return 0
}
