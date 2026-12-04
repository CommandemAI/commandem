package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agents"
)

// TestUsageAccountClaude pins the per-identity subscription meter. Claude
// writes one statusline cache PER PROFILE, so a work account and the default
// account do not share a rate-limit window; `usage --account` previously
// refused for claude outright, which left "whose quota paid for this" an
// unanswerable question for the provider most runs use.
func TestUsageAccountClaude(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	t.Setenv("HOME", home)
	if _, err := agentaccount.Add("claude", "work"); err != nil {
		t.Fatal(err)
	}

	writeCache := func(account string, pct int) {
		path := agents.ClaudeRealUsagePath(account)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		limits, _ := json.Marshal(map[string]any{
			"five_hour": map[string]any{"used_percentage": pct},
		})
		b, _ := json.Marshal(claudeUsageCache{
			SchemaVersion: claudeUsageCacheVersion,
			CapturedAt:    "2026-09-23T00:00:00Z",
			Model:         "claude-opus-5",
			RateLimits:    limits,
		})
		if err := os.WriteFile(path, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeCache(agentaccount.DefaultName, 10)
	writeCache("work", 90)

	// An unknown Profile is refused before any report is built.
	if code, out := execVerb(t, "usage", "--account", "nope", "--json"); code != 2 {
		t.Fatalf("unknown account = exit %d, want 2: %s", code, out)
	}

	read := func(args ...string) usageReport {
		t.Helper()
		code, out := execVerb(t, args...)
		if code != 0 {
			t.Fatalf("%v = exit %d: %s", args, code, out)
		}
		i := strings.Index(out, "{")
		if i < 0 {
			t.Fatalf("%v produced no JSON: %s", args, out)
		}
		var rep usageReport
		if err := json.Unmarshal([]byte(out[i:]), &rep); err != nil {
			t.Fatalf("%v: %v (%s)", args, err, out[i:])
		}
		return rep
	}

	def := read("usage", "--json")
	if def.Account != "" || def.Real == nil || def.Real.FiveHour == nil || def.Real.FiveHour.UsedPercentage != 10 {
		t.Fatalf("default report = account %q, real %+v", def.Account, def.Real)
	}

	work := read("usage", "--account", "work", "--json")
	if work.Account != "work" {
		t.Fatalf("account = %q, want work", work.Account)
	}
	if work.Real == nil || work.Real.FiveHour == nil || work.Real.FiveHour.UsedPercentage != 90 {
		t.Fatalf("work report read the wrong profile's cache: %+v", work.Real)
	}
}

func TestUsageRefreshRunsInsideSelectedClaudeProfile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	t.Setenv("HOME", home)
	profile, err := agentaccount.Add("claude", "work")
	if err != nil {
		t.Fatal(err)
	}
	captured := filepath.Join(t.TempDir(), "claude-config-dir")
	fake := filepath.Join(t.TempDir(), "claude")
	script := "#!/bin/sh\n" +
		"printf '%s' \"${CLAUDE_CONFIG_DIR:-}\" > \"${COMMANDEM_TEST_USAGE_ENV}\"\n" +
		"printf '%s\\n' '{\"type\":\"rate_limit_event\",\"rate_limit_info\":{\"status\":\"allowed_warning\",\"resetsAt\":4102444800,\"rateLimitType\":\"seven_day\",\"unifiedWindows\":{\"five_hour\":{\"utilization\":0.91,\"resetsAt\":4102444800}}}}'\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", fake)
	t.Setenv("COMMANDEM_TEST_USAGE_ENV", captured)
	t.Setenv("CLAUDE_CONFIG_DIR", profile.Home)

	// Omit --account: the inherited managed home must resolve back to "work"
	// instead of spending that Profile and writing its evidence as default.
	code, output := execVerb(t, "usage", "--refresh", "--json")
	if code != 0 {
		t.Fatalf("named refresh = exit %d: %s", code, output)
	}
	gotHome, err := os.ReadFile(captured)
	if err != nil {
		t.Fatal(err)
	}
	if string(gotHome) != profile.RuntimeHome("claude") {
		t.Fatalf("probe CLAUDE_CONFIG_DIR = %q, want %q", gotHome, profile.RuntimeHome("claude"))
	}
	if _, err := os.Stat(agents.ClaudeRealUsagePath("work")); err != nil {
		t.Fatalf("named refresh wrote no named cache: %v", err)
	}
	if _, err := os.Stat(agents.ClaudeRealUsagePath(agentaccount.DefaultName)); !os.IsNotExist(err) {
		t.Fatalf("named refresh contaminated default cache: %v", err)
	}
	if !strings.Contains(output, `"account": "work"`) {
		t.Fatalf("inherited named refresh was not attributed to work: %s", output)
	}

	// Explicit "default" still preserves CLAUDE_CONFIG_DIR. It therefore has
	// to resolve to the registered Profile behind that inherited home instead
	// of relabeling the same credentials as the provider default.
	code, output = execVerb(t, "usage", "--account", "default", "--json")
	if code != 0 || !strings.Contains(output, `"account": "work"`) {
		t.Fatalf("explicit default did not follow inherited work Profile = exit %d: %s", code, output)
	}
}

