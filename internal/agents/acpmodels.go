package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/CommandemAI/commandem/internal/acpagent"
)

// ACPModelCatalog contains the provider's advertised models. An empty but
// present model list is represented by a non-nil, empty Models slice.
type ACPModelCatalog struct {
	Models      []string
	ModelLabels map[string]string
	Current     string
}

// ErrACPModelListUnreported means the peer opened a session without a
// model catalog. Keep it distinct from startup and authentication failures.
var ErrACPModelListUnreported = errors.New("ACP peer did not report a model list")

var acpCatalogModelID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,127}$`)

// ReadCustomACPModels queries a configured peer without sending a prompt or
// answering any permission requests. The profile retains its declared launch
// posture, and the new session uses a temporary working directory.
func ReadCustomACPModels(ctx context.Context, profile acpagent.Profile, account, accountHome string) (ACPModelCatalog, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	scratch, err := os.MkdirTemp("", "commandem-acp-models-")
	if err != nil {
		return ACPModelCatalog{}, fmt.Errorf("create ACP discovery directory: %w", err)
	}
	defer os.RemoveAll(scratch)

	cfg := customACPConfig(profile)
	opts := ChatOpts{WorkingDir: scratch, Account: account, AgentHome: accountHome}
	peer, err := openACPPeer(ctx, cfg, opts, false)
	if err != nil {
		return ACPModelCatalog{}, fmt.Errorf("start ACP model discovery: %w", err)
	}
	defer peer.close()
	var result json.RawMessage
	cfg.observeSessionResult = func(raw json.RawMessage) { result = raw }
	if _, err := initializeACPSession(ctx, peer, cfg, opts, "", false, func(ChatEvent) {}); err != nil {
		if ctx.Err() != nil {
			return ACPModelCatalog{}, ctx.Err()
		}
		return ACPModelCatalog{}, errors.New("ACP peer did not open a model discovery session")
	}
	return parseACPModelCatalog(result)
}

func parseACPModelCatalog(raw json.RawMessage) (ACPModelCatalog, error) {
	var result struct {
		Models struct {
			Available []struct {
				ID   string `json:"modelId"`
				Name string `json:"name"`
			} `json:"availableModels"`
			Current string `json:"currentModelId"`
		} `json:"models"`
	}
	if json.Unmarshal(raw, &result) != nil || result.Models.Available == nil {
		return ACPModelCatalog{}, ErrACPModelListUnreported
	}
	if len(result.Models.Available) > 256 {
		return ACPModelCatalog{}, errors.New("ACP peer reported too many models")
	}
	catalog := ACPModelCatalog{Models: make([]string, 0, len(result.Models.Available)), ModelLabels: map[string]string{}}
	seen := make(map[string]bool, len(result.Models.Available))
	for _, model := range result.Models.Available {
		name := strings.TrimSpace(model.Name)
		if !acpCatalogModelID.MatchString(model.ID) || seen[model.ID] ||
			len(name) > 256 || strings.ContainsFunc(name, unicode.IsControl) {
			return ACPModelCatalog{}, errors.New("ACP peer reported an invalid or duplicate model entry")
		}
		seen[model.ID] = true
		catalog.Models = append(catalog.Models, model.ID)
		if name != "" && name != model.ID {
			catalog.ModelLabels[model.ID] = name
		}
	}
	if seen[result.Models.Current] {
		catalog.Current = result.Models.Current
	}
	return catalog, nil
}
