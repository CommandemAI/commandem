package privacygate

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/privacy"
)

// Observed from the real pinned d43122c4 scanner and unchanged v1 WorkspaceScan
// writer on 2026-10-17. The original cache SHA256 is
// fce81220318542cb0327d7444ff991e2598d04103da3e60c6481f8bffd1f509b.
// This projection is a regression artifact; only the retained producer receipt
// establishes historical execution. Each fixture rebuilds its own v1 key.
const observedLegacyWorkspaceScanJSON = `{"schema_version":1,"files_scanned":0,"bytes_scanned":0,"findings":[],"counts":{},"restricted_context":false,"truncated":false}`
const observedLegacyWorkspaceStoredAt = "2026-10-17T23:04:28.57256Z"

const workspaceContractMarker = "CACHE_CONTRACT_SENTINEL\n"
const workspaceContractFilename = " tracked-cache.txt "

func workspaceContractPolicy() privacy.ProjectPolicy {
	return privacy.ProjectPolicy{Classification: privacy.ClassificationConfidential, SensitivePatterns: []string{"^CACHE_CONTRACT_SENTINEL$"}}
}

func workspaceContractGit(t *testing.T, root string, args ...string) []byte {
	t.Helper()
	bin, err := exec.LookPath("git")
	if err != nil {
		t.Fatal("INVALID real Git unavailable")
	}
	cmd := exec.Command(bin, append([]string{"-C", root}, args...)...)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal("INVALID cache-contract Git fixture command")
	}
	return out
}

func workspaceContractIsolate(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "commandem"))
	for _, key := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_COMMON_DIR", "GIT_PREFIX", "GIT_ALTERNATE_OBJECT_DIRECTORIES"} {
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatal("INVALID cache-contract Git pin isolation")
		}
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_COUNT", "0")
	template := filepath.Join(home, "empty-template")
	if err := os.Mkdir(template, 0700); err != nil {
		t.Fatal("INVALID empty Git template")
	}
	t.Setenv("GIT_TEMPLATE_DIR", template)
}

func workspaceContractFixture(t *testing.T, body string) string {
	t.Helper()
	workspaceContractIsolate(t)
	root := t.TempDir()
	workspaceContractGit(t, root, "init", "-b", "main")
	if err := os.WriteFile(filepath.Join(root, workspaceContractFilename), []byte(body), 0600); err != nil {
		t.Fatal("INVALID cache-contract project fixture")
	}
	workspaceContractGit(t, root, "add", "--", workspaceContractFilename)
	workspaceContractGit(t, root, "-c", "user.name=Fixture", "-c", "user.email=fixture@users.noreply.github.com", "commit", "-m", "synthetic cache contract fixture")
	workspaceContractWitness(t, root, body)
	return root
}

func workspaceContractWitness(t *testing.T, root, indexedBody string) {
	t.Helper()
	names := workspaceContractGit(t, root, "ls-files", "-z", "--cached", "--exclude-standard")
	if string(names) != workspaceContractFilename+"\x00" {
		t.Fatal("INVALID cache-contract exact NUL filename witness")
	}
	blob := workspaceContractGit(t, root, "show", ":"+workspaceContractFilename)
	if string(blob) != indexedBody {
		t.Fatal("INVALID cache-contract exact indexed-body witness")
	}
	head := strings.TrimSpace(string(workspaceContractGit(t, root, "rev-parse", "HEAD")))
	if len(head) != 40 {
		t.Fatal("INVALID cache-contract fixture HEAD")
	}
	t.Logf("CACHE_PROJECT_WITNESS head=%s raw_nul_quoted=%q indexed_body_sha256=%x", head, string(names), sha256.Sum256(blob))
}

// This is the exact pre-change workspaceCacheKey algorithm, copied before any
// contract treatment. The version argument exists ONLY in test code: v1 binds
// genuine legacy evidence to newly created regression fixture roots, while an
// unknown future version generates a mismatch control. Production adds no API.
func workspaceContractKeyForFixture(root string, policy privacy.ProjectPolicy, version string) string {
	abs, err := filepath.Abs(root)
	if err != nil {
		abs = root
	}
	sum := sha256.New()
	fmt.Fprintf(sum, "%s\n%s\n%s\n", version, abs, headSHA(abs))
	fmt.Fprintf(sum, "%s\n%s\n", policy.EffectiveClassification(), policy.EffectiveMinimumPosture())
	restricted := append([]string(nil), policy.RestrictedPaths...)
	patterns := append([]string(nil), policy.SensitivePatterns...)
	categories := append([]string(nil), policy.Categories...)
	sort.Strings(restricted)
	sort.Strings(patterns)
	sort.Strings(categories)
	fmt.Fprintf(sum, "%s\n%s\n%s\n", strings.Join(restricted, "\x00"), strings.Join(patterns, "\x00"), strings.Join(categories, "\x00"))
	return hex.EncodeToString(sum.Sum(nil))
}

