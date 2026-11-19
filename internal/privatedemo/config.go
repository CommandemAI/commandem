// Package privatedemo admits an explicitly owned local task-staging instance.
// It does not override HOME or claim isolation against a malicious same UID.
package privatedemo

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const MarkerName = ".commandem-private-demo.json"
const Scope = "private_registry_and_queued_plans"

type Lookup func(string) (string, bool)

type Config struct {
	Root, Home, Support, Codex, Claude, Workspaces string
}

// Requested treats even a malformed/empty opt-in as a private request. It
// cannot silently fall through to ordinary owner-state startup.
func Requested(env Lookup) bool {
	for _, key := range []string{"COMMANDEM_PRIVATE_DEMO", "COMMANDEM_PRIVATE_DEMO_ROOT", "COMMANDEM_PRIVATE_DEMO_CLI", "COMMANDEM_PRIVATE_DEMO_CLI_SHA256", "POLARIS_PRIVATE_DEMO", "POLARIS_PRIVATE_DEMO_ROOT", "POLARIS_PRIVATE_DEMO_CLI", "POLARIS_PRIVATE_DEMO_CLI_SHA256"} {
		if _, present := env(key); present {
			return true
		}
	}
	return false
}

func refusal(reason string) error { return errors.New("private_demo_" + reason) }

func Admit(env Lookup) (Config, error) {
	var c Config
	for _, key := range []string{"POLARIS_PRIVATE_DEMO", "POLARIS_PRIVATE_DEMO_ROOT", "POLARIS_PRIVATE_DEMO_CLI", "POLARIS_PRIVATE_DEMO_CLI_SHA256"} {
		if _, present := env(key); present {
			return c, refusal("legacy_private_contract")
		}
	}
	if v, ok := env("COMMANDEM_PRIVATE_DEMO"); !ok || v != "1" {
		return c, refusal("invalid_mode")
	}
	root, ok := env("COMMANDEM_PRIVATE_DEMO_ROOT")
	if !ok || !filepath.IsAbs(root) || filepath.Clean(root) != root || root == string(os.PathSeparator) {
		return c, refusal("invalid_root")
	}
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil || resolved != root {
		return c, refusal("noncanonical_root")
	}
	fi, err := os.Lstat(root)
	if err != nil || !fi.IsDir() || fi.Mode().Perm() != 0o700 || !owned(fi) {
		return c, refusal("unowned_root")
	}
	// The runner resolves SUPPORT_DIR before HOME. Both bindings must name the
	// same state root so the admitted brake and registry remain authoritative.
	c = Config{Root: root, Home: filepath.Join(root, "commandem"),
		Support: filepath.Join(root, "commandem"), Codex: filepath.Join(root, "codex"),
		Claude: filepath.Join(root, "claude"), Workspaces: filepath.Join(root, "workspaces")}
	for name, want := range map[string]string{"COMMANDEM_HOME": c.Home,
		"COMMANDEM_SUPPORT_DIR": c.Support, "CODEX_HOME": c.Codex, "CLAUDE_CONFIG_DIR": c.Claude,
		"COMMANDEM_NO_DOTENV": "1"} {
		if got, present := env(name); !present || got != want {
			return Config{}, refusal("environment_mismatch")
		}
	}
	if legacy, present := env("POLARIS_HOME"); present && legacy != c.Home {
		return Config{}, refusal("legacy_home_conflict")
	}
	for _, dir := range []string{c.Home, c.Support, c.Codex, c.Claude, c.Workspaces} {
		fi, err := os.Lstat(dir)
		if err != nil || !fi.IsDir() || !owned(fi) || fi.Mode()&os.ModeSymlink != 0 {
			return Config{}, refusal("invalid_directory")
		}
	}
	if err := c.CheckTree(); err != nil {
		return Config{}, err
	}
	marker := filepath.Join(root, MarkerName)
	mi, err := os.Lstat(marker)
	if err != nil || !mi.Mode().IsRegular() || mi.Mode().Perm() != 0o600 || mi.Size() > 1024 {
		return Config{}, refusal("invalid_marker")
	}
	b, err := os.ReadFile(marker)
	if err != nil {
		return Config{}, refusal("invalid_marker")
	}
	if !validMarker(b) {
		return Config{}, refusal("invalid_marker")
	}
	for _, dir := range []string{c.Codex, c.Claude} {
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != 0 {
			return Config{}, refusal("provider_state_present")
		}
	}
	if err := c.CheckBrake(); err != nil {
		return Config{}, err
	}
	return c, nil
}

func validMarker(b []byte) bool {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	open, err := dec.Token()
	if err != nil || open != json.Delim('{') {
		return false
	}
	seen := map[string]bool{}
	for dec.More() {
		token, err := dec.Token()
		if err != nil {
			return false
		}
		key, ok := token.(string)
		if !ok || seen[key] {
			return false
		}
		seen[key] = true
		var value any
		if dec.Decode(&value) != nil {
			return false
		}
		switch key {
		case "schema_version":
			number, ok := value.(json.Number)
			if !ok || number.String() != "1" {
				return false
			}
		case "purpose":
			if value != "p2-private-demo" {
				return false
			}
		default:
			return false
		}
	}
	close, err := dec.Token()
	if err != nil || close != json.Delim('}') || len(seen) != 2 {
		return false
	}
	var extra any
	return dec.Decode(&extra) == io.EOF
}

// owned is platform-split: see ownership_unix.go / ownership_windows.go.

// CheckTree rejects links, foreign ownership and special files before a
// store read/write. It bounds accidental inventories and logs no paths/data.
func (c Config) CheckTree() error {
	count := 0
	err := filepath.WalkDir(c.Root, func(_ string, entry fs.DirEntry, err error) error {
		count++
		if err != nil || count > 10000 {
			return refusal("unsafe_tree")
		}
		fi, err := entry.Info()
		if err != nil || !owned(fi) || (!fi.IsDir() && !fi.Mode().IsRegular()) {
			return refusal("unsafe_tree")
		}
		return nil
	})
	if err != nil {
		return refusal("unsafe_tree")
	}
	return nil
}

func (c Config) CheckBrake() error {
	p := filepath.Join(c.Home, "agents.runner.stop")
	fi, err := os.Lstat(p)
	if err != nil || !fi.Mode().IsRegular() || !owned(fi) || fi.Size() != 5 {
		return refusal("runner_not_stopped")
	}
	b, err := os.ReadFile(p)
	if err != nil || string(b) != "stop\n" {
		return refusal("runner_not_stopped")
	}
	return nil
}

func (c Config) WorkspacePath(path string, mustExist bool) (string, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || !strings.HasPrefix(path, c.Workspaces+string(os.PathSeparator)) {
		return "", refusal("unsafe_workspace")
	}
	// A workspace is one direct child; nested and preexisting targets are
	// deliberately outside this narrow create-only contract.
	if filepath.Dir(path) != c.Workspaces || filepath.Base(path) == "." {
		return "", refusal("unsafe_workspace")
	}
	fi, err := os.Lstat(path)
	if !mustExist && os.IsNotExist(err) {
		return path, nil
	}
	if !mustExist || err != nil || !fi.IsDir() || !owned(fi) || fi.Mode()&os.ModeSymlink != 0 {
		return "", refusal("unsafe_workspace")
	}
	return path, nil
}
