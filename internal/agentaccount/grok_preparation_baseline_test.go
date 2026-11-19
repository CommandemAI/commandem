//go:build darwin || linux

package agentaccount

// Existing-API controls were compiled and run before adding Grok metadata.
// The initial three semantic failures are retained in private unit evidence.
import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	privacydata "github.com/CommandemAI/commandem/internal/privacy"
)

type grokPrepR1Fixture struct{ root, home, support string }

func grokPrepR1New(t *testing.T) grokPrepR1Fixture {
	t.Helper()
	f := grokPrepR1Fixture{root: t.TempDir()}
	f.home, f.support = filepath.Join(f.root, "home"), filepath.Join(f.root, "support")
	for _, dir := range []string{f.home, f.support} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", f.home)
	t.Setenv("USERPROFILE", f.home)
	t.Setenv("COMMANDEM_HOME", f.support)
	t.Setenv("POLARIS_HOME", "")
	for _, key := range []string{"GROK_HOME", "CODEX_HOME", "CLAUDE_CONFIG_DIR", "GEMINI_CLI_HOME"} {
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func grokPrepR1PrivateDir(t *testing.T, path string) string {
	t.Helper()
	if err := os.MkdirAll(path, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0700); err != nil {
		t.Fatal(err)
	}
	return path
}

// Literal wire-format fixture avoids calling ProviderFor/Add/DefaultHome while
// arranging the named-selection test. It must not inherit the bug being tested.
func grokPrepR1Registry(t *testing.T, f grokPrepR1Fixture, agent string, profiles []Profile) string {
	t.Helper()
	path := filepath.Join(f.support, "agent-accounts", agent, "accounts.json")
	if agent == "codex" {
		path = filepath.Join(f.support, "codex_accounts.json")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(struct {
		Profiles []Profile `json:"profiles"`
	}{profiles})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

// Snapshot only owned fixture paths, never follow symlinks. This proves bytes,
// entry shape, modes, and mtimes stayed fixed; it does not prove a file was unread.
func grokPrepR1Tree(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		value := info.Mode().String() + "/" + info.ModTime().UTC().Format(time.RFC3339Nano)
		if info.Mode()&os.ModeSymlink != 0 {
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			value += "/link:" + target
		} else if info.Mode().IsRegular() {
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			value += fmt.Sprintf("/sha256:%x", sha256.Sum256(raw))
		}
		out[rel] = value
		return nil
	})
	if err != nil {
		t.Fatalf("INVALID owned snapshot: %v", err)
	}
	return out
}

func grokPrepR1RequireProfile(t *testing.T, label string, got Profile, err error, name, home string) {
	t.Helper()
	if err != nil || got.Name != name || got.Home != home {
		t.Fatalf("%s: name=%q root_matches=%v err=%v", label, got.Name, got.Home == home, err)
	}
}

// Initial RED 1: current ProviderFor rejects Grok; the first failure must be
// GROK_METADATA_ADD_SUPPORTED, not a compile failure or an unrelated fixture.
func TestGrokPreparationNamedProfileWithoutAmbientDefault(t *testing.T) {
	f := grokPrepR1New(t)
	if _, set := os.LookupEnv("GROK_HOME"); set {
		t.Fatal("INVALID fixture: GROK_HOME must be unset")
	}
	a, err := Add("grok", "synthetic-a")
	if err != nil {
		t.Fatalf("GROK_METADATA_ADD_SUPPORTED: %v", err)
	}
	b, err := Add("grok", "synthetic-b")
	if err != nil {
		t.Fatalf("GROK_METADATA_SECOND_ROOT: %v", err)
	}
	for _, p := range []Profile{a, b} {
		want := filepath.Join(f.support, "agent-accounts", "grok", p.Name)
		info, statErr := os.Lstat(p.Home)
		if p.Home != want || !p.Managed || statErr != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0077 != 0 {
			t.Fatalf("GROK_MANAGED_PRIVATE_ROOT: managed=%v root_matches=%v stat=%v", p.Managed, p.Home == want, statErr)
		}
		got, err := Resolve("grok", strings.ToUpper(p.Name))
		grokPrepR1RequireProfile(t, "GROK_NAMED_RESOLVE_WITHOUT_DEFAULT", got, err, p.Name, p.Home)
		if got.RuntimeHome("grok") != p.Home {
			t.Fatal("GROK_NAMED_RUNTIME_ROOT_DELIVERED")
		}
	}
	if a.Home == b.Home {
		t.Fatal("GROK_TWO_ROOTS_DISJOINT")
	}
	ps, err := List("grok")
	if err != nil || len(ps) != 2 || ps[0].Name != a.Name || ps[1].Name != b.Name {
		t.Fatalf("GROK_LIST_WITHOUT_INVENTED_DEFAULT: profiles=%d err=%v", len(ps), err)
	}
}

// Initial RED 2: named Profile.RuntimeHome is already healthy before treatment;
// the DEFAULT branch is what must expose the unsupported provider dependency.
func TestGrokPreparationExplicitDefaultRuntimeHome(t *testing.T) {
	f := grokPrepR1New(t)
	selected := grokPrepR1PrivateDir(t, filepath.Join(f.root, "explicit-grok"))
	t.Setenv("GROK_HOME", selected)
	p := Profile{Name: DefaultName, Home: selected}
	if got := p.RuntimeHome("grok"); got != selected {
		t.Fatalf("GROK_EXPLICIT_DEFAULT_RUNTIME_HOME: selected_root_delivered=%v", got == selected)
	}
	// Grok's default root is a concrete directory (GROK_HOME or ~/.grok), so it
	// is delivered even when the env var is unset (see grok_default_home_test.go).
	t.Setenv("GROK_HOME", "")
	if p.RuntimeHome("grok") != selected {
		t.Fatal("GROK_DEFAULT_RUNTIME_ROOT_DELIVERED")
	}
}

// Initial RED 3: no Add precondition; tests the passive exact-named resolver.
func TestGrokPreparationNamedInspectionIgnoresUnavailableDefault(t *testing.T) {
	f := grokPrepR1New(t)
	selected := grokPrepR1PrivateDir(t, filepath.Join(f.root, "selected-grok"))
	grokPrepR1Registry(t, f, "grok", []Profile{{Name: "Synthetic", Home: selected, Managed: true}})
	before := grokPrepR1Tree(t, f.root)
	got, err := ResolveInspection("grok", "sYnThEtIc")
	grokPrepR1RequireProfile(t, "GROK_NAMED_INSPECTION_SUPPORTED", got, err, "Synthetic", selected)
	if after := grokPrepR1Tree(t, f.root); !reflect.DeepEqual(before, after) {
		t.Fatal("GROK_PASSIVE_INSPECTION_NO_MUTATION")
	}
}

// Healthy opposites run in the first sample: all three existing providers have
// an independently prepared exact named root and a distinct inherited default.
func TestGrokPreparationExistingProviderHealthyOpposites(t *testing.T) {
	for _, agent := range []string{"claude", "codex", "gemini"} {
		t.Run(agent, func(t *testing.T) {
			f := grokPrepR1New(t)
			provider, err := ProviderFor(agent)
			if err != nil {
				t.Fatal("INVALID known provider fixture", err)
			}
			named := grokPrepR1PrivateDir(t, filepath.Join(f.root, "named-"+agent))
			grokPrepR1Registry(t, f, agent, []Profile{{Name: "Known", Home: named}})
			inherited, err := Resolve(agent, DefaultName)
			if err != nil {
				t.Fatalf("KNOWN_DEFAULT_HEALTHY: %v", err)
			}
			wantDefault := f.home
			if agent == "claude" {
				wantDefault = filepath.Join(f.home, ".claude")
			}
			if agent == "codex" {
				wantDefault = filepath.Join(f.home, ".codex")
			}
			grokPrepR1RequireProfile(t, "KNOWN_DEFAULT_ROOT", inherited, nil, DefaultName, wantDefault)
			if inherited.RuntimeHome(agent) != "" {
				t.Fatal("KNOWN_UNSET_DEFAULT_PRESERVED")
			}
			explicit := grokPrepR1PrivateDir(t, filepath.Join(f.root, "explicit-"+agent))
			t.Setenv(provider.Environment, explicit)
			inherited, err = Resolve(agent, DefaultName)
			grokPrepR1RequireProfile(t, "KNOWN_EXPLICIT_DEFAULT", inherited, err, DefaultName, explicit)
			if inherited.RuntimeHome(agent) != explicit {
				t.Fatal("KNOWN_EXPLICIT_RUNTIME_ROOT")
			}
			got, err := Resolve(agent, "KNOWN")
			grokPrepR1RequireProfile(t, "KNOWN_NAMED_HEALTHY", got, err, "Known", named)
			inspected, err := ResolveInspection(agent, "known")
			grokPrepR1RequireProfile(t, "KNOWN_INSPECTION_HEALTHY", inspected, err, "Known", named)
			added, err := Add(agent, "KnownFresh")
			if err != nil || !added.Managed || !filepath.IsAbs(added.Home) {
				t.Fatalf("KNOWN_FRESH_ADD_HEALTHY: agent=%s err=%v", agent, err)
			}
			addedResolved, err := Resolve(agent, "knownfresh")
			grokPrepR1RequireProfile(t, "KNOWN_FRESH_ADD_RESOLVES", addedResolved, err, added.Name, added.Home)
			// Existing providers deliberately evaluate invalid defaults first.
			t.Setenv(provider.Environment, "relative-default")
			if _, err := Resolve(agent, "Known"); err == nil {
				t.Fatal("KNOWN_MALFORMED_DEFAULT_BEHAVIOR_CHANGED")
			}
		})
	}
}

func TestGrokPreparationDefaultAndNamedSelectionTable(t *testing.T) {
	for _, arm := range []string{"unset", "blank", "relative", "filesystem-root", "alternate"} {
		t.Run(arm, func(t *testing.T) {
			f := grokPrepR1New(t)
			named := grokPrepR1PrivateDir(t, filepath.Join(f.root, "named"))
			alternate := grokPrepR1PrivateDir(t, filepath.Join(f.root, "alternate"))
			grokPrepR1Registry(t, f, "grok", []Profile{{Name: "Named", Home: named}})
			value := ""
			switch arm {
			case "blank":
				t.Setenv("GROK_HOME", "  ")
			case "relative":
				value = "relative"
				t.Setenv("GROK_HOME", value)
			case "filesystem-root":
				value = string(filepath.Separator)
				t.Setenv("GROK_HOME", value)
			case "alternate":
				value = alternate
				t.Setenv("GROK_HOME", value)
			}
			before := grokPrepR1Tree(t, f.root)
			got, err := Resolve("grok", "named")
			grokPrepR1RequireProfile(t, "GROK_NAMED_INDEPENDENT_OF_DEFAULT", got, err, "Named", named)
			got, err = ResolveInspection("grok", "named")
			grokPrepR1RequireProfile(t, "GROK_INSPECTION_INDEPENDENT_OF_DEFAULT", got, err, "Named", named)
			for _, requested := range []string{"", DefaultName} {
				got, err = Resolve("grok", requested)
				if arm == "alternate" {
					grokPrepR1RequireProfile(t, "GROK_EXPLICIT_DEFAULT_ONLY", got, err, DefaultName, alternate)
				} else if arm == "unset" || arm == "blank" {
					// Unselected: Grok's own documented default, ~/.grok.
					grokPrepR1RequireProfile(t, "GROK_UNSET_DEFAULTS_TO_NATIVE_DIR", got, err, DefaultName, filepath.Join(f.home, ".grok"))
				} else if err == nil || !strings.Contains(strings.ToUpper(err.Error()), "GROK_HOME") {
					t.Fatalf("GROK_DEFAULT_EXPLICIT_ROOT_CATEGORY: arm=%s err=%v", arm, err)
				}
			}
			ps, listErr := List("grok")
			switch arm {
			case "unset", "blank":
				if listErr != nil || len(ps) != 1 || ps[0].Name != "Named" {
					t.Fatalf("GROK_LIST_OMITS_UNSELECTED_DEFAULT: n=%d err=%v", len(ps), listErr)
				}
			case "alternate":
				if listErr != nil || len(ps) != 2 || ps[0].Name != DefaultName || ps[0].Home != alternate {
					t.Fatalf("GROK_LIST_EXPLICIT_DEFAULT: n=%d err=%v", len(ps), listErr)
				}
			default:
				if listErr == nil {
					t.Fatal("GROK_LIST_MALFORMED_DEFAULT_REFUSED")
				}
			}
			if _, err := Resolve("grok", "Missing"); err == nil {
				t.Fatal("GROK_MISSING_NAME_NEVER_DEFAULTS")
			}
			if _, err := ResolveInspection("grok", "Missing"); err == nil {
				t.Fatal("GROK_MISSING_INSPECTION_NEVER_DEFAULTS")
			}
			if after := grokPrepR1Tree(t, f.root); !reflect.DeepEqual(before, after) {
				t.Fatal("GROK_PASSIVE_SELECTION_NO_MUTATION")
			}
		})
	}
}

func TestGrokPreparationRootAdmissionWithoutPermissionRepair(t *testing.T) {
	for _, arm := range []string{"private", "missing", "relative", "filesystem-root", "cleaned-root", "symlink", "regular-file", "mode0755", "mode0710"} {
		t.Run(arm, func(t *testing.T) {
			f := grokPrepR1New(t)
			// Missing provider support is a precondition failure, never evidence
			// that one of these specific unsafe-root guards works.
			if _, err := ProviderFor("grok"); err != nil {
				t.Fatalf("GROK_ROOT_ADMISSION_REQUIRES_METADATA_SUPPORT: %v", err)
			}
			root := filepath.Join(f.root, "selected")
			healthy := arm == "private" || arm == "missing"
			switch arm {
			case "private":
				grokPrepR1PrivateDir(t, root)
			case "relative":
				root = "relative-root"
			case "filesystem-root":
				root = string(filepath.Separator)
			case "cleaned-root":
				root = string(filepath.Separator) + "synthetic-nonexistent/.."
			case "symlink":
				target := grokPrepR1PrivateDir(t, filepath.Join(f.root, "foreign"))
				if err := os.Symlink(target, root); err != nil {
					t.Fatal(err)
				}
			case "regular-file":
				if err := os.WriteFile(root, []byte("synthetic-owned-canary"), 0600); err != nil {
					t.Fatal(err)
				}
			case "mode0755", "mode0710":
				grokPrepR1PrivateDir(t, root)
				mode := os.FileMode(0755)
				if arm == "mode0710" {
					mode = 0710
				}
				if err := os.Chmod(root, mode); err != nil {
					t.Fatal(err)
				}
			}
			grokPrepR1Registry(t, f, "grok", []Profile{{Name: "Selected", Home: root}})
			t.Setenv("GROK_HOME", root)
			before := grokPrepR1Tree(t, f.root)
			for _, resolve := range []struct {
				name string
				call func() (Profile, error)
			}{
				{"named", func() (Profile, error) { return Resolve("grok", "Selected") }},
				{"inspection", func() (Profile, error) { return ResolveInspection("grok", "Selected") }},
				{"default", func() (Profile, error) { return Resolve("grok", DefaultName) }},
			} {
				got, err := resolve.call()
				if healthy {
					if err != nil || got.Home != root {
						t.Fatalf("GROK_HEALTHY_ROOT_ADMITTED: arm=%s route=%s err=%v", arm, resolve.name, err)
					}
				} else if err == nil {
					t.Fatalf("GROK_UNSAFE_ROOT_REFUSED: arm=%s route=%s", arm, resolve.name)
				}
			}
			if after := grokPrepR1Tree(t, f.root); !reflect.DeepEqual(before, after) {
				t.Fatalf("GROK_PASSIVE_ROOT_NO_REPAIR: arm=%s", arm)
			}
		})
	}
}

func TestGrokPreparationAddRejectsForeignFinalRoot(t *testing.T) {
	for _, arm := range []string{"fresh", "private", "symlink", "regular-file", "mode0755", "mode0710"} {
		t.Run(arm, func(t *testing.T) {
			f := grokPrepR1New(t)
			if _, err := ProviderFor("grok"); err != nil {
				t.Fatalf("GROK_ADD_ADMISSION_REQUIRES_METADATA_SUPPORT: %v", err)
			}
			name := "synthetic-target"
			target := filepath.Join(f.support, "agent-accounts", "grok", name)
			if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
				t.Fatal(err)
			}
			foreign := grokPrepR1PrivateDir(t, filepath.Join(f.root, "foreign"))
			marker := filepath.Join(foreign, "vendor-owned-marker")
			if err := os.WriteFile(marker, []byte("opaque-synthetic-state"), 0600); err != nil {
				t.Fatal(err)
			}
			switch arm {
			case "private":
				grokPrepR1PrivateDir(t, target)
			case "symlink":
				if err := os.Symlink(foreign, target); err != nil {
					t.Fatal(err)
				}
			case "regular-file":
				if err := os.WriteFile(target, []byte("synthetic-final-file"), 0600); err != nil {
					t.Fatal(err)
				}
			case "mode0755", "mode0710":
				grokPrepR1PrivateDir(t, target)
				mode := os.FileMode(0755)
				if arm == "mode0710" {
					mode = 0710
				}
				if err := os.Chmod(target, mode); err != nil {
					t.Fatal(err)
				}
			}
			beforeForeign := grokPrepR1Tree(t, foreign)
			var beforeTarget map[string]string
			if arm != "fresh" {
				beforeTarget = grokPrepR1Tree(t, target)
			}
			p, err := Add("grok", name)
			if arm == "fresh" || arm == "private" {
				if err != nil || p.Home != target || !p.Managed {
					t.Fatalf("GROK_HEALTHY_ADD: arm=%s err=%v", arm, err)
				}
				info, err := os.Lstat(target)
				if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
					t.Fatalf("GROK_ADD_PRIVATE_MODE: %v", err)
				}
			} else {
				if err == nil {
					t.Fatalf("GROK_ADD_FOREIGN_ROOT_REFUSED: arm=%s", arm)
				}
				if !reflect.DeepEqual(beforeTarget, grokPrepR1Tree(t, target)) {
					t.Fatalf("GROK_ADD_FOREIGN_ROOT_NOT_REPAIRED: arm=%s", arm)
				}
				if _, err := Resolve("grok", name); err == nil {
					t.Fatal("GROK_REFUSED_ADD_NOT_REGISTERED")
				}
			}
			if !reflect.DeepEqual(beforeForeign, grokPrepR1Tree(t, foreign)) {
				t.Fatal("GROK_FOREIGN_TARGET_UNCHANGED")
			}
		})
	}
}

