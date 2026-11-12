// Package incognito owns ephemeral Commandem artifact roots and crash cleanup.
// It never claims to retract bytes from a provider or erase repository changes.
package incognito

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

type Support struct {
	Provider string `json:"provider"`
	Level    string `json:"level"`
	Reason   string `json:"reason"`
	Evidence string `json:"evidence,omitempty"`
}

// ProviderSupport is deliberately conservative. Claude's documented
// --no-session-persistence flag plus Commandem-owned artifact isolation gives
// the interactive adapter a complete local-retention path. Other persistent
// chat adapters need a verified no-history mechanism before they may claim it.
func ProviderSupport(provider string) Support {
	provider = strings.ToLower(strings.TrimSpace(provider))
	if provider == "" {
		provider = "claude"
	}
	if provider == "claude" {
		return Support{Provider: provider, Level: "supported", Reason: "provider session persistence disabled; Commandem artifacts isolated and purged", Evidence: "claude --no-session-persistence plus verified End and Purge"}
	}
	switch provider {
	case "codex":
		return Support{Provider: provider, Level: "unsupported", Reason: "Codex --ephemeral is single-turn in Commandem's resume-per-turn adapter; its thread cannot be resumed without a persisted session", Evidence: "codex exec --ephemeral help plus resume-per-turn adapter contract"}
	case "gemini":
		return Support{Provider: provider, Level: "unsupported", Reason: "Gemini CLI exposes no verified no-history mode for a multi-turn Commandem chat", Evidence: "gemini CLI option inventory and adapter contract"}
	case "local":
		return Support{Provider: provider, Level: "unsupported", Reason: "the local adapter currently persists Commandem-owned JSONL to carry multi-turn context", Evidence: "internal/localchat session contract"}
	case "grok":
		return Support{Provider: provider, Level: "unsupported", Reason: "Grok Build is EXPERIMENTAL (Mission m-0dbd288f): its admission gate already refuses private/non-standard retention outright, and no ephemeral conversation mechanism has been separately verified", Evidence: "internal/agents/grokacp.go grokACPAdmission"}
	case "muse":
		return Support{Provider: provider, Level: "unsupported", Reason: "Meta Muse is EXPERIMENTAL: museAdmission refuses private/non-standard retention, and its --no-session-log mode (memory-only sessions) is not wired because resume needs durable sessions", Evidence: "internal/agents/museengine.go museAdmission"}
	default:
		return Support{Provider: provider, Level: "unsupported", Reason: "adapter has no verified ephemeral conversation mechanism"}
	}
}

type tombstone struct {
	SchemaVersion int    `json:"schema_version"`
	ID            string `json:"id"`
	Provider      string `json:"provider"`
	PID           int    `json:"pid"`
	CreatedAt     string `json:"created_at"`
	State         string `json:"state"`
}

type Session struct {
	id   string
	root string
}

func baseDir() string { return support.Path("incognito") }

func Begin(provider string) (*Session, error) {
	supportInfo := ProviderSupport(provider)
	if supportInfo.Level != "supported" {
		return nil, fmt.Errorf("incognito unavailable for %s: %s", supportInfo.Provider, supportInfo.Reason)
	}
	if _, err := RecoverAbandoned(); err != nil {
		return nil, fmt.Errorf("incognito crash cleanup: %w", err)
	}
	var nonce [8]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return nil, err
	}
	id := time.Now().UTC().Format("20060102T150405Z") + "-" + hex.EncodeToString(nonce[:])
	root := filepath.Join(baseDir(), id)
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	entry := tombstone{SchemaVersion: 1, ID: id, Provider: supportInfo.Provider, PID: os.Getpid(), CreatedAt: time.Now().UTC().Format(time.RFC3339), State: "active"}
	if err := writeTombstone(root, entry); err != nil {
		_ = os.RemoveAll(root)
		return nil, err
	}
	return &Session{id: id, root: root}, nil
}

func (s *Session) ID() string { return s.id }

func (s *Session) Root() string { return s.root }

func (s *Session) AttachmentDir() string {
	if s == nil {
		return ""
	}
	return filepath.Join(s.root, "attachments")
}

// EndAndPurge marks the crash-recovery record first, removes only this exact
// session root, and verifies absence. Repository content is never under root.
func (s *Session) EndAndPurge() error {
	if s == nil || s.root == "" {
		return nil
	}
	if err := validateRoot(s.root); err != nil {
		return err
	}
	entry := tombstone{SchemaVersion: 1, ID: s.id, PID: os.Getpid(), CreatedAt: time.Now().UTC().Format(time.RFC3339), State: "purging"}
	if err := writeTombstone(s.root, entry); err != nil {
		return err
	}
	if err := os.RemoveAll(s.root); err != nil {
		return err
	}
	if _, err := os.Lstat(s.root); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("incognito purge verification failed for session %s", s.id)
	}
	return nil
}

// RecoverAbandoned removes roots whose owning process is no longer alive.
// Live sessions are never touched, so concurrent Incognito chats are safe.
func RecoverAbandoned() (int, error) {
	base := baseDir()
	entries, err := os.ReadDir(base)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	purged := 0
	for _, dir := range entries {
		if !dir.IsDir() {
			continue
		}
		root := filepath.Join(base, dir.Name())
		data, readErr := os.ReadFile(filepath.Join(root, "tombstone.json"))
		if readErr != nil {
			continue
		}
		var entry tombstone
		if json.Unmarshal(data, &entry) != nil || entry.PID <= 0 || processAlive(entry.PID) {
			continue
		}
		if err := validateRoot(root); err != nil {
			return purged, err
		}
		if err := os.RemoveAll(root); err != nil {
			return purged, err
		}
		purged++
	}
	return purged, nil
}

func writeTombstone(root string, entry tombstone) error {
	data, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	return store.WriteAtomic(filepath.Join(root, "tombstone.json"), append(data, '\n'), 0600)
}

func validateRoot(root string) error {
	base, err := filepath.Abs(baseDir())
	if err != nil {
		return err
	}
	target, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(base, target)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") || strings.ContainsRune(rel, filepath.Separator) {
		return fmt.Errorf("refusing unsafe incognito purge target %q", root)
	}
	return nil
}
