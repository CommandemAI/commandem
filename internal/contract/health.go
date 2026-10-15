package contract

// ClaudeAuthHealth reports Commandem's best-effort read of the local
// claude credential's configuration/age, never the credential itself.
// Relocated verbatim from cmd/commandem/claudeauth.go's claudeAuthHealth.
type ClaudeAuthHealth struct {
	Configured bool   `json:"configured"`
	Kind       string `json:"kind"`           // "oauth" | "api_key" | "none"
	AgeDays    int    `json:"age_days"`       // days since first seen (oauth only)
	Stale      bool   `json:"stale"`          // past the renewal threshold
	Threshold  int    `json:"threshold_days"` // when we start warning
}

// HealthResponse is the body of GET /api/health -- the authenticated
// capability probe every client (iOS, the web client, a future Android/
// Windows client) calls to confirm its token and learn what this server
// can do before trying a mutating action. Relocated from the anonymous
// map[string]any handleHealth previously built directly.
type HealthResponse struct {
	OK            bool             `json:"ok"`
	App           string           `json:"app"`
	Version       string           `json:"version"`
	AllowDispatch bool             `json:"allow_dispatch"`
	Now           string           `json:"now"`
	ClaudeAuth    ClaudeAuthHealth `json:"claude_auth"`
	// DeviceScope is the CALLING credential's own effective dispatch power
	// ("dispatch" or "read"), so a client can proactively disable mutating
	// controls instead of discovering a 403 per-button. The static
	// --token-file bearer (not a paired device) always reports "dispatch",
	// matching its pre-Mission-803 behavior. Additive: a client that
	// ignores this field is unaffected.
	DeviceScope string `json:"device_scope"`
}
