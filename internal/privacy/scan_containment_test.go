package privacy

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const scanContainmentSentinel = "OUTSIDE_SCAN_SENTINEL\n"

func scanContainmentWrite(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal("INVALID containment fixture directory")
	}
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal("INVALID containment fixture file")
	}
}

func scanContainmentLink(t *testing.T, target, path string) {
	t.Helper()
	if err := os.Symlink(target, path); err != nil {
		t.Fatal("INVALID containment fixture symlink")
	}
}

func scanContainmentGit(t *testing.T, root string, args ...string) []byte {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal("INVALID real Git unavailable")
	}
	cmd := exec.Command(git, append([]string{"-C", root}, args...)...)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal("INVALID real Git fixture command failed")
	}
	return out
}

func TestPrivacyScanContainment(t *testing.T) {
	// No t.Parallel: the real scanner's Git route inherits these explicit
	// temporary fixture roots and the isolated Git configuration environment.
	for _, name := range []string{
		"explicit_regular", "explicit_nested_regular", "explicit_leaf_external",
		"explicit_ancestor_external", "explicit_leaf_internal", "explicit_ancestor_internal",
		"explicit_mixed_regular_and_link", "tracked_regular", "tracked_leaf_external",
		"tracked_ancestor_replaced", "walk_fallback_external_link",
	} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("COMMANDEM_HOME", filepath.Join(home, "commandem"))
			for _, key := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_COMMON_DIR", "GIT_PREFIX", "GIT_ALTERNATE_OBJECT_DIRECTORIES"} {
				t.Setenv(key, "")
				// Git distinguishes an empty repository-pin variable from absent.
				if err := os.Unsetenv(key); err != nil {
					t.Fatal("INVALID Git pin isolation")
				}
			}
			t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
			t.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)
			t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
			t.Setenv("GIT_CONFIG_COUNT", "0")
			t.Setenv("GIT_TEMPLATE_DIR", filepath.Join(home, "empty-template"))
			if err := os.Mkdir(filepath.Join(home, "empty-template"), 0700); err != nil {
				t.Fatal("INVALID Git template isolation")
			}
			root, outside := t.TempDir(), t.TempDir()
			external := filepath.Join(outside, "fixture.txt")
			scanContainmentWrite(t, external, scanContainmentSentinel)
			opts := ScanOptions{}
			wantFiles := 0
			switch name {
			case "explicit_regular":
				scanContainmentWrite(t, filepath.Join(root, "fixture.txt"), scanContainmentSentinel)
				opts.Paths = []string{"fixture.txt"}
				wantFiles = 1
			case "explicit_nested_regular":
				scanContainmentWrite(t, filepath.Join(root, "nested", "fixture.txt"), scanContainmentSentinel)
				opts.Paths = []string{"nested/fixture.txt"}
				wantFiles = 1
			case "explicit_leaf_external":
				scanContainmentLink(t, external, filepath.Join(root, "link.txt"))
				opts.Paths = []string{"link.txt"}
			case "explicit_ancestor_external":
				scanContainmentLink(t, outside, filepath.Join(root, "linked"))
				opts.Paths = []string{"linked/fixture.txt"}
			case "explicit_leaf_internal":
				scanContainmentWrite(t, filepath.Join(root, "fixture.txt"), scanContainmentSentinel)
				scanContainmentLink(t, "fixture.txt", filepath.Join(root, "link.txt"))
				opts.Paths = []string{"link.txt"}
			case "explicit_ancestor_internal":
				scanContainmentWrite(t, filepath.Join(root, "actual", "fixture.txt"), scanContainmentSentinel)
				scanContainmentLink(t, "actual", filepath.Join(root, "linked"))
				opts.Paths = []string{"linked/fixture.txt"}
			case "explicit_mixed_regular_and_link":
				scanContainmentWrite(t, filepath.Join(root, "fixture.txt"), scanContainmentSentinel)
				scanContainmentLink(t, external, filepath.Join(root, "link.txt"))
				opts.Paths = []string{"fixture.txt", "link.txt"}
				wantFiles = 1
			case "tracked_regular":
				scanContainmentGit(t, root, "init", "-b", "main")
				scanContainmentWrite(t, filepath.Join(root, "fixture.txt"), scanContainmentSentinel)
				scanContainmentGit(t, root, "add", "fixture.txt")
				if string(scanContainmentGit(t, root, "show", ":fixture.txt")) != scanContainmentSentinel {
					t.Fatal("INVALID tracked regular-file blob witness")
				}
				wantFiles = 1
			case "tracked_leaf_external":
				scanContainmentGit(t, root, "init", "-b", "main")
				scanContainmentLink(t, external, filepath.Join(root, "link.txt"))
				scanContainmentGit(t, root, "add", "link.txt")
				blob := string(scanContainmentGit(t, root, "show", ":link.txt"))
				if blob != external || blob == scanContainmentSentinel {
					t.Fatal("INVALID Git link blob/target-content distinction")
				}
			case "tracked_ancestor_replaced":
				scanContainmentGit(t, root, "init", "-b", "main")
				tracked := filepath.Join(root, "nested", "fixture.txt")
				original := "ordinary tracked source\n"
				scanContainmentWrite(t, tracked, original)
				scanContainmentGit(t, root, "add", "nested/fixture.txt")
				if string(scanContainmentGit(t, root, "show", ":nested/fixture.txt")) != original {
					t.Fatal("INVALID original tracked file witness")
				}
				if err := os.Remove(tracked); err != nil {
					t.Fatal("INVALID tracked file replacement")
				}
				if err := os.Remove(filepath.Dir(tracked)); err != nil {
					t.Fatal("INVALID tracked parent replacement")
				}
				scanContainmentLink(t, outside, filepath.Join(root, "nested"))
			case "walk_fallback_external_link":
				scanContainmentLink(t, external, filepath.Join(root, "link.txt"))
				scanContainmentLink(t, outside, filepath.Join(root, "linked"))
			default:
				t.Fatal("INVALID unhandled containment fixture")
			}
			result, err := ScanProject(root, ProjectPolicy{SensitivePatterns: []string{"^OUTSIDE_SCAN_SENTINEL$"}}, opts)
			if err != nil {
				t.Fatal("INVALID ScanProject fixture refusal")
			}
			wantBytes := int64(wantFiles * len(scanContainmentSentinel))
			if result.FilesScanned != wantFiles || result.BytesScanned != wantBytes || len(result.Findings) != wantFiles || result.Counts["operator_pattern"] != wantFiles {
				t.Errorf("containment observation files=%d bytes=%d findings=%d operator=%d; want files=%d bytes=%d findings=%d", result.FilesScanned, result.BytesScanned, len(result.Findings), result.Counts["operator_pattern"], wantFiles, wantBytes, wantFiles)
			}
			if result.Truncated || result.RestrictedContext {
				t.Error("unexpected cap or restricted-path state in containment fixture")
			}
			for _, finding := range result.Findings {
				if finding.Kind != "configured_pattern" || finding.Line != 1 || strings.Contains(finding.Path, outside) || strings.Contains(finding.Path, "OUTSIDE_SCAN_SENTINEL") {
					t.Error("finding did not preserve content-free relative source contract")
				}
			}
		})
	}
}
