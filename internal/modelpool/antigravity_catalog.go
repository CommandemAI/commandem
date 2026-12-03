package modelpool

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/roles"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

const antigravityCatalogTTL = 15 * time.Minute
const antigravityCatalogSchema = 1
const maxAntigravityTierEvidence = 8192

var antigravityTierFamilies = map[roles.Role][]string{
	roles.Super:    {"gemini-4-carbon-high", "gemini-4-carbon-medium", "gemini-4-carbon"},
	roles.Research: {"gemini-4-carbon-high", "gemini-4-carbon-medium", "gemini-4-carbon"},
	roles.Worker:   {"gemini-4-neon-medium", "gemini-4-neon-high", "gemini-4-hydrogen-medium", "gemini-4-hydrogen-high", "gemini-4-neon", "gemini-4-hydrogen"},
	roles.Trivial:  {"gemini-4-hydrogen-low", "gemini-4-hydrogen-medium", "gemini-4-hydrogen"},
}

var antigravityApprovedTierModels = []string{
	"gemini-4-carbon",
	"gemini-4-carbon-high",
	"gemini-4-carbon-medium",
	"gemini-4-carbon-low",
	"gemini-4-neon",
	"gemini-4-neon-xhigh",
	"gemini-4-neon-high",
	"gemini-4-neon-medium",
	"gemini-4-neon-low",
	"gemini-4-hydrogen",
	"gemini-4-hydrogen-xhigh",
	"gemini-4-hydrogen-high",
	"gemini-4-hydrogen-medium",
	"gemini-4-hydrogen-low",
}

type antigravityTierObservation struct {
	Schema     int       `json:"schema"`
	ProfileKey string    `json:"profile_key"`
	ObservedAt time.Time `json:"observed_at"`
	Models     []string  `json:"models"`
}

func antigravityCatalogPath(profile agentaccount.Profile) string {
	if !profile.Managed || profile.Name == "" || strings.EqualFold(profile.Name, agentaccount.DefaultName) ||
		!filepath.IsAbs(profile.Home) || profile.CreatedAt.IsZero() {
		return ""
	}
	// A nickname and root may be reused. Include the creation stamp and keep
	// the actual root and name out of the persisted catalog.
	id := sha256.Sum256([]byte(profile.Name + "\x00" + filepath.Clean(profile.Home) + "\x00" + profile.CreatedAt.UTC().Format(time.RFC3339Nano)))
	return support.InspectionPath("antigravity_tier_catalogs", hex.EncodeToString(id[:])+".json")
}

// BeginAntigravityCatalogObservation serializes explicit catalog checks for
// one named managed profile generation. The caller finishes with the models
// from a recognized signed-in catalog, or nil to remove old eligibility.
// Routing only reads observations. They do not authenticate a Google account
// and cannot detect a native account change between checks.
func BeginAntigravityCatalogObservation(profile agentaccount.Profile) func([]string) {
	noop := func([]string) {}
	path := antigravityCatalogPath(profile)
	if path == "" || os.MkdirAll(filepath.Dir(path), 0700) != nil {
		return noop
	}
	release, err := store.Lock(path)
	if err != nil {
		return noop
	}
	return func(models []string) {
		defer release()
		var allowed []string
		for _, model := range antigravityApprovedTierModels {
			if slices.Contains(models, model) {
				allowed = append(allowed, model)
			}
		}
		if len(allowed) == 0 {
			_ = os.Remove(path)
			return
		}
		raw, err := json.Marshal(antigravityTierObservation{Schema: antigravityCatalogSchema, ProfileKey: filepath.Base(path), ObservedAt: time.Now().UTC(), Models: allowed})
		if err == nil {
			_ = store.WriteAtomic(path, raw, 0600)
		}
	}
}

// ReadAntigravityTierCatalog returns a passive, short-lived routing hint for
// the exact managed profile generation. It does not invoke a provider or
// repair invalid files as a side effect of planning.
func ReadAntigravityTierCatalog(profile agentaccount.Profile, now time.Time) []string {
	path := antigravityCatalogPath(profile)
	if path == "" {
		return nil
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxAntigravityTierEvidence {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxAntigravityTierEvidence+1))
	var observed antigravityTierObservation
	if err != nil || len(raw) > maxAntigravityTierEvidence || json.Unmarshal(raw, &observed) != nil ||
		observed.Schema != antigravityCatalogSchema || observed.ProfileKey != filepath.Base(path) || observed.ObservedAt.Before(profile.CreatedAt) {
		return nil
	}
	age := now.Sub(observed.ObservedAt)
	if age < 0 || age > antigravityCatalogTTL {
		return nil
	}
	return observed.Models
}

func antigravityTierEntries(tier string, in Inputs) []Entry {
	var entries []Entry
	for _, account := range slices.Sorted(maps.Keys(in.AntigravityCatalogs)) {
		if account == "" || strings.EqualFold(account, agentaccount.DefaultName) {
			continue
		}
		for _, model := range antigravityTierFamilies[roles.Role(tier)] {
			if slices.Contains(in.AntigravityCatalogs[account], model) {
				entries = append(entries, Entry{Agent: "antigravity", Model: model, Accounts: []string{account}})
				break
			}
		}
	}
	return entries
}
