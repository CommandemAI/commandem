package agentaccount

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Secrets in the fixtures. None of these may ever appear in a fingerprint or
// owner step; the account id itself must not either (only its hash does).
const (
	fxAccessToken  = "ACCESS-TOKEN-SECRET-VALUE"
	fxRefreshToken = "REFRESH-TOKEN-SECRET-VALUE"
)

func fxJWT(claims map[string]any) string {
	enc := func(v any) string {
		b, _ := json.Marshal(v)
		return base64.RawURLEncoding.EncodeToString(b)
	}
	return enc(map[string]any{"alg": "none"}) + "." + enc(claims) + ".sig"
}

// writeCodexAuth writes an auth.json the way the Codex CLI does. With viaJWT the
// account id is only inside the id_token claims, not in tokens.account_id.
func writeCodexAuth(t *testing.T, home, accountID string, viaJWT bool) {
	t.Helper()
	tokens := map[string]any{"access_token": fxAccessToken, "refresh_token": fxRefreshToken}
	if viaJWT {
		tokens["id_token"] = fxJWT(map[string]any{
			"email":                       "someone@example.invalid",
			"https://api.openai.com/auth": map[string]any{"chatgpt_account_id": accountID},
		})
	} else {
		tokens["id_token"] = fxJWT(map[string]any{"email": "someone@example.invalid"})
		tokens["account_id"] = accountID
	}
	raw, _ := json.Marshal(map[string]any{"OPENAI_API_KEY": nil, "tokens": tokens, "last_refresh": "2026-11-16T00:00:00Z"})
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "auth.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

// fixtureHomes builds an isolated environment: temp COMMANDEM_HOME and HOME, a
// default Codex home, and two named profiles. Nothing touches the real ~/.codex.
func fixtureHomes(t *testing.T) (def, a, b string) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("COMMANDEM_HOME", filepath.Join(root, "support"))
	t.Setenv("HOME", filepath.Join(root, "home"))
	def = filepath.Join(root, "default-codex")
	t.Setenv("CODEX_HOME", def)
	pa, err := Add("codex", "reg")
	if err != nil {
		t.Fatal(err)
	}
	pb, err := Add("codex", "other")
	if err != nil {
		t.Fatal(err)
	}
	return def, pa.Home, pb.Home
}

func TestFingerprintMatchesForTheSameAccountAndDiffersForAnother(t *testing.T) {
	def, a, b := fixtureHomes(t)
	writeCodexAuth(t, def, "acct-shared-0001", false)
	writeCodexAuth(t, a, "acct-shared-0001", false)
	writeCodexAuth(t, b, "acct-different-0002", false)
	fd, okd := Fingerprint("codex", def)
	fa, oka := Fingerprint("codex", a)
	fb, okb := Fingerprint("codex", b)
	if !okd || !oka || !okb {
		t.Fatalf("fingerprints unavailable: %v %v %v", okd, oka, okb)
	}
	if fd != fa {
		t.Fatalf("same account id must give the same fingerprint: %q vs %q", fd, fa)
	}
	if fd == fb {
		t.Fatalf("different account ids must differ: %q", fd)
	}
	for _, f := range []string{fd, fa, fb} {
		for _, secret := range []string{"acct-shared-0001", "acct-different-0002", fxAccessToken, fxRefreshToken, "someone@example.invalid"} {
			if strings.Contains(f, secret) {
				t.Fatalf("fingerprint %q leaks %q", f, secret)
			}
		}
		if len(f) < 8 {
			t.Fatalf("fingerprint too short to compare: %q", f)
		}
	}
}

func TestFingerprintReadsTheIdTokenClaimWhenAccountIdFieldIsAbsent(t *testing.T) {
	def, a, _ := fixtureHomes(t)
	writeCodexAuth(t, def, "acct-claim-0003", true)
	writeCodexAuth(t, a, "acct-claim-0003", false)
	fd, okd := Fingerprint("codex", def)
	fa, oka := Fingerprint("codex", a)
	if !okd || !oka || fd != fa {
		t.Fatalf("claim and field forms of one account must agree: %q/%v %q/%v", fd, okd, fa, oka)
	}
}

