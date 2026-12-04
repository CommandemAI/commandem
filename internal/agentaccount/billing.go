package agentaccount

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// Billing kinds: which meter a signed-in profile spends, as reported in the
// `billing_kind` field of `model --check-account` and `account status`.
// Mirrored by contract/vocab.json `account_billing_kinds` and the Swift
// AccountBillingKindVocab; asserted on both sides.
const (
	BillingSubscription = "subscription"
	BillingAPICredits   = "api_credits"
	BillingUnknown      = "unknown"
)

// BillingKinds is the closed set of billing_kind values.
var BillingKinds = []string{BillingSubscription, BillingAPICredits, BillingUnknown}

// ClaudeHomeBillingKind reads which meter a Claude profile home is signed in
// to, from the sign-in itself: oauthAccount.billingType in the home's
// .claude.json ("prepaid" is a Console API-credit organization,
// "stripe_subscription" a plan). It reads no token and starts no process.
// An unreadable file or any other value is BillingUnknown, which callers must
// treat as not a subscription.
func ClaudeHomeBillingKind(home string) string {
	if strings.TrimSpace(home) == "" {
		return BillingUnknown
	}
	candidates := []string{filepath.Join(home, ".claude.json")}
	if filepath.Base(home) == ".claude" {
		candidates = append(candidates, filepath.Join(filepath.Dir(home), ".claude.json"))
	}
	for _, path := range candidates {
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var file struct {
			OAuthAccount struct {
				BillingType string `json:"billingType"`
			} `json:"oauthAccount"`
		}
		if json.Unmarshal(raw, &file) != nil {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(file.OAuthAccount.BillingType)) {
		case "prepaid":
			return BillingAPICredits
		case "stripe_subscription":
			return BillingSubscription
		}
	}
	return BillingUnknown
}