func TestGrokPreparationRemoveAndDataUseStayMetadataOnly(t *testing.T) {
	grokPrepR1New(t)
	p, err := Add("grok", "synthetic-remove")
	if err != nil {
		t.Fatalf("GROK_REMOVE_REQUIRES_METADATA_SUPPORT: %v", err)
	}
	marker := filepath.Join(p.Home, "vendor-owned-marker")
	if err := os.WriteFile(marker, []byte("opaque-synthetic-state"), 0600); err != nil {
		t.Fatal(err)
	}
	before := grokPrepR1Tree(t, p.Home)
	if len(ProductFamilies("grok")) != 0 {
		t.Fatal("GROK_NATIVE_PRODUCT_FAMILIES_NOT_INVENTED")
	}
	for _, q := range []Profile{p, {Name: DefaultName, Home: p.Home}} {
		if EffectiveDataUse("grok", q, time.Now()).Status != privacydata.StatusUnknown {
			t.Fatal("GROK_NATIVE_DATA_USE_UNKNOWN")
		}
	}
	if _, err := SetDataUse("grok", p.Name, "paid_api", "no_training", 24*time.Hour, time.Now()); err == nil {
		t.Fatal("GROK_XAI_API_ATTESTATION_NOT_PROMOTED")
	}
	if err := Remove("grok", p.Name); err != nil {
		t.Fatalf("GROK_REMOVE_METADATA: %v", err)
	}
	if _, err := Resolve("grok", p.Name); err == nil {
		t.Fatal("GROK_REMOVED_NAME_NOT_RESOLVABLE")
	}
	if !reflect.DeepEqual(before, grokPrepR1Tree(t, p.Home)) {
		t.Fatal("GROK_REMOVE_PRESERVES_VENDOR_ROOT")
	}
}