func TestFingerprintIsUnknownWhenThereIsNoUsableIdentifier(t *testing.T) {
	def, a, _ := fixtureHomes(t)
	if _, ok := Fingerprint("codex", def); ok {
		t.Fatal("no auth.json must be unknown, not a fingerprint")
	}
	if err := os.MkdirAll(a, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(a, "auth.json"), []byte(`{"tokens":{"access_token":"x"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := Fingerprint("codex", a); ok {
		t.Fatal("tokens without an account identifier must be unknown")
	}
	if err := os.WriteFile(filepath.Join(a, "auth.json"), []byte(`not json`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := Fingerprint("codex", a); ok {
		t.Fatal("a corrupt file must be unknown")
	}
	if _, ok := Fingerprint("gemini", a); ok {
		t.Fatal("providers without a non-secret identifier here must be unknown")
	}
}

func TestSameAccountGroupsFlagsOnlyTheDuplicatePair(t *testing.T) {
	def, a, b := fixtureHomes(t)
	writeCodexAuth(t, def, "acct-shared-0001", false)
	writeCodexAuth(t, a, "acct-shared-0001", false) // same as default
	writeCodexAuth(t, b, "acct-different-0002", false)
	groups, err := SameAccountGroups("codex")
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 1 {
		t.Fatalf("want exactly one duplicate group, got %+v", groups)
	}
	g := groups[0]
	if g.Provider != "codex" || len(g.Accounts) != 2 || g.Accounts[0] != "default" || g.Accounts[1] != "reg" {
		t.Fatalf("wrong group members: %+v", g)
	}
	if g.Fingerprint == "" || g.OwnerStep == "" {
		t.Fatalf("group must carry a fingerprint and the owner step: %+v", g)
	}
	if !strings.Contains(g.OwnerStep, "--sign-in") || strings.Contains(g.OwnerStep, fxAccessToken) {
		t.Fatalf("owner step must name the sign-in command and no secret: %q", g.OwnerStep)
	}
	for _, s := range []string{g.Fingerprint, g.OwnerStep, strings.Join(g.Accounts, ",")} {
		if strings.Contains(s, "acct-shared-0001") {
			t.Fatalf("group leaks the account id: %q", s)
		}
	}
}

func TestSameAccountGroupsIsEmptyWhenAllDiffer(t *testing.T) {
	def, a, b := fixtureHomes(t)
	writeCodexAuth(t, def, "acct-one", false)
	writeCodexAuth(t, a, "acct-two", false)
	writeCodexAuth(t, b, "acct-three", false)
	if groups, err := SameAccountGroups("codex"); err != nil || len(groups) != 0 {
		t.Fatalf("distinct accounts must not be flagged: %+v %v", groups, err)
	}
}

func TestSameAccountGroupsNeverGroupsUnknownProfiles(t *testing.T) {
	def, a, _ := fixtureHomes(t)
	writeCodexAuth(t, def, "acct-one", false)
	_ = a // reg and other have no auth.json: unknown, never "same"
	if groups, err := SameAccountGroups("codex"); err != nil || len(groups) != 0 {
		t.Fatalf("unknown must never be grouped: %+v %v", groups, err)
	}
}

// writeClaudeConfig writes a .claude.json the way Claude Code does: a large
// config file whose oauthAccount block holds a non-secret account uuid.
func writeClaudeConfig(t *testing.T, path, accountUUID string) {
	t.Helper()
	body := map[string]any{
		"numStartups": 7,
		"projects":    map[string]any{"/some/project": map[string]any{"allowedTools": []string{}}},
		"oauthAccount": map[string]any{
			"accountUuid": accountUUID, "emailAddress": "someone@example.invalid", "organizationUuid": "org-uuid-fixture",
		},
	}
	raw, _ := json.Marshal(body)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func claudeFixture(t *testing.T) (def, a, b string) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("COMMANDEM_HOME", filepath.Join(root, "support"))
	t.Setenv("HOME", filepath.Join(root, "home"))
	def = filepath.Join(root, "default-claude")
	t.Setenv("CLAUDE_CONFIG_DIR", def)
	pa, err := Add("claude", "work")
	if err != nil {
		t.Fatal(err)
	}
	pb, err := Add("claude", "personal")
	if err != nil {
		t.Fatal(err)
	}
	return def, pa.Home, pb.Home
}

func TestClaudeFingerprintMatchesForTheSameAccountAndDiffersForAnother(t *testing.T) {
	def, a, b := claudeFixture(t)
	writeClaudeConfig(t, filepath.Join(def, ".claude.json"), "uuid-shared-0001")
	writeClaudeConfig(t, filepath.Join(a, ".claude.json"), "uuid-shared-0001")
	writeClaudeConfig(t, filepath.Join(b, ".claude.json"), "uuid-different-0002")
	fd, okd := Fingerprint("claude", def)
	fa, oka := Fingerprint("claude", a)
	fb, okb := Fingerprint("claude", b)
	if !okd || !oka || !okb || fd != fa || fd == fb {
		t.Fatalf("claude fingerprints wrong: %q/%v %q/%v %q/%v", fd, okd, fa, oka, fb, okb)
	}
	for _, secret := range []string{"uuid-shared-0001", "someone@example.invalid", "org-uuid-fixture"} {
		if strings.Contains(fd, secret) || strings.Contains(fb, secret) {
			t.Fatalf("fingerprint leaks %q", secret)
		}
	}
	// A different provider's hash of the same string must not collide.
	writeCodexAuth(t, filepath.Join(filepath.Dir(def), "codex-x"), "uuid-shared-0001", false)
	if fc, ok := Fingerprint("codex", filepath.Join(filepath.Dir(def), "codex-x")); ok && fc == fd {
		t.Fatal("fingerprints must be scoped by provider")
	}
}

func TestClaudeDefaultHomeFallsBackToTheConfigFileBesideDotClaude(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	home := filepath.Join(root, ".claude")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	writeClaudeConfig(t, filepath.Join(root, ".claude.json"), "uuid-default-0004")
	f1, ok := Fingerprint("claude", home)
	if !ok {
		t.Fatal("the default home's ~/.claude.json must be read")
	}
	other := filepath.Join(t.TempDir(), "named")
	writeClaudeConfig(t, filepath.Join(other, ".claude.json"), "uuid-default-0004")
	if f2, ok := Fingerprint("claude", other); !ok || f2 != f1 {
		t.Fatalf("same uuid in the two file locations must agree: %q %q", f1, f2)
	}
}

func TestClaudeUnknownWhenThereIsNoAccountUuid(t *testing.T) {
	_, a, _ := claudeFixture(t)
	if _, ok := Fingerprint("claude", a); ok {
		t.Fatal("no config file must be unknown")
	}
	if err := os.WriteFile(filepath.Join(a, ".claude.json"), []byte(`{"oauthAccount":{"emailAddress":"x@example.invalid"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := Fingerprint("claude", a); ok {
		t.Fatal("an oauthAccount without accountUuid must be unknown")
	}
	if err := os.WriteFile(filepath.Join(a, ".claude.json"), []byte(`{broken`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := Fingerprint("claude", a); ok {
		t.Fatal("a corrupt file must be unknown")
	}
}

func TestSameAccountGroupsFlagsClaudeDuplicatesToo(t *testing.T) {
	def, a, b := claudeFixture(t)
	writeClaudeConfig(t, filepath.Join(def, ".claude.json"), "uuid-dup-0005")
	writeClaudeConfig(t, filepath.Join(b, ".claude.json"), "uuid-dup-0005")
	writeClaudeConfig(t, filepath.Join(a, ".claude.json"), "uuid-other-0006")
	groups, err := SameAccountGroups("claude")
	if err != nil || len(groups) != 1 || groups[0].Provider != "claude" || len(groups[0].Accounts) != 2 {
		t.Fatalf("want one claude duplicate group: %+v %v", groups, err)
	}
	if !strings.Contains(groups[0].OwnerStep, "--agent claude") {
		t.Fatalf("owner step must name the provider: %q", groups[0].OwnerStep)
	}
}

func TestClaudeSameUserDifferentOrgDoesNotGroupAndKindFromSignIn(t *testing.T) {
	write := func(org, billing string) string {
		dir := t.TempDir()
		b := `{"oauthAccount":{"accountUuid":"acct-1","organizationUuid":"` + org + `","billingType":"` + billing + `"}}`
		if err := os.WriteFile(filepath.Join(dir, ".claude.json"), []byte(b), 0o600); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	sub, pay := write("org-sub", "stripe_subscription"), write("org-pay", "prepaid")
	a, _ := Fingerprint("claude", sub)
	b, _ := Fingerprint("claude", pay)
	if a == "" || a == b {
		t.Fatalf("same account in two organizations must not share a fingerprint: %q %q", a, b)
	}
	if got := ClaudeHomeBillingKind(sub); got != BillingSubscription {
		t.Errorf("subscription home kind = %q", got)
	}
	if got := ClaudeHomeBillingKind(pay); got != BillingAPICredits {
		t.Errorf("prepaid home kind = %q", got)
	}
	if got := ClaudeHomeBillingKind(t.TempDir()); got != BillingUnknown {
		t.Errorf("no sign-in kind = %q", got)
	}
}

// Inside a lane on a managed account, CODEX_HOME/CLAUDE_CONFIG_DIR points the
// default profile at that account's own home: one directory under two names,
// not a duplicate login. It must not group (2026-12-06: default borrowed the
// managed account's usage capture). Control: a real duplicate still groups.
func TestSameAccountGroupsIgnoresDefaultAliasingAManagedHome(t *testing.T) {
	_, a, b := fixtureHomes(t)
	writeCodexAuth(t, a, "acct-shared-0001", false)
	writeCodexAuth(t, b, "acct-different-0002", false)
	t.Setenv("CODEX_HOME", a) // default now resolves to reg's managed home
	groups, err := SameAccountGroups("codex")
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 0 {
		t.Fatalf("default aliasing reg's home is not a duplicate login: %+v", groups)
	}
	writeCodexAuth(t, b, "acct-shared-0001", false) // other really is reg's login
	if groups, _ = SameAccountGroups("codex"); len(groups) != 1 || strings.Join(groups[0].Accounts, ",") != "other,reg" && strings.Join(groups[0].Accounts, ",") != "reg,other" {
		t.Fatalf("control: a real duplicate must still group: %+v", groups)
	}
}

// writeAntigravityAccount writes the non-secret account record the Gemini-family
// CLIs keep beside their home (.gemini/google_accounts.json). Tokens live in a
// keychain Commandem never reads, so this is the only identifier available.
func writeAntigravityAccount(t *testing.T, home, email string) {
	t.Helper()
	dir := filepath.Join(home, ".gemini")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(map[string]any{"active": email, "old": []string{}})
	if err := os.WriteFile(filepath.Join(dir, "google_accounts.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestFingerprintAntigravityGroupsSameSignIn(t *testing.T) {
	a, b, c := t.TempDir(), t.TempDir(), t.TempDir()
	writeAntigravityAccount(t, a, "Owner@Example.invalid")
	writeAntigravityAccount(t, b, "owner@example.invalid")
	writeAntigravityAccount(t, c, "other@example.invalid")
	fa, okA := Fingerprint("antigravity", a)
	fb, okB := Fingerprint("antigravity", b)
	fc, okC := Fingerprint("antigravity", c)
	if !okA || !okB || !okC {
		t.Fatalf("antigravity fingerprint unavailable: %v %v %v", okA, okB, okC)
	}
	if fa != fb || fa == fc {
		t.Fatalf("same sign-in must match and a different one must not: %s %s %s", fa, fb, fc)
	}
	if strings.Contains(fa, "example") {
		t.Fatalf("fingerprint leaks the identifier: %s", fa)
	}
	if _, ok := Fingerprint("antigravity", t.TempDir()); ok {
		t.Fatal("a home with no account record must be unknown, never grouped")
	}
}
