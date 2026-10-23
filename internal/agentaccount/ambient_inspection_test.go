//go:build darwin || linux

package agentaccount

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

type ambientInspectionFixture struct {
	root, home, support, path, namedHome, environment string
	agent                                             string
}

func ambientInspectionNew(t *testing.T, agent string) ambientInspectionFixture {
	t.Helper()
	root := t.TempDir()
	f := ambientInspectionFixture{root: root, home: filepath.Join(root, "home"), support: filepath.Join(root, "support"), namedHome: filepath.Join(root, "named-home"), agent: agent}
	for _, dir := range []string{f.home, f.support, f.namedHome} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", f.home)
	t.Setenv("USERPROFILE", f.home)
	t.Setenv("COMMANDEM_HOME", f.support)
	t.Setenv("POLARIS_HOME", "")
	for _, key := range []string{"CLAUDE_CONFIG_DIR", "CODEX_HOME", "GEMINI_CLI_HOME"} {
		t.Setenv(key, "")
	}
	p, err := ProviderFor(agent)
	if err != nil {
		t.Fatal(err)
	}
	f.environment = p.Environment
	f.path = filepath.Join(f.support, "agent-accounts", agent, "accounts.json")
	if agent == "codex" {
		f.path = filepath.Join(f.support, "codex_accounts.json")
	}
	ambientInspectionWrite(t, f, []Profile{{Name: "Review", Home: f.namedHome}})
	// The ordinary passive resolver admits exact registry identity before any
	// new ambient behavior is judged. No normal resolver or Add writes state.
	got, err := ResolveInspection(agent, "review")
	if err != nil || got.Name != "Review" || got.Home != f.namedHome {
		t.Fatalf("INVALID fixture: existing inspection did not admit registry: %+v %v", got, err)
	}
	return f
}

func ambientInspectionWrite(t *testing.T, f ambientInspectionFixture, profiles []Profile) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(f.path), 0o700); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(registry{Profiles: profiles})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// Only the fixture-owned tree is observed. WalkDir never follows symlinks;
// raw canary files, entry names, modes and modification times must not change.
func ambientInspectionTree(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		value := info.Mode().String() + "/" + info.ModTime().UTC().Format("2006-01-02T15:04:05.999999999Z07:00")
		if entry.Type()&os.ModeSymlink != 0 {
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			value += "/link:" + target
		} else if info.Mode().IsRegular() {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			sum := sha256.Sum256(data)
			value += "/sha256:" + hex.EncodeToString(sum[:])
		}
		out[rel] = value
		return nil
	})
	if err != nil {
		t.Fatalf("INVALID fixture: tree observation failed: %v", err)
	}
	return out
}

func TestResolveAmbientInspectionUnsetEnvironmentRemainsDefault(t *testing.T) {
	for _, agent := range []string{"claude", "codex"} {
		t.Run(agent, func(t *testing.T) {
			f := ambientInspectionNew(t, agent)
			before := ambientInspectionTree(t, f.root)
			want, err := ResolveInspection(agent, DefaultName)
			if err != nil {
				t.Fatal(err)
			}
			got, err := ResolveAmbientInspection(agent)
			if err != nil || got != want || got.Name != DefaultName {
				t.Fatalf("unset environment invented a named binding: %+v %v", got, err)
			}
			if !reflect.DeepEqual(before, ambientInspectionTree(t, f.root)) {
				t.Fatal("passive default inspection changed fixture state")
			}
		})
	}
}

func TestResolveAmbientInspectionUniqueNamedAndCanonicalAlias(t *testing.T) {
	for _, agent := range []string{"claude", "codex"} {
		for _, alias := range []bool{false, true} {
			name := agent + "/direct"
			if alias {
				name = agent + "/symlink"
			}
			t.Run(name, func(t *testing.T) {
				f := ambientInspectionNew(t, agent)
				selected := f.namedHome
				if alias {
					selected = filepath.Join(f.root, "ambient-alias")
					if err := os.Symlink(f.namedHome, selected); err != nil {
						t.Fatal(err)
					}
				}
				t.Setenv(f.environment, selected)
				before := ambientInspectionTree(t, f.root)
				got, err := ResolveAmbientInspection(agent)
				if err != nil || got.Name != "Review" || got.Home != f.namedHome {
					t.Fatalf("unique canonical match lost exact registered Profile identity: %+v %v", got, err)
				}
				if os.Getenv(f.environment) != selected {
					t.Fatal("passive inspection exported a different provider environment")
				}
				if !reflect.DeepEqual(before, ambientInspectionTree(t, f.root)) {
					t.Fatal("passive canonical inspection changed fixture state")
				}
			})
		}
	}
}

