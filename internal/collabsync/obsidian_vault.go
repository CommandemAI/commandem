package collabsync

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

const ObsidianManagedFolder = "Commandem"

// ObsidianVaultInspection is file compatibility, NOT an Obsidian Sync account,
// plugin API, app-liveness or cloud-egress claim. Inspection creates no files
// and never reads .obsidian settings, plugin state or user note bodies.
type ObsidianVaultInspection struct {
	SchemaVersion    int      `json:"schema_version"`
	Transport        string   `json:"transport"`
	ManagedDirectory string   `json:"managed_directory"`
	Scope            string   `json:"scope"`
	Limitations      []string `json:"limitations"`
}

func InspectObsidianVault(vault string) (ObsidianVaultInspection, error) {
	root, err := inspectObsidianVaultRoot(vault)
	if err != nil {
		return ObsidianVaultInspection{}, err
	}
	managed := filepath.Join(root, ObsidianManagedFolder)
	if info, err := os.Lstat(managed); err == nil {
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return ObsidianVaultInspection{}, errors.New("Obsidian managed folder must be a real directory")
		}
	} else if !os.IsNotExist(err) {
		return ObsidianVaultInspection{}, errors.New("Obsidian managed folder cannot be inspected")
	}
	return ObsidianVaultInspection{
		SchemaVersion: 1, Transport: LocalMarkdownProvider, ManagedDirectory: managed,
		Scope: "Commandem/notes and Commandem/comments only; unrelated notes and vault settings are not imported or changed",
		Limitations: []string{
			"file compatibility only; no Obsidian plugin API or Obsidian Sync integration",
			"vault cloud/file replication is outside Commandem and must be reviewed separately",
			"attachment references are preserved; attachment files and wiki-link rewriting are not provided",
			"Commandem frontmatter must stay intact; Obsidian Properties rewrites are not certified",
			"current Markdown and stable identities; immutable remote history and collaborator ACLs are unavailable",
		},
	}, nil
}

func inspectObsidianVaultRoot(vault string) (string, error) {
	if strings.TrimSpace(vault) == "" {
		return "", errors.New("an existing Obsidian vault directory is required")
	}
	abs, err := filepath.Abs(vault)
	if err != nil {
		return "", errors.New("Obsidian vault path is invalid")
	}
	if err := refuseDirectorySymlink(abs); err != nil {
		return "", errors.New("Obsidian vault must be an existing real directory")
	}
	// Canonicalize system aliases (e.g. /var -> /private/var), but refuse an
	// explicitly selected symlink above. Persist the exact canonical root.
	root, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", errors.New("Obsidian vault identity cannot be resolved")
	}
	if err := refuseDirectorySymlink(filepath.Join(root, ".obsidian")); err != nil {
		return "", errors.New("Obsidian vault requires an existing real .obsidian configuration directory")
	}
	return root, nil
}

// NewObsidianVaultAdapter selects a bounded file namespace, not a second sync
// engine. It shares capabilities, stable frontmatter IDs, outbox, watcher and
// conflict behavior with the Local Markdown reference transport.
func NewObsidianVaultAdapter(vault string) (*LocalMarkdownAdapter, error) {
	inspection, err := InspectObsidianVault(vault)
	if err != nil {
		return nil, err
	}
	adapter, err := NewLocalMarkdownAdapter(inspection.ManagedDirectory)
	if err != nil {
		return nil, err
	}
	adapter.vaultRoot = filepath.Dir(inspection.ManagedDirectory)
	return adapter, nil
}

func localMarkdownWriteAdapter(request LocalMarkdownWriteRequest) (*LocalMarkdownAdapter, error) {
	if request.ObsidianVault == "" {
		return NewLocalMarkdownAdapter(request.Directory)
	}
	adapter, err := NewObsidianVaultAdapter(request.ObsidianVault)
	if err != nil {
		return nil, err
	}
	if request.Directory != "" {
		directory, err := filepath.Abs(request.Directory)
		if err != nil || filepath.Clean(directory) != adapter.Root() {
			return nil, errors.New("Obsidian write directory does not match its dedicated vault namespace")
		}
	}
	adapter.provider = ObsidianVaultFilesProvider
	return adapter, nil
}
