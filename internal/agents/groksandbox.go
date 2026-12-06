package agents

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"unicode"

	"github.com/BurntSushi/toml"
	"github.com/CommandemAI/commandem/internal/store"
)

const grokSandboxProfile = "commandem-workspace"

// Grok loads this file from the account's GROK_HOME. The named profile
// inherits workspace confinement and adds only the approved write roots.
// Refuse a conflicting owner definition rather than overriding it.
func prepareGrokSandbox(home string, dirs []string) error {
	return prepareGrokSandboxProfile(home, grokSandboxProfile, dirs)
}

func prepareGrokSandboxProfile(home, name string, dirs []string) error {
	for _, dir := range dirs {
		if strings.ContainsAny(dir, "*?[") || strings.ContainsFunc(dir, unicode.IsControl) || strings.TrimSpace(dir) != dir {
			return fmt.Errorf("Grok Build requires literal sandbox write roots")
		}
	}
	path := filepath.Join(home, "sandbox.toml")
	release, err := store.Lock(path)
	if err != nil {
		return fmt.Errorf("Grok Build cannot lock its sandbox configuration")
	}
	defer release()

	profile := map[string]any{"extends": "workspace", "read_write": append([]string{}, dirs...)}
	definition := map[string]any{"profiles": map[string]any{name: profile}}
	var encoded bytes.Buffer
	if err := toml.NewEncoder(&encoded).Encode(definition); err != nil {
		return fmt.Errorf("Grok Build cannot encode its sandbox profile")
	}
	var original []byte
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() || info.Mode().Perm()&0022 != 0 || info.Size() > 1<<20 {
			return fmt.Errorf("Grok Build sandbox configuration must be a regular file writable only by its owner, at most 1 MiB")
		}
		original, err = os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("Grok Build cannot read its sandbox configuration")
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("Grok Build cannot inspect its sandbox configuration")
	}

	var existing, expected struct {
		Profiles map[string]map[string]any
	}
	if _, err := toml.Decode(string(original), &existing); err != nil {
		return fmt.Errorf("Grok Build sandbox configuration is invalid")
	}
	if _, err := toml.Decode(encoded.String(), &expected); err != nil {
		return fmt.Errorf("Grok Build cannot validate its sandbox profile")
	}
	if current, ok := existing.Profiles[name]; ok {
		if !reflect.DeepEqual(current, expected.Profiles[name]) {
			return fmt.Errorf("Grok Build sandbox configuration has a conflicting %s profile", name)
		}
		return nil
	}
	// A second explicit [profiles] table would make existing TOML invalid.
	// Write just the nested table after the existing definitions.
	header := "[profiles." + name + "]"
	offset := strings.Index(encoded.String(), header)
	if offset < 0 {
		return fmt.Errorf("Grok Build cannot locate its encoded sandbox profile")
	}
	original = append(original, '\n', '\n')
	original = append(original, encoded.Bytes()[offset:]...)
	if _, err := toml.Decode(string(original), &existing); err != nil {
		return fmt.Errorf("Grok Build cannot add its sandbox profile to the existing configuration")
	}
	if err := store.WriteAtomic(path, original, 0600); err != nil {
		return fmt.Errorf("Grok Build cannot save its sandbox configuration")
	}
	return nil
}