func TestResolveAmbientInspectionAmbiguousCanonicalHomesRefuse(t *testing.T) {
	f := ambientInspectionNew(t, "claude")
	alias := filepath.Join(f.root, "registered-alias")
	if err := os.Symlink(f.namedHome, alias); err != nil {
		t.Fatal(err)
	}
	ambientInspectionWrite(t, f, []Profile{{Name: "Review", Home: f.namedHome}, {Name: "Other", Home: alias}})
	if _, err := ResolveInspection("claude", "Other"); err != nil {
		t.Fatalf("INVALID fixture: second exact name was not admitted: %v", err)
	}
	t.Setenv(f.environment, f.namedHome)
	before := ambientInspectionTree(t, f.root)
	if _, err := ResolveAmbientInspection("claude"); err == nil {
		t.Fatal("ambiguous canonical home silently chose a registered name")
	}
	if !reflect.DeepEqual(before, ambientInspectionTree(t, f.root)) {
		t.Fatal("ambiguity refusal changed fixture state")
	}
}

func TestResolveAmbientInspectionAdmittedCaseOnlyDirectoryAlias(t *testing.T) {
	f := ambientInspectionNew(t, "claude")
	alias := filepath.Join(filepath.Dir(f.namedHome), strings.ToUpper(filepath.Base(f.namedHome)))
	if alias == f.namedHome {
		t.Fatal("INVALID fixture: case-only alias is not distinct text")
	}
	info, err := os.Stat(f.namedHome)
	if err != nil || !info.IsDir() {
		t.Fatalf("INVALID fixture: admitted named home unavailable: %v", err)
	}
	aliasInfo, err := os.Stat(alias)
	if os.IsNotExist(err) {
		t.Skip("case-sensitive filesystem: distinct case spelling is not an alias; named/symlink controls still run")
	}
	if err != nil || !os.SameFile(info, aliasInfo) {
		t.Fatalf("INVALID fixture: case spelling did not identify the same actual directory: %v", err)
	}
	t.Setenv(f.environment, alias)
	before := ambientInspectionTree(t, f.root)
	got, err := ResolveAmbientInspection("claude")
	if err != nil || got.Name != "Review" || got.Home != f.namedHome {
		t.Fatalf("admitted physical directory alias lost the exact registered Profile identity: %+v %v", got, err)
	}
	if !reflect.DeepEqual(before, ambientInspectionTree(t, f.root)) {
		t.Fatal("passive case-alias inspection changed fixture state")
	}
}

