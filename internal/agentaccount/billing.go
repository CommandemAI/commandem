package agentaccount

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
