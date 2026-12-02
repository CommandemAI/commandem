package e2e

// Mission m-3c5dd472: `model --agent <acp preset> --json` read the agent's
// model list by opening a session, and Copilot keeps every session it opens, so
// each model-picker refresh left one more empty session behind (26 measured).
// The list is now cached per agent, account and CLI version. These cases drive
// the REAL binary against the fake ACP peers and count `session-new` events in
// the fake agent's own log: the number of sessions the agent was asked to open.

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type acpCacheWire struct {
	Agent         string            `json:"agent"`
	Models        []string          `json:"models"`
	ModelLabels   map[string]string `json:"model_labels"`
	CatalogStatus string            `json:"catalog_status"`
	Current       string            `json:"current_model"`
	CatalogSource string            `json:"catalog_source"`
	FetchedAt     string            `json:"fetched_at"`
}

type acpCacheRig struct {
	t       *testing.T
	c       *cli
	env     []string
	logPath string
	support string
}

func newACPCacheRig(t *testing.T, extra ...string) *acpCacheRig {
	t.Helper()
	fakes, err := filepath.Abs(filepath.Join("..", "fakeagents"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 is needed for the fake ACP peers")
	}
	c := newCLI(t)
	bin := t.TempDir()
	for _, name := range []string{"copilot", "opencode", "cursor-agent"} {
		if err := os.Symlink(filepath.Join(fakes, name), filepath.Join(bin, name)); err != nil {
			t.Fatal(err)
		}
	}
	r := &acpCacheRig{t: t, c: c, logPath: filepath.Join(c.home, "fake.log"), support: filepath.Join(c.home, "support")}
	r.env = append([]string{"PATH=" + bin + ":" + os.Getenv("PATH"),
		"COMMANDEM_HOME=" + r.support,
		"FAKE_AGENT_LOG=" + r.logPath,
		"FAKE_ACP_STATE=" + filepath.Join(c.home, "fake-state"),
		"COPILOT_HOME=" + filepath.Join(c.home, "copilot-home"),
		"FAKE_ACP_MODELS=model-a,model-b"}, extra...)
	// Unconfined, as the flow tests do: the fake peer is not sandbox-exec safe.
	for _, preset := range acpCachePresets {
		if out, stderr, code := c.runEnv(r.env, "acp", "add", preset, "--preset", preset, "--sandbox", "none", "--json"); code != 0 {
			t.Fatalf("acp add %s: %d %s %s", preset, code, out, stderr)
		}
	}
	return r
}

func (r *acpCacheRig) sessions() int {
	b, _ := os.ReadFile(r.logPath)
	return strings.Count(string(b), `"event": "session-new"`)
}

// diagnose names why a second refresh missed the cache: the fake agent's own
// log (version probes show as cli events, sessions as session-new) and the
// cache files on disk with their versions.
func (r *acpCacheRig) diagnose() string {
	log, _ := os.ReadFile(r.logPath)
	files, _ := filepath.Glob(filepath.Join(r.support, "acp_model_cache", "*.json"))
	var b strings.Builder
	b.WriteString("fake agent log:\n" + string(log) + "\ncache files:\n")
	for _, f := range files {
		raw, _ := os.ReadFile(f)
		b.WriteString(f + ": " + string(raw) + "\n")
	}
	if len(files) == 0 {
		b.WriteString("(none: the first run cached nothing, so its version probe likely failed)\n")
	}
	return b.String()
}

func (r *acpCacheRig) model(extraEnv []string, args ...string) (acpCacheWire, string, string, int) {
	r.t.Helper()
	out, stderr, code := r.c.runEnv(append(append([]string{}, r.env...), extraEnv...), args...)
	var w acpCacheWire
	if code == 0 && strings.HasPrefix(strings.TrimSpace(out), "{") {
		if err := json.Unmarshal([]byte(out), &w); err != nil {
			r.t.Fatalf("model json: %v\n%s", err, out)
		}
	}
	return w, out, stderr, code
}

var acpCachePresets = []string{"copilot", "opencode", "cursor"}

// The coordinator's red test: two refreshes, one session.
func TestACPModelListRefreshOpensOneSession(t *testing.T) {
	for _, preset := range acpCachePresets {
		preset := preset
		t.Run(preset, func(t *testing.T) {
			t.Parallel()
			r := newACPCacheRig(t)
			first, _, stderr, code := r.model(nil, "model", "--agent", preset, "--json")
			if code != 0 || first.CatalogStatus != "available" || len(first.Models) != 2 {
				t.Fatalf("first run: exit=%d status=%q models=%v stderr=%s", code, first.CatalogStatus, first.Models, stderr)
			}
			second, _, _, code := r.model(nil, "model", "--agent", preset, "--json")
			if code != 0 {
				t.Fatalf("second run exit %d", code)
			}
			if got := r.sessions(); got != 1 {
				t.Fatalf("%s: session-new events after two refreshes = %d, want 1 (load %s)\n%s", preset, got, loadAvgString(), r.diagnose())
			}
			if first.CatalogSource != "live" || second.CatalogSource != "cache" {
				t.Fatalf("catalog_source live/cache = %q/%q", first.CatalogSource, second.CatalogSource)
			}
			// Same list either way; only the source differs.
			if strings.Join(first.Models, ",") != strings.Join(second.Models, ",") ||
				first.CatalogStatus != second.CatalogStatus || first.Current != second.Current ||
				len(first.ModelLabels) != len(second.ModelLabels) || first.FetchedAt == "" || first.FetchedAt != second.FetchedAt {
				t.Fatalf("live and cached differ: %+v vs %+v", first, second)
			}
			// --refresh bypasses the read and opens a session again.
			third, _, _, code := r.model(nil, "model", "--agent", preset, "--json", "--refresh")
			if code != 0 || third.CatalogSource != "live" || r.sessions() != 2 {
				t.Fatalf("--refresh: exit=%d source=%q sessions=%d, want live and 2", code, third.CatalogSource, r.sessions())
			}
			// The refreshed result was written: the next plain run is a cache hit.
			if fourth, _, _, _ := r.model(nil, "model", "--agent", preset, "--json"); fourth.CatalogSource != "cache" || r.sessions() != 2 {
				t.Fatalf("after --refresh: source=%q sessions=%d, want cache and 2", fourth.CatalogSource, r.sessions())
			}
			// The cache file is private and holds only ids and labels.
			files, _ := filepath.Glob(filepath.Join(r.support, "acp_model_cache", "*.json"))
			if len(files) != 1 {
				t.Fatalf("cache files = %v", files)
			}
			if st, err := os.Stat(files[0]); err != nil || st.Mode().Perm() != 0o600 {
				t.Fatalf("cache file mode: %v %v", st, err)
			}
			if st, err := os.Stat(filepath.Dir(files[0])); err != nil || st.Mode().Perm() != 0o700 {
				t.Fatalf("cache dir mode: %v %v", st, err)
			}
		})
	}
}

func TestACPModelListRefreshReusesUnreportedCopilotCatalog(t *testing.T) {
	r := newACPCacheRig(t)
	args := []string{"model", "--agent", "copilot", "--json"}
	noModels := []string{"FAKE_ACP_MODELS="}
	first, _, stderr, code := r.model(noModels, args...)
	if code != 0 || first.CatalogStatus != "unavailable" || len(first.Models) != 0 ||
		first.CatalogSource != "live" || r.sessions() != 1 {
		t.Fatalf("first no-list answer: exit=%d wire=%+v sessions=%d stderr=%s", code, first, r.sessions(), stderr)
	}
	second, _, stderr, code := r.model(noModels, args...)
	if code != 0 || second.CatalogStatus != "unavailable" || len(second.Models) != 0 ||
		second.CatalogSource != "cache" || r.sessions() != 1 ||
		first.FetchedAt == "" || second.FetchedAt != first.FetchedAt {
		t.Fatalf("second refresh must not reopen a session: exit=%d wire=%+v sessions=%d first fetched=%q stderr=%s",
			code, second, r.sessions(), first.FetchedAt, stderr)
	}

	// An explicit refresh still asks the agent and replaces the no-list
	// observation when the peer starts reporting a catalog.
	refreshed, _, stderr, code := r.model(nil, append(args, "--refresh")...)
	if code != 0 || refreshed.CatalogStatus != "available" || refreshed.CatalogSource != "live" ||
		len(refreshed.Models) != 2 || r.sessions() != 2 {
		t.Fatalf("explicit refresh: exit=%d wire=%+v sessions=%d stderr=%s", code, refreshed, r.sessions(), stderr)
	}
	if cached, _, _, code := r.model(noModels, args...); code != 0 ||
		cached.CatalogStatus != "available" || cached.CatalogSource != "cache" ||
		len(cached.Models) != 2 || r.sessions() != 2 {
		t.Fatalf("replacement cache: exit=%d wire=%+v sessions=%d", code, cached, r.sessions())
	}
}

// An upgraded CLI must not read the old list.
func TestACPModelListCacheIsKeyedByCLIVersion(t *testing.T) {
	r := newACPCacheRig(t)
	if _, _, _, code := r.model([]string{"FAKE_AGENT_VERSION=1.0.0"}, "model", "--agent", "copilot", "--json"); code != 0 {
		t.Fatal("first run failed")
	}
	if w, _, _, _ := r.model([]string{"FAKE_AGENT_VERSION=1.0.0"}, "model", "--agent", "copilot", "--json"); w.CatalogSource != "cache" || r.sessions() != 1 {
		t.Fatalf("same version: source=%q sessions=%d", w.CatalogSource, r.sessions())
	}
	if w, _, _, _ := r.model([]string{"FAKE_AGENT_VERSION=1.1.0"}, "model", "--agent", "copilot", "--json"); w.CatalogSource != "live" || r.sessions() != 2 {
		t.Fatalf("upgraded CLI: source=%q sessions=%d, want live and 2", w.CatalogSource, r.sessions())
	}
}

// --refresh is only meaningful for an ACP preset; elsewhere it is a usage error
// with clean stdout rather than a silently ignored flag.
func TestModelRefreshFlagIsRefusedOutsideACPPresets(t *testing.T) {
	c := newCLI(t)
	for _, args := range [][]string{
		{"model", "--agent", "codex", "--json", "--refresh"},
		{"model", "--json", "--refresh"},
	} {
		out, stderr, code := c.run(args...)
		if code != 2 || out != "" || !strings.HasPrefix(stderr, "commandem: --refresh applies only") || strings.Contains(stderr, "—") {
			t.Fatalf("%v: exit=%d stdout=%q stderr=%q, want 2, clean stdout, commandem: message", args, code, out, stderr)
		}
	}
}