func TestResolveAmbientInspectionUnmatchedEnvironmentRemainsExplicitDefault(t *testing.T) {
	f := ambientInspectionNew(t, "claude")
	unmatched := filepath.Join(f.root, "unregistered-home")
	if err := os.Mkdir(unmatched, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv(f.environment, unmatched)
	before := ambientInspectionTree(t, f.root)
	got, err := ResolveAmbientInspection("claude")
	if err != nil || got.Name != DefaultName || got.Home != unmatched {
		t.Fatalf("unmatched environment invented a named Profile or lost its selected home: %+v %v", got, err)
	}
	if !reflect.DeepEqual(before, ambientInspectionTree(t, f.root)) {
		t.Fatal("unmatched ambient inspection changed fixture state")
	}
}

func TestResolveAmbientInspectionIgnoresUnrelatedMissingAndDanglingHomes(t *testing.T) {
	for _, dangling := range []bool{false, true} {
		name := "missing"
		if dangling {
			name = "dangling"
		}
		t.Run(name, func(t *testing.T) {
			f := ambientInspectionNew(t, "claude")
			absent := filepath.Join(f.root, "missing-home")
			if dangling {
				alias := filepath.Join(f.root, "dangling-home")
				if err := os.Symlink(absent, alias); err != nil {
					t.Fatal(err)
				}
				absent = alias
			}
			ambientInspectionWrite(t, f, []Profile{{Name: "Review", Home: f.namedHome}, {Name: "Old", Home: absent}})
			t.Setenv(f.environment, f.namedHome)
			before := ambientInspectionTree(t, f.root)
			got, err := ResolveAmbientInspection("claude")
			if err != nil || got.Name != "Review" {
				t.Fatalf("unrelated absent home globally denied a uniquely selected live Profile: %+v %v", got, err)
			}
			if !reflect.DeepEqual(before, ambientInspectionTree(t, f.root)) {
				t.Fatal("missing-home inspection changed fixture state")
			}
		})
	}
}

func TestResolveAmbientInspectionUnsafeInputRefusesWithoutWrites(t *testing.T) {
	for _, arm := range []string{"malformed-registry", "duplicate-key", "missing-environment-home", "non-directory-environment", "relative-environment", "unverifiable-named-home"} {
		t.Run(arm, func(t *testing.T) {
			f := ambientInspectionNew(t, "claude")
			t.Setenv(f.environment, f.namedHome)
			switch arm {
			case "malformed-registry":
				if err := os.WriteFile(f.path, []byte("{"), 0o600); err != nil {
					t.Fatal(err)
				}
			case "duplicate-key":
				if err := os.WriteFile(f.path, []byte(`{"profiles":[],"profiles":[]}`), 0o600); err != nil {
					t.Fatal(err)
				}
			case "missing-environment-home":
				t.Setenv(f.environment, filepath.Join(f.root, "missing-environment"))
			case "non-directory-environment":
				file := filepath.Join(f.root, "environment-file")
				if err := os.WriteFile(file, []byte("synthetic file"), 0o600); err != nil {
					t.Fatal(err)
				}
				t.Setenv(f.environment, file)
			case "relative-environment":
				t.Setenv(f.environment, "relative-home")
			case "unverifiable-named-home":
				file := filepath.Join(f.root, "not-a-directory")
				if err := os.WriteFile(file, []byte("synthetic file"), 0o600); err != nil {
					t.Fatal(err)
				}
				ambientInspectionWrite(t, f, []Profile{{Name: "Review", Home: f.namedHome}, {Name: "Invalid", Home: filepath.Join(file, "child")}})
			}
			before := ambientInspectionTree(t, f.root)
			if _, err := ResolveAmbientInspection("claude"); err == nil {
				t.Fatal("unsafe ambient inspection succeeded")
			}
			if !reflect.DeepEqual(before, ambientInspectionTree(t, f.root)) {
				t.Fatal("closed refusal changed fixture state")
			}
		})
	}
}

func TestResolveAmbientInspectionLegacySettingsDoNotMigrate(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS legacy support-path inspection contract")
	}
	f := ambientInspectionNew(t, "claude")
	legacy := filepath.Join(f.home, "Library", "Application Support", "polaris")
	path := filepath.Join(legacy, "agent-accounts", "claude", "accounts.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(registry{Profiles: []Profile{{Name: "Review", Home: f.namedHome}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "settings.toml"), []byte("# synthetic legacy settings\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.namedHome, "auth.json"), []byte(`{"fixture":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_HOME", "")
	t.Setenv(f.environment, f.namedHome)
	before := ambientInspectionTree(t, f.root)
	got, err := ResolveAmbientInspection("claude")
	if err != nil || got.Name != "Review" {
		t.Fatalf("legacy passive ambient binding failed: %+v %v", got, err)
	}
	if !reflect.DeepEqual(before, ambientInspectionTree(t, f.root)) {
		t.Fatal("passive ambient resolution migrated support/settings, read-modified credentials or created files")
	}
	if _, err := os.Stat(filepath.Join(f.home, "Library", "Application Support", "commandem")); !os.IsNotExist(err) {
		t.Fatal("canonical support directory was created or legacy state migrated")
	}
	if strings.TrimSpace(os.Getenv(f.environment)) != f.namedHome {
		t.Fatal("legacy inspection changed the provider environment")
	}
}
