package e2e

// Focused real-binary lifecycle acceptance. TestMain's existing harness builds
// the CLI once. These fixtures never execute a study or a provider command.
import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type experimentLifecycleE2ERow struct {
	Name          string   `json:"name"`
	Project       string   `json:"project"`
	Ref           string   `json:"ref"`
	Status        string   `json:"status"`
	CapUSD        *float64 `json:"cap_usd"`
	SpendUSD      *float64 `json:"spend_usd"`
	Results       []string `json:"results"`
	UnknownFields []string `json:"unknown_fields"`
	Findings      []struct {
		Code string `json:"code"`
	} `json:"findings"`
}

func experimentLifecycleE2EEnv(t *testing.T, c *cli) ([]string, string) {
	t.Helper()
	support := filepath.Join(c.home, "lifecycle-support")
	for _, dir := range []string{support, filepath.Join(c.home, "claude-profile"), filepath.Join(c.home, "codex-profile"), filepath.Join(c.home, "gemini-profile")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	marker := filepath.Join(c.home, "lifecycle-provider-was-called")
	fake := filepath.Join(c.home, "lifecycle-fail-if-called-provider")
	quote := func(text string) string { return "'" + strings.ReplaceAll(text, "'", "'\\''") + "'" }
	script := "#!/bin/sh\numask 077\nprintf 'called\\n' >> " + quote(marker) + "\nexit 91\n"
	if err := os.WriteFile(fake, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return []string{
		"COMMANDEM_HOME=" + support,
		"COMMANDEM_SUPPORT_DIR=" + support,
		"CFFIXED_USER_HOME=" + c.home,
		"COMMANDEM_CLAUDE_BIN=" + fake,
		"COMMANDEM_CODEX_BIN=" + fake,
		"COMMANDEM_GEMINI_BIN=" + fake,
		"CLAUDE_CONFIG_DIR=" + filepath.Join(c.home, "claude-profile"),
		"CODEX_HOME=" + filepath.Join(c.home, "codex-profile"),
		"GEMINI_CLI_HOME=" + filepath.Join(c.home, "gemini-profile"),
		"COMMANDEM_NO_DOTENV=1",
		"COMMANDEM_NO_ROADMAP_AUTOSYNC=1",
		"COMMANDEM_HOOK_DRYRUN=1",
	}, marker
}

func experimentLifecycleE2EWrite(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func experimentLifecycleE2ENoProvider(t *testing.T, marker string) {
	t.Helper()
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("metadata command invoked a provider or marker was unreadable: %v", err)
	}
}

func experimentLifecycleE2EFindings(row experimentLifecycleE2ERow) map[string]bool {
	codes := map[string]bool{}
	for _, finding := range row.Findings {
		codes[finding.Code] = true
	}
	return codes
}

func TestExperimentLifecycleListNamedLedgerKeepsLegacyAndUnknownZero(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	env, marker := experimentLifecycleE2EEnv(t, c)
	t.Cleanup(func() { experimentLifecycleE2ENoProvider(t, marker) })
	root := filepath.Join(c.home, "lifecycle-local")
	manifest := filepath.Join(root, "commandem.toml")
	experimentLifecycleE2EWrite(t, manifest, `name = "lifecycle-local"
[[experiment]]
name = "legacy-stat"
metric = "pass"
arms = ["a", "b"]
results = ["results.jsonl"]
billing_route = "local"
status = "draft"

[[experiment]]
name = "unknown-study"
lifecycle_only = true
status = "draft"
billing_route = "api_credits"

[[experiment]]
name = "zero-study"
lifecycle_only = true
status = "parked"
billing_route = "local"
cap_usd = 0
spend_usd = 0
spend_source = "reported"
spend_evidence = ["Synthetic zero fixture only."]
`)
	experimentLifecycleE2EWrite(t, filepath.Join(root, "results.jsonl"),
		"{\"run_id\":\"fixture-a\",\"unit\":\"u-a\",\"arm\":\"a\",\"model\":\"synthetic-model\",\"metric\":\"pass\",\"value\":1,\"status\":\"observed\",\"cost_usd\":0.125}\n"+
			"{\"run_id\":\"fixture-b\",\"unit\":\"u-b\",\"arm\":\"b\",\"model\":\"synthetic-model\",\"metric\":\"pass\",\"value\":0,\"status\":\"observed\",\"cost_usd\":0.25}\n")
	// Explicit list preserves the local Suite and only the local lifecycle
	// rows. Separately, default global list must retain both registered sources.
	remote := filepath.Join(c.home, "lifecycle-remote")
	experimentLifecycleE2EWrite(t, filepath.Join(remote, "commandem.toml"), `name = "lifecycle-remote"
[[experiment]]
name = "remote-study"
lifecycle_only = true
status = "draft"
billing_route = "local"
cap_usd = 3
`)
	for _, source := range []string{root, remote} {
		if out, stderr, code := c.runEnv(env, "add", source); code != 0 {
			t.Fatalf("register synthetic source: %d %s %s", code, out, stderr)
		}
	}
	stdout, stderr, code := c.runEnv(env, "experiment", "--list", "--manifest", manifest, "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("list: exit=%d stdout=%s stderr=%s", code, stdout, stderr)
	}
	var envelope struct {
		SchemaVersion int               `json:"schema_version"`
		GeneratedAt   string            `json:"generated_at"`
		Suites        []json.RawMessage `json:"suites"`
		Experiments   []json.RawMessage `json:"experiments"`
	}
	if err := json.Unmarshal([]byte(stdout), &envelope); err != nil {
		t.Fatalf("list is not clean object JSON: %v\n%s", err, stdout)
	}
	if envelope.SchemaVersion != 1 || envelope.GeneratedAt == "" || envelope.Suites == nil || len(envelope.Suites) != 1 || envelope.Experiments == nil || len(envelope.Experiments) != 3 {
		t.Fatalf("flat legacy index/named ledger shape changed: %s", stdout)
	}
	var suite map[string]json.RawMessage
	if err := json.Unmarshal(envelope.Suites[0], &suite); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"name", "metric", "arms", "drift", "claim", "cells", "cost_usd"} {
		if len(suite[key]) == 0 {
			t.Errorf("native-required legacy Suite key %s missing: %s", key, envelope.Suites[0])
		}
	}
	var native struct {
		Name    string            `json:"name"`
		Metric  string            `json:"metric"`
		Arms    []string          `json:"arms"`
		Claim   string            `json:"claim"`
		Cells   []json.RawMessage `json:"cells"`
		CostUSD float64           `json:"cost_usd"`
	}
	if err := json.Unmarshal(envelope.Suites[0], &native); err != nil {
		t.Fatal(err)
	}
	if native.Name != "legacy-stat" || native.Metric != "pass" || len(native.Arms) != 2 || native.Arms[0] != "a" || native.Arms[1] != "b" || native.Claim != "descriptive" || len(native.Cells) != 2 || native.CostUSD != 0.375 {
		t.Errorf("legacy Suite values changed or documentary entries became Suites: %+v", native)
	}
	rows := map[string]experimentLifecycleE2ERow{}
	rawRows := map[string]map[string]json.RawMessage{}
	for _, raw := range envelope.Experiments {
		var row experimentLifecycleE2ERow
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &row); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &fields); err != nil {
			t.Fatal(err)
		}
		if _, duplicate := rows[row.Ref]; duplicate {
			t.Fatalf("duplicate qualified identity: %s", row.Ref)
		}
		rows[row.Ref], rawRows[row.Ref] = row, fields
	}
	unknown, ok := rows["lifecycle-local::unknown-study"]
	if !ok || unknown.CapUSD != nil || unknown.SpendUSD != nil || string(rawRows[unknown.Ref]["cap_usd"]) != "null" || string(rawRows[unknown.Ref]["spend_usd"]) != "null" {
		t.Errorf("unknown monetary metadata became zero or lost nullable keys: %+v", unknown)
	}
	zero, ok := rows["lifecycle-local::zero-study"]
	if !ok || zero.CapUSD == nil || *zero.CapUSD != 0 || zero.SpendUSD == nil || *zero.SpendUSD != 0 {
		t.Errorf("explicit zero became unknown: %+v", zero)
	}
	if remoteRow, ok := rows["lifecycle-remote::remote-study"]; ok {
		t.Errorf("explicit local manifest leaked a remote lifecycle row: %+v", remoteRow)
	}
	globalOut, globalErr, globalCode := ownerEyeE2ERun(c, env, "experiment", "--list", "--json")
	var global struct {
		Experiments []experimentLifecycleE2ERow `json:"experiments"`
	}
	if err := json.Unmarshal([]byte(globalOut), &global); globalCode != 0 || globalErr != "" || err != nil {
		t.Fatalf("default global list failed: exit=%d err=%v stdout=%s stderr=%s", globalCode, err, globalOut, globalErr)
	}
	globalRows := map[string]experimentLifecycleE2ERow{}
	for _, row := range global.Experiments {
		if _, duplicate := globalRows[row.Ref]; duplicate {
			t.Errorf("global list repeated a qualified identity: %s", row.Ref)
		}
		globalRows[row.Ref] = row
	}
	if len(global.Experiments) != 4 {
		t.Errorf("global list must retain all four registered fixture declarations: %s", globalOut)
	}
	for _, ref := range []string{"lifecycle-local::legacy-stat", "lifecycle-local::unknown-study", "lifecycle-local::zero-study", "lifecycle-remote::remote-study"} {
		if _, ok := globalRows[ref]; !ok {
			t.Errorf("global lifecycle source missing: %s", ref)
		}
	}
	if remoteRow, ok := globalRows["lifecycle-remote::remote-study"]; !ok || remoteRow.Project != "lifecycle-remote" || remoteRow.CapUSD == nil || *remoteRow.CapUSD != 3 {
		t.Errorf("registered cross-project lifecycle source missing from global list: %+v", remoteRow)
	}
	codes := experimentLifecycleE2EFindings(unknown)
	if !codes["paid_without_preregistration"] || !codes["paid_without_owner_approval"] {
		t.Errorf("nonblocking prerequisite findings missing: %+v", unknown.Findings)
	}
}

