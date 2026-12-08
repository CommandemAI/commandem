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
	header := "[profiles." + name + "]"
	offset := strings.Index(encoded.String(), header)
	if offset < 0 {
		return fmt.Errorf("Grok Build cannot locate its encoded sandbox profile")
	}
	block := encoded.Bytes()[offset:]
	if current, ok := existing.Profiles[name]; ok {
		if reflect.DeepEqual(current, expected.Profiles[name]) {
			return nil
		}
		// Commandem owns its commandem-* profiles. When its root list changes
		// (75b37e2bc added two stores), replace exactly that table; a profile
		// it cannot find as its own table is refused, as before.
		replaced, found := replaceTOMLTable(original, header, block)
		if !found {
			return fmt.Errorf("Grok Build sandbox configuration has a conflicting %s profile", name)
		}
		original = replaced
	} else {
		// A second explicit [profiles] table would make existing TOML invalid.
		// Write just the nested table after the existing definitions.
		original = append(original, '\n', '\n')
		original = append(original, block...)
	}
	var check struct{ Profiles map[string]map[string]any }
	if _, err := toml.Decode(string(original), &check); err != nil || !reflect.DeepEqual(check.Profiles[name], expected.Profiles[name]) {
		return fmt.Errorf("Grok Build cannot add its sandbox profile to the existing configuration")
	}
	if err := store.WriteAtomic(path, original, 0600); err != nil {
		return fmt.Errorf("Grok Build cannot save its sandbox configuration")
	}
	return nil
}

// replaceTOMLTable swaps the standard table that starts at a line equal to
// header (up to the next table header or end of file) for block. It reports
// false when the header is not present as its own line.
func replaceTOMLTable(doc []byte, header string, block []byte) ([]byte, bool) {
	lines := strings.SplitAfter(string(doc), "\n")
	start := -1
	for i, line := range lines {
		if strings.TrimSpace(line) == header {
			if start >= 0 {
				return nil, false // defined twice: not a table Commandem wrote
			}
			start = i
		}
	}
	if start < 0 {
		return nil, false
	}
	end := len(lines)
	for i := start + 1; i < len(lines); i++ {
		if strings.HasPrefix(strings.TrimSpace(lines[i]), "[") {
			end = i
			break
		}
	}
	var out strings.Builder
	for _, line := range lines[:start] {
		out.WriteString(line)
	}
	out.Write(block)
	if end < len(lines) {
		if !strings.HasSuffix(string(block), "\n") {
			out.WriteString("\n")
		}
		out.WriteString("\n")
		for _, line := range lines[end:] {
			out.WriteString(line)
		}
	}
	return []byte(out.String()), true
}