// The external bounded qualification driver runs this helper with the actual
// pinned OLD scanner and OLD workspace.go overlays. It leaves real writer bytes
// at the ordinary private cache path; no handwritten ScanResult stands in for
// historical execution. The normal suite reaches an inert helper by default.
func TestWorkspaceCacheContractLegacyProducer(t *testing.T) {
	if os.Getenv("COMMANDEM_PRIVACY_CACHE_PRODUCER") != "1" {
		return
	}
	root := os.Getenv("COMMANDEM_PRIVACY_CACHE_PROJECT")
	if root == "" || os.Getenv("COMMANDEM_HOME") == "" {
		t.Fatal("INVALID legacy producer ownership inputs")
	}
	workspaceContractWitness(t, root, workspaceContractMarker)
	scan, err := WorkspaceScan(root, workspaceContractPolicy())
	if err != nil {
		t.Fatal("INVALID legacy workspace producer failed")
	}
	encoded, err := json.Marshal(scan)
	if err != nil {
		t.Fatal("INVALID legacy scan projection encoding")
	}
	t.Logf("GENUINE_LEGACY_SCAN %s", encoded)
	if scan.FilesScanned != 0 || scan.BytesScanned != 0 || len(scan.Findings) != 0 || scan.Truncated {
		t.Fatal("INVALID selected old scanner did not reproduce the filename miss")
	}
}

func TestWorkspaceCacheLegacyContractMiss(t *testing.T) {
	qualifying := os.Getenv("COMMANDEM_PRIVACY_CACHE_QUALIFICATION") == "1"
	var root string
	if qualifying {
		root = os.Getenv("COMMANDEM_PRIVACY_CACHE_PROJECT")
		if root == "" || os.Getenv("COMMANDEM_HOME") == "" {
			t.Fatal("INVALID qualification requires genuine external producer project/support")
		}
		workspaceContractWitness(t, root, workspaceContractMarker)
	} else {
		root = workspaceContractFixture(t, workspaceContractMarker)
		if observedLegacyWorkspaceScanJSON == "" || observedLegacyWorkspaceStoredAt == "" {
			t.Fatal("INVALID observed legacy fixture has not been captured")
		}
		var scan json.RawMessage = []byte(observedLegacyWorkspaceScanJSON)
		b, err := json.Marshal(map[string]any{"key": workspaceContractKeyForFixture(root, workspaceContractPolicy(), "v1"), "stored_at": observedLegacyWorkspaceStoredAt, "scan": scan})
		if err != nil || os.MkdirAll(filepath.Dir(workspaceCachePath()), 0700) != nil || os.WriteFile(workspaceCachePath(), b, 0600) != nil {
			t.Fatal("INVALID durable legacy regression fixture")
		}
	}
	beforeHead := headSHA(root)
	legacyBytes, err := os.ReadFile(workspaceCachePath())
	if err != nil {
		t.Fatal("INVALID legacy cache evidence missing")
	}
	var legacy workspaceCacheEntry
	if json.Unmarshal(legacyBytes, &legacy) != nil || legacy.Key != workspaceContractKeyForFixture(root, workspaceContractPolicy(), "v1") || legacy.Scan.FilesScanned != 0 || legacy.Scan.BytesScanned != 0 || len(legacy.Scan.Findings) != 0 || legacy.Scan.Truncated {
		t.Fatal("INVALID genuine legacy cache identity/projection")
	}
	if _, exists := workspaceMemo.Load(workspaceCacheKey(root, workspaceContractPolicy())); exists {
		t.Fatal("INVALID consumer is not cold for its unique project key")
	}
	fresh, err := privacy.ScanProject(root, workspaceContractPolicy(), privacy.ScanOptions{})
	if err != nil || fresh.FilesScanned != 1 || len(fresh.Findings) != 1 || fresh.Findings[0].Kind != "configured_pattern" || fresh.Findings[0].Path != workspaceContractFilename {
		t.Fatal("INVALID independent current scan did not receive the selected marker")
	}
	cached, err := WorkspaceScan(root, workspaceContractPolicy())
	if err != nil {
		t.Fatal("INVALID current cache consumer failed")
	}
	t.Logf("CACHE_CONTRACT_COMPARISON legacy_files=%d legacy_findings=%d fresh_files=%d fresh_findings=%d consumed_files=%d consumed_findings=%d", legacy.Scan.FilesScanned, len(legacy.Scan.Findings), fresh.FilesScanned, len(fresh.Findings), cached.FilesScanned, len(cached.Findings))
	if cached.FilesScanned != fresh.FilesScanned || cached.BytesScanned != fresh.BytesScanned || len(cached.Findings) != 1 || cached.Findings[0].Path != workspaceContractFilename {
		t.Error("legacy scanner contract was reused instead of the actual current scan")
	}
	if headSHA(root) != beforeHead {
		t.Error("project HEAD changed across legacy/current comparison")
	}
}

