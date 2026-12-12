package privacygate

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// seamStatus records, per model-spawning source file, WHY provider bytes may
// leave from it. The 2026-09-23 audit found two spawn paths nobody had ever
// reasoned about (the usage probe and the Gemini ACP transport) because no
// artifact enumerated the seams at all. This table is that artifact: a new
// spawn site fails this test until its status is recorded here.
type seamStatus struct {
	gated  bool
	reason string
}

var spawnSeams = map[string]seamStatus{
	// Gated: these create the provider process that carries user context.
	"internal/agents/agents.go": {gated: true,
		reason: "headless claude turn; privacyPreflight runs before spawn"},
	"internal/agents/chat.go": {gated: true,
		reason: "persistent claude proxy; gated at spawn and again per user payload"},
	"internal/agents/agentproxy.go": {gated: true,
		reason: "codex/gemini/local resume-per-turn adapters; gated per turn"},
	"internal/llm/llm.go": {gated: true,
		reason: "eval/review provider CLIs and HTTP calls; gated before each query"},
	"cmd/commandem/autotriage.go": {gated: true,
		reason: "auto-triage sends project context; gated before spawn"},

	// Allowlisted: reached only through a gated path, or carries no project
	// context at all. Each entry states the fact that makes it safe.
	"internal/agents/claude_compat.go": {
		reason: "fixed bounded --version probe of the resolved claude binary with a 2s timeout, run once per binary; no project payload or model prompt; it runs in a fresh temp directory (removed afterwards) with a minimal environment (PATH, HOME, LANG, TMPDIR), so it sees no project directory or project env; vendor startup side effects are not certified absent"},
	"internal/agents/realusage.go": {
		reason: "subscription usage probe; a fixed argv with no project context or prompt"},
	"cmd/commandem/usageprobe_unix.go": {
		reason: "legacy subscription usage fallback; empty probe directory and fixed prompt carry no project or user context"},
	"internal/agents/geminiacp.go": {
		reason: "ACP transport reached only from the gated agentproxy turn path"},
	"internal/llm/structured.go": {
		reason: "structured-output entrypoints (claudeProvider/openaiProvider.QueryStructured) are reached in production only through AsStructuredProvider's guardedStructured decorator, which calls guardedProvider.privacyCheck (llm.go) before delegating -- the same gate llm.go's Query path uses"},
	"internal/actions/actions.go": {
		reason: "commandem open hands the user their own terminal; Commandem sends no payload"},
	"cmd/commandem/clis_safe_probe_exec_unix.go": {
		reason: "registry-declared fixed version/help argv only; no project payload or model prompt, and vendor startup side effects are not certified absent"},
	"cmd/commandem/clis_safe_probe_exec_other.go": {
		reason: "registry-declared fixed version/help argv only; no project payload or model prompt, and vendor startup side effects are not certified absent"},
	"cmd/commandem/clis_update_runtime.go": {
		reason: "fixed ps process census; free version/help and profile-status probes delegate to audited probe/setupstate seams without a project payload or model prompt"},
	"cmd/commandem/clis_update_process_unix.go": {
		reason: "guarded exact owning-package-manager install argv, not a Commandem model prompt; installer lifecycle scripts and inherited environment side effects are not a privacygate guarantee"},
	"cmd/commandem/setup_agents.go": {
		reason: "setup agents installs a missing agent CLI (owning-npm argv or a size/sha256-shown script run after a second confirm) and reads free status; no project payload or model prompt, and installer lifecycle side effects are not a privacygate guarantee"},
	"cmd/commandem/doctor_attribution.go": {
		reason: "fixed bounded --version only in a neutral temporary directory with a credential-free allowlisted environment; no project payload or model prompt; vendor startup side effects are not certified absent"},
	"cmd/commandem/doctor.go": {
		reason: "availability/auth preflight; no project context"},
	"cmd/commandem/account.go": {
		reason: "auth status and login; no project context"},
	"internal/agents/windowshape_identity.go": {
		reason: "fixed claude auth status --json argv only, with the credential-free status environment for the observed profile; no project payload or model prompt; output is reduced to a hash of method, plan, billing kind and org plus the plan string"},
	"cmd/commandem/model.go": {
		reason: "login status and model listing; no project context"},
	"cmd/commandem/model_gemini.go": {
		reason: "Gemini model discovery: initialize and session/new against an empty scratch directory, never a prompt, so no project context or user payload; confined by the macOS sandbox and a Google-only egress proxy, and refused when the sandbox is unavailable"},
	"internal/setupstate/probe.go": {
		reason: "bounded profile health only: fixed claude auth status --json or codex login status argv, no project payload or prompt; pure status environments, Gemini configuration read without a provider spawn"},
}

