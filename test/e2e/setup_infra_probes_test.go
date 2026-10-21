package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestSetupInfraProbesNoNetworkWithoutOptIn is the Mission m-29151c24 G9
// (t-86f08e16) hermetic proof that the vendor/infra probes (wrangler,
// Notion, Linear -- gh was already shipped) never run unless explicitly
// selected: a bare `setup --json` (no --only) runs only the agent
// projection, so it must launch neither gh nor wrangler and make no HTTP
// request to Notion or Linear, even with both tokens configured in the
// environment. The outbound-HTTP tripwire (an unroutable proxy) proves the
// "no network call" half; fake gh/wrangler binaries that fail loudly if
// ever invoked prove the "no process spawn" half.
func TestSetupInfraProbesNoNetworkWithoutOptIn(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fake free-status executables; Windows native probes not qualified")
	}
	c := newCLI(t)
	supportDir := filepath.Join(c.home, "commandem")
	binDir := filepath.Join(c.home, "fake-bin")
	delivery := filepath.Join(c.home, "delivery")
	for _, dir := range []string{binDir, supportDir} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	// Any invocation of gh or wrangler records itself then fails loudly
	// (exit 99) -- a bare `setup --json` must never reach either.
	trap := "#!/bin/sh\nprintf 'INVOKED %s %s\\n' \"$0\" \"$*\" >> \"$SETUP_INFRA_DELIVERY\"\nexit 99\n"
	for _, name := range []string{"gh", "wrangler"} {
		if err := os.WriteFile(filepath.Join(binDir, name), []byte(trap), 0700); err != nil {
			t.Fatal(err)
		}
	}
	out, stderr, code := c.runEnv([]string{
		"COMMANDEM_HOME=" + supportDir,
		"PATH=" + binDir + ":/usr/bin:/bin",
		"SETUP_INFRA_DELIVERY=" + delivery,
		// Both vendor credentials ARE configured, so an opt-in run would
		// reach the network -- proving the gate is "selector explicit",
		// not merely "credential absent".
		"COMMANDEM_NOTION_TOKEN=secret_SYNTHETIC_NOTION_CANARY",
		"COMMANDEM_LINEAR_API_KEY=lin_api_SYNTHETIC_LINEAR_CANARY",
		"COMMANDEM_NO_ROADMAP_AUTOSYNC=1",
		// Outbound-HTTP tripwire: an unroutable proxy makes any real
		// network attempt fail fast instead of reaching the real Notion
		// or Linear APIs.
		"HTTPS_PROXY=http://127.0.0.1:1", "https_proxy=http://127.0.0.1:1",
		"HTTP_PROXY=http://127.0.0.1:1", "http_proxy=http://127.0.0.1:1",
	}, "setup", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("bare setup --json failed code=%d stderr=%s out=%s", code, stderr, out)
	}
	var report struct {
		InventoryScope string `json:"inventory_scope"`
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatal(err)
	}
	if report.InventoryScope != "agents" {
		t.Fatalf("bare setup --json scope=%q, want agents only", report.InventoryScope)
	}
	if _, err := os.Stat(delivery); !os.IsNotExist(err) {
		raw, _ := os.ReadFile(delivery)
		t.Fatalf("bare setup --json launched a vendor probe: %s", raw)
	}
	if strings.Contains(out+stderr, "SYNTHETIC_NOTION_CANARY") || strings.Contains(out+stderr, "SYNTHETIC_LINEAR_CANARY") {
		t.Fatal("configured vendor credential leaked")
	}
}

// TestSetupInfraProbesOptInExactCommand drives the real compiled binary
// end to end for each newly-added opt-in selector, proving the full CLI
// wiring (cobra flag -> cmdSetup -> the collector -> the probe) reaches
// exactly the documented free command/endpoint and nothing else, and that
// an unconfigured vendor is reported without any network attempt even
// under the opt-in selector.
func TestSetupInfraProbesOptInExactCommand(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fake free-status executable; Windows native probe not qualified")
	}
	c := newCLI(t)
	supportDir := filepath.Join(c.home, "commandem")
	binDir := filepath.Join(c.home, "fake-bin")
	delivery := filepath.Join(c.home, "delivery")
	for _, dir := range []string{binDir, supportDir} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	wrangler := `#!/bin/sh
printf '%s\n' "$@" >> "$SETUP_INFRA_DELIVERY"
printf '{"loggedIn":true}'
`
	if err := os.WriteFile(filepath.Join(binDir, "wrangler"), []byte(wrangler), 0700); err != nil {
		t.Fatal(err)
	}
	out, stderr, code := c.runEnv([]string{
		"COMMANDEM_HOME=" + supportDir,
		"PATH=" + binDir + ":/usr/bin:/bin",
		"SETUP_INFRA_DELIVERY=" + delivery,
		"COMMANDEM_NO_ROADMAP_AUTOSYNC=1",
	}, "setup", "--json", "--check", "--only", "wrangler")
	if code != 0 || stderr != "" {
		t.Fatalf("wrangler opt-in failed code=%d stderr=%s out=%s", code, stderr, out)
	}
	var report struct {
		InventoryScope string `json:"inventory_scope"`
		Items          []struct {
			ID, State, Reason string
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatal(err)
	}
	if report.InventoryScope != "infra.wrangler" || len(report.Items) != 1 || report.Items[0].State != "ok" || report.Items[0].Reason != "wrangler_whoami_logged_in" {
		t.Fatalf("report=%+v", report)
	}
	raw, err := os.ReadFile(delivery)
	if err != nil || string(raw) != "whoami\n--json\n" {
		t.Fatal("instrument invalid: exact argv not delivered")
	}

	// Notion/Linear with no credential configured, under the same
	// outbound-HTTP tripwire: the explicit --only selector alone must not
	// be enough to reach the network without a configured token/key.
	out, stderr, code = c.runEnv([]string{
		"COMMANDEM_HOME=" + supportDir,
		"PATH=" + binDir + ":/usr/bin:/bin",
		"COMMANDEM_NO_ROADMAP_AUTOSYNC=1",
		"HTTPS_PROXY=http://127.0.0.1:1", "https_proxy=http://127.0.0.1:1",
		"HTTP_PROXY=http://127.0.0.1:1", "http_proxy=http://127.0.0.1:1",
	}, "setup", "--json", "--check", "--only", "notion")
	if code != 1 || stderr != "" {
		t.Fatalf("notion opt-in (unconfigured) failed code=%d stderr=%s out=%s", code, stderr, out)
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatal(err)
	}
	if report.InventoryScope != "infra.notion" || report.Items[0].State != "not_configured" || report.Items[0].Reason != "notion_token_not_configured" {
		t.Fatalf("report=%+v", report)
	}

	out, stderr, code = c.runEnv([]string{
		"COMMANDEM_HOME=" + supportDir,
		"PATH=" + binDir + ":/usr/bin:/bin",
		"COMMANDEM_NO_ROADMAP_AUTOSYNC=1",
		"HTTPS_PROXY=http://127.0.0.1:1", "https_proxy=http://127.0.0.1:1",
		"HTTP_PROXY=http://127.0.0.1:1", "http_proxy=http://127.0.0.1:1",
	}, "setup", "--json", "--check", "--only", "linear")
	if code != 1 || stderr != "" {
		t.Fatalf("linear opt-in (unconfigured) failed code=%d stderr=%s out=%s", code, stderr, out)
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatal(err)
	}
	if report.InventoryScope != "infra.linear" || report.Items[0].State != "not_configured" || report.Items[0].Reason != "linear_api_key_not_configured" {
		t.Fatalf("report=%+v", report)
	}
}