func TestExperimentLifecycleShowMetadataOnlyAndMalformedExplicitManifest(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	env, marker := experimentLifecycleE2EEnv(t, c)
	t.Cleanup(func() { experimentLifecycleE2ENoProvider(t, marker) })
	root := filepath.Join(c.home, "lifecycle-show")
	manifest := filepath.Join(root, "commandem.toml")
	missing := filepath.Join(root, "missing-statistical-input.jsonl")
	// This ordinary statistical declaration deliberately names a missing
	// result. --show must read its metadata; --name must reject ingestion.
	experimentLifecycleE2EWrite(t, manifest, `name = "lifecycle-show"
[[experiment]]
name = "metadata-only"
metric = "pass"
arms = ["a", "b"]
results = ["missing-statistical-input.jsonl"]
status = "done"
billing_route = "api_credits"
cap_usd = 12
`)
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatalf("missing-result opposite not delivered: %v", err)
	}
	for _, selector := range []string{"metadata-only", "lifecycle-show::metadata-only"} {
		t.Run(selector, func(t *testing.T) {
			stdout, stderr, code := c.runEnv(env, "experiment", "--show", selector, "--manifest", manifest, "--json")
			if code != 0 || stderr != "" {
				t.Fatalf("metadata show ingested/blocked missing results: exit=%d stdout=%s stderr=%s", code, stdout, stderr)
			}
			var envelope struct {
				SchemaVersion int                       `json:"schema_version"`
				Experiment    experimentLifecycleE2ERow `json:"experiment"`
			}
			if err := json.Unmarshal([]byte(stdout), &envelope); err != nil {
				t.Fatalf("show is not clean named object JSON: %v\n%s", err, stdout)
			}
			row := envelope.Experiment
			if envelope.SchemaVersion != 1 || row.Name != "metadata-only" || row.Ref != "lifecycle-show::metadata-only" || row.Status != "done" || len(row.Results) != 1 || row.Results[0] != "missing-statistical-input.jsonl" {
				t.Fatalf("metadata/identity did not reach named experiment object: %s", stdout)
			}
			codes := experimentLifecycleE2EFindings(row)
			if !codes["paid_without_preregistration"] || !codes["paid_without_owner_approval"] {
				t.Errorf("read was blocked or findings disappeared: %+v", row.Findings)
			}
		})
	}
	stdout, stderr, code := c.runEnv(env, "experiment", "--name", "metadata-only", "--manifest", manifest, "--json")
	if code == 0 || stdout != "" || !strings.Contains(stderr, "missing-statistical-input.jsonl") {
		t.Errorf("statistical-ingestion opposite did not reject the actual missing file: exit=%d stdout=%s stderr=%s", code, stdout, stderr)
	}
	malformed := filepath.Join(root, "malformed.toml")
	experimentLifecycleE2EWrite(t, malformed, "name = \"synthetic-broken\n[[experiment]]\n")
	for _, mode := range []string{"list", "show"} {
		t.Run("malformed_"+mode, func(t *testing.T) {
			args := []string{"experiment", "--" + mode}
			if mode == "show" {
				args = append(args, "metadata-only")
			}
			args = append(args, "--manifest", malformed, "--json")
			stdout, stderr, code := c.runEnv(env, args...)
			if code == 0 || stdout != "" || strings.TrimSpace(stderr) == "" {
				t.Errorf("explicit malformed manifest must fail with clean stdout: exit=%d stdout=%q stderr=%q", code, stdout, stderr)
			}
		})
	}
}