var (
	// Registry-resolved probes/updaters may construct an executable without
	// importing a vendor bin helper in the same source file. Keep those moved
	// constructors in the required inventory rather than silently losing them.
	// cliProbeCommand is the registry-derived probe command (built only from a
	// clitracking target by cliProbeRequest); the per-platform probe exec files
	// receive it instead of naming the registry themselves, so naming the type
	// counts as a binary reference. A rename of the type must update this.
	binRefPattern  = regexp.MustCompile(`\b(claudebin|codexbin|geminibin|antigravitybin|clitracking)\.|\bcliProbeCommand\b`)
	spawnPattern   = regexp.MustCompile(`\bexec\.Command(Context)?\(`)
	gatePattern    = regexp.MustCompile(`privacygate\.Check|privacyPreflight`)
	skippedDirName = map[string]bool{".git": true, ".build": true, "node_modules": true, "testdata": true}
)

func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("could not locate repository root")
		}
		dir = parent
	}
}

// TestPrivacyGateSeamCoverage fails when a new provider spawn appears that is
// neither gated nor explicitly allowlisted with a reason.
func TestPrivacyGateSeamCoverage(t *testing.T) {
	root := repoRoot(t)
	found := map[string]string{}
	for _, top := range []string{"internal", "cmd"} {
		base := filepath.Join(root, top)
		err := filepath.WalkDir(base, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if entry.IsDir() {
				if skippedDirName[entry.Name()] {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			data, readErr := os.ReadFile(path)
			if readErr != nil {
				return nil
			}
			body := string(data)
			if !binRefPattern.MatchString(body) || !spawnPattern.MatchString(body) {
				return nil
			}
			rel, relErr := filepath.Rel(root, path)
			if relErr != nil {
				return nil
			}
			found[filepath.ToSlash(rel)] = body
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(found) == 0 {
		t.Fatal("seam discovery found nothing; the detector is broken, not the code")
	}

	// binRefPattern counts cliProbeCommand as a binary reference so the probe's
	// per-platform exec files stay visible. If the type is renamed the pattern
	// silently stops matching them, so fail loudly instead.
	if !identifierInCommandemSource(t, root, probeCommandIdentifier) {
		t.Fatalf("identifier %s no longer exists in cmd/commandem source: update binRefPattern and the spawnSeams entries for the probe exec files to the new name", probeCommandIdentifier)
	}

	var ungoverned []string
	for rel, body := range found {
		status, known := spawnSeams[rel]
		if !known {
			ungoverned = append(ungoverned, rel+" (new provider spawn: gate it, or add an allowlist reason)")
			continue
		}
		if strings.TrimSpace(status.reason) == "" {
			ungoverned = append(ungoverned, rel+" (allowlisted with no reason)")
			continue
		}
		if status.gated && !gatePattern.MatchString(body) {
			ungoverned = append(ungoverned, rel+" (declared gated but calls no gate)")
		}
		if !status.gated && gatePattern.MatchString(body) {
			ungoverned = append(ungoverned, rel+" (calls the gate but is recorded as allowlisted)")
		}
	}
	sort.Strings(ungoverned)
	if len(ungoverned) > 0 {
		t.Fatalf("ungoverned model-spawning seams:\n  %s", strings.Join(ungoverned, "\n  "))
	}

	var stale []string
	for rel := range spawnSeams {
		if _, ok := found[rel]; !ok {
			stale = append(stale, rel)
		}
	}
	sort.Strings(stale)
	if len(stale) > 0 {
		t.Fatalf("spawnSeams names files that no longer spawn a provider: %s", strings.Join(stale, ", "))
	}
}

// probeCommandIdentifier is the type binRefPattern relies on (see above).
const probeCommandIdentifier = "cliProbeCommand"

// identifierInCommandemSource reports whether a non-test Go file under
// cmd/commandem declares the type name.
func identifierInCommandemSource(t *testing.T, root, name string) bool {
	t.Helper()
	declaration := regexp.MustCompile(`(?m)^type ` + regexp.QuoteMeta(name) + `\b`)
	found := false
	err := filepath.WalkDir(filepath.Join(root, "cmd", "commandem"), func(path string, entry fs.DirEntry, err error) error {
		if err != nil || found || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		if data, readErr := os.ReadFile(path); readErr == nil && declaration.Match(data) {
			found = true
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}