func TestWorkspaceCacheCurrentContractHitAndDirtyLimit(t *testing.T) {
	if _, supported := workspaceCacheOpenFlags(); !supported {
		t.Skip("optional disk-cache hits require a qualified nonblocking no-follow open; unsupported fallback is tested separately")
	}
	root := workspaceContractFixture(t, workspaceContractMarker)
	policy := workspaceContractPolicy()
	first, err := WorkspaceScan(root, policy)
	if err != nil || len(first.Findings) != 1 {
		t.Fatal("INVALID current-cache healthy initial scan")
	}
	before, err := os.ReadFile(workspaceCachePath())
	if err != nil {
		t.Fatal("INVALID current-cache receipt")
	}
	if err := os.WriteFile(filepath.Join(root, workspaceContractFilename), []byte("ordinary fixture text\n"), 0600); err != nil {
		t.Fatal("INVALID deliberate same-HEAD dirty fixture")
	}
	workspaceMemo.Delete(workspaceCacheKey(root, policy)) // force the disk-cache path
	second, err := WorkspaceScan(root, policy)
	after, readErr := os.ReadFile(workspaceCachePath())
	if err != nil || readErr != nil || string(before) != string(after) || len(second.Findings) != 1 || second.Findings[0].Path != workspaceContractFilename {
		t.Fatal("current contract cache hit or deliberate dirty-edit bound changed")
	}
	fresh, err := privacy.ScanProject(root, policy, privacy.ScanOptions{})
	if err != nil || len(fresh.Findings) != 0 {
		t.Fatal("INVALID independent dirty-file opposite")
	}
}

func TestWorkspaceCacheWrongMalformedAndUnknownKeysMiss(t *testing.T) {
	for _, mode := range []string{"wrong-key", "malformed", "unknown-future-key"} {
		t.Run(mode, func(t *testing.T) {
			root := workspaceContractFixture(t, "ordinary fixture text\n")
			policy := workspaceContractPolicy()
			first, err := WorkspaceScan(root, policy)
			if err != nil || len(first.Findings) != 0 {
				t.Fatal("INVALID current healthy cache seed")
			}
			b, err := os.ReadFile(workspaceCachePath())
			if err != nil {
				t.Fatal("INVALID current cache bytes")
			}
			var entry workspaceCacheEntry
			if json.Unmarshal(b, &entry) != nil {
				t.Fatal("INVALID current cache parse")
			}
			switch mode {
			case "wrong-key":
				entry.Key = "wrong-key-fixture"
				b, err = json.Marshal(entry)
			case "malformed":
				b = []byte("{not-json")
			case "unknown-future-key":
				entry.Key = workspaceContractKeyForFixture(root, policy, "future-unknown-fixture")
				b, err = json.Marshal(entry)
			}
			if err != nil || os.WriteFile(workspaceCachePath(), b, 0600) != nil || os.WriteFile(filepath.Join(root, workspaceContractFilename), []byte(workspaceContractMarker), 0600) != nil {
				t.Fatal("INVALID mismatched-cache marker fixture")
			}
			workspaceMemo.Delete(workspaceCacheKey(root, policy))
			got, err := WorkspaceScan(root, policy)
			if err != nil || len(got.Findings) != 1 || got.Findings[0].Path != workspaceContractFilename {
				t.Fatal("mismatched cache was treated as scan authority")
			}
		})
	}
}