func TestUsageRefreshRefusesUnmanagedInheritedClaudeHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, "unregistered-claude"))
	marker := filepath.Join(t.TempDir(), "spawned")
	fake := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\ntouch \"$COMMANDEM_TEST_USAGE_MARKER\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", fake)
	t.Setenv("COMMANDEM_TEST_USAGE_MARKER", marker)

	code, output := execVerb(t, "usage", "--refresh", "--json")
	if code != 2 || !strings.Contains(output, "unregistered Claude home") {
		t.Fatalf("unmanaged refresh = exit %d: %s", code, output)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("unmanaged refresh spawned a provider: %v", err)
	}
	code, output = execVerb(t, "usage", "--account", "default", "--refresh", "--json")
	if code != 2 || !strings.Contains(output, "unregistered Claude home") {
		t.Fatalf("explicit-default unmanaged refresh = exit %d: %s", code, output)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("explicit-default unmanaged refresh spawned a provider: %v", err)
	}

	code, output = execVerb(t, "usage", "--json")
	if code != 0 || !strings.Contains(output, `"account_state": "unmanaged_environment"`) {
		t.Fatalf("unmanaged read lacks explicit state = exit %d: %s", code, output)
	}
	code, output = execVerb(t, "usage")
	if code != 0 || !strings.Contains(output, "CLAUDE_CONFIG_DIR is not a registered Profile") {
		t.Fatalf("unmanaged text read lacks actionable state = exit %d: %s", code, output)
	}
}

func TestUsageProbeShellQuote(t *testing.T) {
	got := usageProbeShellQuote("/tmp/Command'em/bin")
	want := `'` + `/tmp/Command'"'"'em/bin` + `'`
	if got != want {
		t.Fatalf("usageProbeShellQuote() = %q, want %q", got, want)
	}
}

func TestNamedClaudePTYFallbackInjectsStatuslineAndPollsNamedCache(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("usage PTY fallback currently invokes the macOS/BSD script interface")
	}
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	t.Setenv("HOME", home)
	profile, err := agentaccount.Add("claude", "work")
	if err != nil {
		t.Fatal(err)
	}
	markers := t.TempDir()
	envCapture := filepath.Join(markers, "env")
	settingsCapture := filepath.Join(markers, "settings")
	ready := filepath.Join(markers, "ready")
	fake := filepath.Join(t.TempDir(), "claude")
	script := `#!/bin/sh
printf '%s' "${CLAUDE_CONFIG_DIR:-}" > "${COMMANDEM_TEST_USAGE_ENV}"
settings=''
previous=''
for argument in "$@"; do
  if [ "$previous" = '--settings' ]; then settings="$argument"; fi
  previous="$argument"
done
if [ -n "$settings" ]; then cat "$settings" > "${COMMANDEM_TEST_USAGE_SETTINGS}"; fi
touch "${COMMANDEM_TEST_USAGE_READY}"
sleep 30
`
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", fake)
	t.Setenv("COMMANDEM_TEST_USAGE_ENV", envCapture)
	t.Setenv("COMMANDEM_TEST_USAGE_SETTINGS", settingsCapture)
	t.Setenv("COMMANDEM_TEST_USAGE_READY", ready)

	oldTrust, oldPrompt, oldPoll := usageProbeTrustDelay, usageProbePromptDelay, usageProbePollEvery
	usageProbeTrustDelay, usageProbePromptDelay, usageProbePollEvery = 0, 0, 10*time.Millisecond
	t.Cleanup(func() {
		usageProbeTrustDelay, usageProbePromptDelay, usageProbePollEvery = oldTrust, oldPrompt, oldPoll
	})

	cacheResult := make(chan error, 1)
	go func() {
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if _, statErr := os.Stat(ready); statErr == nil {
				in := statusLineInput{RateLimits: json.RawMessage(`{"five_hour":{"used_percentage":42}}`)}
				cacheResult <- writeClaudeUsageCacheForAccount(in, "work")
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		cacheResult <- fmt.Errorf("PTY fake did not start")
	}()

	got, err := refreshClaudeUsageForAccount(3*time.Second, "work", profile.RuntimeHome("claude"))
	if err != nil {
		t.Fatal(err)
	}
	if err := <-cacheResult; err != nil {
		t.Fatal(err)
	}
	if got.FiveHour == nil || got.FiveHour.UsedPercentage != 42 {
		t.Fatalf("PTY fallback cache = %+v", got)
	}
	if selected, err := os.ReadFile(envCapture); err != nil || string(selected) != profile.Home {
		t.Fatalf("PTY CLAUDE_CONFIG_DIR = %q, %v; want %q", selected, err, profile.Home)
	}
	settings, err := os.ReadFile(settingsCapture)
	if err != nil || !strings.Contains(string(settings), `"statusLine"`) ||
		!strings.Contains(string(settings), ` statusline`) {
		t.Fatalf("injected settings missing statusLine: %v %s", err, settings)
	}
	if _, err := os.Stat(agents.ClaudeRealUsagePath(agentaccount.DefaultName)); !os.IsNotExist(err) {
		t.Fatalf("named PTY fallback contaminated default cache: %v", err)
	}
}

