package gatecontract

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/CommandemAI/commandem/internal/store"
)

const ProjectGateDirectory = ".commandem/gates"

func ContractPath(projectRoot, id, explicit string) (string, error) {
	root, err := filepath.Abs(projectRoot)
	if err != nil {
		return "", err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	if explicit != "" {
		candidate := explicit
		if !filepath.IsAbs(candidate) {
			candidate = filepath.Join(root, candidate)
		}
		return containedPath(root, candidate)
	}
	dir := filepath.Join(root, filepath.FromSlash(ProjectGateDirectory))
	if id != "" {
		if !validID(id) || strings.Contains(id, "/") {
			return "", fmt.Errorf("gate id %q must be a filename-safe lowercase identifier", id)
		}
		return containedPath(root, filepath.Join(dir, id+".json"))
	}
	defaultPath := filepath.Join(dir, "default.json")
	if info, statErr := os.Stat(defaultPath); statErr == nil && !info.IsDir() {
		return containedPath(root, defaultPath)
	}
	matches, globErr := filepath.Glob(filepath.Join(dir, "*.json"))
	if globErr != nil {
		return "", globErr
	}
	sort.Strings(matches)
	switch len(matches) {
	case 0:
		return "", fmt.Errorf("no gate contract found in %s (use --file or --id)", filepath.Join(ProjectGateDirectory))
	case 1:
		return containedPath(root, matches[0])
	default:
		ids := make([]string, 0, len(matches))
		for _, match := range matches {
			ids = append(ids, strings.TrimSuffix(filepath.Base(match), filepath.Ext(match)))
		}
		return "", fmt.Errorf("multiple gate contracts found (%s); choose one with --id", strings.Join(ids, ", "))
	}
}

// ContractPaths returns every project-owned Gate contract in stable filename
// order. A missing gate directory is an empty catalog, not an error: Plan uses
// that distinction to render an honest `missing` readiness state.
func ContractPaths(projectRoot string) ([]string, error) {
	root, err := filepath.Abs(projectRoot)
	if err != nil {
		return nil, err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	dir, err := containedPath(root, filepath.Join(root, filepath.FromSlash(ProjectGateDirectory)))
	if err != nil {
		return nil, err
	}
	matches, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return nil, err
	}
	sort.Strings(matches)
	return matches, nil
}

func Load(path string) (GateContract, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return GateContract{}, err
	}
	return DecodeContract(data)
}

func Save(path string, contract GateContract) error {
	data, err := json.MarshalIndent(contract, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteAtomic(path, append(data, '\n'), 0o644)
}

// SavePreflight updates only derived revision/preflight fields in an existing
// contract document. Unknown additive fields, including fields nested inside
// claims and checks, remain byte-semantically present for newer readers.
func SavePreflight(path string, contract GateContract) error {
	return store.WithLock(path, func() error {
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		current, err := DecodeContract(raw)
		if err != nil {
			return err
		}
		currentRevision, err := current.ComputeRevision()
		if err != nil {
			return err
		}
		if currentRevision != contract.Revision {
			return fmt.Errorf("contract changed during preflight (current %s, preflighted %s); evidence was not written", currentRevision, contract.Revision)
		}
		var document map[string]any
		if err := json.Unmarshal(raw, &document); err != nil {
			return err
		}
		document["revision"] = contract.Revision
		if contract.Preflight == nil {
			delete(document, "preflight")
		} else {
			encoded, marshalErr := json.Marshal(contract.Preflight)
			if marshalErr != nil {
				return marshalErr
			}
			var preflight any
			if unmarshalErr := json.Unmarshal(encoded, &preflight); unmarshalErr != nil {
				return unmarshalErr
			}
			document["preflight"] = preflight
		}
		data, err := json.MarshalIndent(document, "", "  ")
		if err != nil {
			return err
		}
		perm := os.FileMode(0o644)
		if info, statErr := os.Stat(path); statErr == nil {
			perm = info.Mode().Perm()
		}
		return store.WriteAtomic(path, append(data, '\n'), perm)
	})
}

func containedPath(root, candidate string) (string, error) {
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	root, err = filepath.Abs(root)
	if err != nil {
		return "", err
	}
	absolute, err := filepath.Abs(candidate)
	if err != nil {
		return "", err
	}
	resolved, resolveErr := filepath.EvalSymlinks(absolute)
	if resolveErr == nil {
		absolute = resolved
	} else if os.IsNotExist(resolveErr) {
		parent, parentErr := filepath.EvalSymlinks(filepath.Dir(absolute))
		if parentErr == nil {
			absolute = filepath.Join(parent, filepath.Base(absolute))
		}
	} else {
		return "", resolveErr
	}
	relative, err := filepath.Rel(root, absolute)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("gate contract path must stay inside project %s", root)
	}
	return absolute, nil
}
