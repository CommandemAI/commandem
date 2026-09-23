package main

// Claude auth health, for the always-on node. An opaque `claude setup-token`
// OAuth token has NO readable expiry and silently dies ~1 year out -- on a node
// that runs unattended, that means agent runs start failing with nothing to tell
// you why. We can't read the true expiry from an opaque token, so we track the
// token's FIRST-SEEN date (keyed by a hash of the token, so renewing it resets
// the clock) and warn as it nears a threshold. Honest by construction: this is
// an AGE heuristic, not the real expiry -- but it turns a silent 1-year failure
// into a visible "renew soon" on the phone and at startup.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	privacydata "github.com/CommandemAI/commandem/internal/privacy"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// claudeAuthHealth is the phone- and startup-visible summary. It rides /api/health.
type claudeAuthHealth struct {
	Configured bool   `json:"configured"`
	Kind       string `json:"kind"`           // "oauth" | "api_key" | "none"
	AgeDays    int    `json:"age_days"`       // days since first seen (oauth only)
	Stale      bool   `json:"stale"`          // past the renewal threshold
	Threshold  int    `json:"threshold_days"` // when we start warning
}

// tokenAgeThresholdDays is when the "renew soon" warning trips. Default 330
// (~11 months, ahead of the ~1-year expiry); override with
// COMMANDEM_TOKEN_MAX_AGE_DAYS.
func tokenAgeThresholdDays() int {
	if v := strings.TrimSpace(os.Getenv("COMMANDEM_TOKEN_MAX_AGE_DAYS")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return 330
}

func claudeAuthCredential() (kind, secret string) {
	if t := strings.TrimSpace(os.Getenv("CLAUDE_CODE_OAUTH_TOKEN")); t != "" {
		return "oauth", t
	}
	if k := strings.TrimSpace(os.Getenv("ANTHROPIC_API_KEY")); k != "" {
		return "api_key", k
	}
	return "none", ""
}

type tokenSeen struct {
	Hash      string    `json:"hash"`
	FirstSeen time.Time `json:"first_seen"`
}

func tokenSeenPath() string { return support.Path("claude_token.json") }

func hashSecret(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// recordClaudeToken upserts the first-seen date for the current OAuth token. It
// is called ONCE at node startup (not per health poll) so the health read stays
// pure. A changed token hash (a renewal) resets first-seen to now. `at` is
// injected so it's testable without a wall clock.
func recordClaudeToken(at time.Time) {
	kind, secret := claudeAuthCredential()
	if kind != "oauth" {
		return // only the opaque OAuth token has the silent-expiry problem
	}
	path := tokenSeenPath()
	if path == "" {
		return
	}
	want := hashSecret(secret)
	if b, err := os.ReadFile(path); err == nil {
		var cur tokenSeen
		if json.Unmarshal(b, &cur) == nil && cur.Hash == want && !cur.FirstSeen.IsZero() {
			return // same token, already dated -- keep the original first-seen
		}
	}
	b, _ := json.MarshalIndent(tokenSeen{Hash: want, FirstSeen: at.UTC()}, "", "  ")
	_ = store.WriteAtomic(path, b, 0o600)
}

// claudeAuthStatus is a PURE read: it reports the current auth health without
// writing. `now` is injected for testability.
func claudeAuthStatus(now time.Time) claudeAuthHealth {
	kind, secret := claudeAuthCredential()
	st := claudeAuthHealth{Configured: kind != "none", Kind: kind, Threshold: tokenAgeThresholdDays()}
	if kind != "oauth" {
		return st
	}
	b, err := os.ReadFile(tokenSeenPath())
	if err != nil {
		return st // no record yet (startup hasn't run, or read-only) -- age unknown
	}
	var cur tokenSeen
	if json.Unmarshal(b, &cur) != nil || cur.Hash != hashSecret(secret) || cur.FirstSeen.IsZero() {
		return st
	}
	st.AgeDays = int(now.UTC().Sub(cur.FirstSeen) / (24 * time.Hour))
	st.Stale = st.AgeDays >= st.Threshold
	return st
}

// --- model-training posture -------------------------------------------------
//
// We CANNOT detect the user's actual training toggle: it's an account-level
// setting on claude.ai, absent from ~/.claude config, unexposed by the `claude`
// CLI, and the OAuth token is opaque (not a JWT -- no readable claims). So we do
// the honest thing: report only what the credential family establishes, and say
// plainly that the consumer posture is unknown to Commandem.
//
//	ANTHROPIC_API_KEY      -> COMMERCIAL terms: not used for training by default,
//	                          subject to explicit feedback/opt-in exceptions.
//	subscription / OAuth   -> CONSUMER terms: use for model improvement depends
//	                          on an account setting we cannot read, with separate
//	                          safety-review and explicit-opt-in exceptions.
//
// claudeTrainingPosture reports (status, detail, fix) for the training-data
// question. status is one of depOK / depWarn.
func claudeTrainingPosture() (status, detail, fix string) {
	return claudeTrainingPostureAt(time.Now())
}

func claudeTrainingPostureAt(now time.Time) (status, detail, fix string) {
	productFamily, authFamily := "consumer", "subscription"
	switch kind, _ := claudeAuthCredential(); kind {
	case "api_key":
		productFamily, authFamily = "commercial", "api_key"
	}
	posture := privacydata.Evaluate("anthropic", productFamily, authFamily, now)
	if posture.Reason == "policy_evidence_expired" {
		return depWarn,
			"Anthropic data-use posture = unknown: bundled policy evidence expired (registry " + posture.RegistryRevision + ")",
			"review the first-party policy source and update Commandem's provider-policy registry"
	}
	if posture.Status == privacydata.StatusVerifiedNoTraining {
		return depOK,
			"ANTHROPIC_API_KEY = commercial terms: inputs and outputs are not used to train models by default (explicit feedback/opt-in exceptions apply; registry " + posture.RegistryRevision + ")",
			""
	}
	return depWarn,
		"subscription auth = consumer terms: Commandem CANNOT verify whether this account allows chats and coding sessions to improve Claude (registry " + posture.RegistryRevision + ")",
		"check Model Improvement at " + posture.SettingsURL + ", or use an ANTHROPIC_API_KEY (commercial terms; no training by default)"
}

// warnIfTrainedOn prints the consumer-terms uncertainty at node startup. The
// function name remains for call-site compatibility; its message never infers
// the provider-owned Model Improvement setting.
func warnIfTrainedOn() {
	status, detail, fix := claudeTrainingPosture()
	if status == depOK {
		return
	}
	fmt.Fprintf(os.Stderr,
		"commandem: NOTE: %s.\n  %s\n", detail, fix)
}

// warnIfTokenStale prints a renewal nudge at startup when the OAuth token is
// nearing the age threshold. Silent when auth is absent (warnIfNoClaudeAuth
// already covers that) or the token is fresh.
func warnIfTokenStale(now time.Time) {
	st := claudeAuthStatus(now)
	if st.Kind == "oauth" && st.Stale {
		fmt.Fprintf(os.Stderr,
			"commandem: WARNING: the Claude subscription token is %d days old (>= %d) --\n"+
				"  it expires ~1 year out and will silently fail agent runs. Renew it:\n"+
				"  run `claude setup-token` and update CLAUDE_CODE_OAUTH_TOKEN on this node.\n",
			st.AgeDays, st.Threshold)
	}
}