// TestClaudeQuotaIsOneRecordPerLogin pins the 2026-11-30 owner decision "one
// number per login". Two profiles signed in as one account share one quota, so
// a capture written through either must be readable through both, and the
// freshest record wins. Before: the default profile kept a 2026-11-27 100%
// record while the Admiral's turns wrote to the named profile's cache.
func TestClaudeQuotaIsOneRecordPerLogin(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	work, err := agentaccount.Add("claude", "work")
	if err != nil {
		t.Fatal(err)
	}
	other, err := agentaccount.Add("claude", "other")
	if err != nil {
		t.Fatal(err)
	}
	signIn := func(path, uuid string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(map[string]any{"oauthAccount": map[string]any{"accountUuid": uuid}})
		if err := os.WriteFile(path, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	signIn(filepath.Join(home, ".claude.json"), "uuid-one-login")
	signIn(filepath.Join(work.Home, ".claude.json"), "uuid-one-login")
	signIn(filepath.Join(other.Home, ".claude.json"), "uuid-another-login")
	write := func(account, at string, pct int) {
		t.Helper()
		path := agents.ClaudeRealUsagePath(account)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		limits, _ := json.Marshal(map[string]any{"seven_day": map[string]any{"used_percentage": pct}})
		b, _ := json.Marshal(claudeUsageCache{SchemaVersion: claudeUsageCacheVersion, CapturedAt: at,
			Profile: account, RateLimits: limits})
		if err := os.WriteFile(path, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(agentaccount.DefaultName, "2026-11-27T17:17:29Z", 100) // the stale record
	write("work", "2026-11-30T15:33:00Z", 11)                    // the live capture
	write("other", "2026-11-30T16:00:00Z", 55)                   // another login, newer

	for _, account := range []string{agentaccount.DefaultName, "work"} {
		got := loadClaudeRealUsageForAccount(account)
		if got == nil || got.SevenDay == nil || got.SevenDay.UsedPercentage != 11 || got.CapturedAt != "2026-11-30T15:33:00Z" {
			t.Fatalf("%s must read its login's freshest record (11%% at 2026-11-30T15:33:00Z), got %+v", account, got)
		}
	}
	if got := loadClaudeRealUsageForAccount("other"); got == nil || got.SevenDay.UsedPercentage != 55 {
		t.Fatalf("a different login keeps its own record, got %+v", got)
	}
}

// TestClaudeCreditLoginNeverBorrowsSubscriptionQuota pins the 2026-12-03
// owner report: the console profile (prepaid API credits) showed the default
// profile's 22% subscription window because both share an accountUuid and
// claudeLoginCachePath groups by that fingerprint. Credit kind comes from the
// sign-in itself (.claude.json oauthAccount.billingType "prepaid"), never from
// the profile name. A credit profile reads no subscription capture, and a
// subscription profile never borrows a credit profile's record either.
func TestClaudeCreditLoginNeverBorrowsSubscriptionQuota(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	sharing, err := agentaccount.Add("claude", "pay-shared")
	if err != nil {
		t.Fatal(err)
	}
	alone, err := agentaccount.Add("claude", "pay-alone")
	if err != nil {
		t.Fatal(err)
	}
	signIn := func(path, uuid, org, billing string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(map[string]any{"oauthAccount": map[string]any{"accountUuid": uuid, "organizationUuid": org, "billingType": billing}})
		if err := os.WriteFile(path, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	signIn(filepath.Join(home, ".claude.json"), "uuid-shared", "org-sub", "stripe_subscription")
	signIn(filepath.Join(sharing.Home, ".claude.json"), "uuid-shared", "org-pay", "prepaid")
	signIn(filepath.Join(alone.Home, ".claude.json"), "uuid-alone", "org-alone", "prepaid")
	write := func(account, at string, pct int) {
		t.Helper()
		path := agents.ClaudeRealUsagePath(account)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		limits, _ := json.Marshal(map[string]any{"seven_day": map[string]any{"used_percentage": pct}})
		b, _ := json.Marshal(claudeUsageCache{SchemaVersion: claudeUsageCacheVersion, CapturedAt: at,
			Profile: account, RateLimits: limits})
		if err := os.WriteFile(path, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(agentaccount.DefaultName, "2026-11-30T15:00:00Z", 22)
	write("pay-shared", "2026-11-30T16:00:00Z", 90) // newer, but a credit login
	write("pay-alone", "2026-11-30T16:00:00Z", 40)  // stale subscription-shaped leftover

	for _, account := range []string{"pay-shared", "pay-alone"} {
		if got := loadClaudeRealUsageForAccount(account); got != nil {
			t.Fatalf("%s is a credit login and must show no subscription window, got %+v", account, got)
		}
	}
	got := loadClaudeRealUsageForAccount(agentaccount.DefaultName)
	if got == nil || got.SevenDay == nil || got.SevenDay.UsedPercentage != 22 {
		t.Fatalf("default keeps its own 22%% and must not borrow a credit login's record, got %+v", got)
	}
}
