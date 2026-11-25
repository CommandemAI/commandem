package contract

// Device linking through the optional Commandem account. Two hosts are
// involved. The ACCOUNT SERVICE (Account* types) holds device public keys and
// signs short assertions; it never sees agent content. The MAC's web surface
// (Link* types) is where a phone presents an assertion and waits for the
// owner's one click. Both are unauthenticated-by-design on the Mac side: the
// signed assertion, the proof of key possession and the owner's click are the
// authority, and the Mac refuses all of it unless the owner turned linking on.

// AccountDeviceRegisterRequest is the body of POST /v1/devices on the account
// service (bearer session). Public key is a base64url raw Ed25519 key (32
// bytes). Proof is the base64url Ed25519 signature, by that key, over
// "commandem-device-register-v1\n<account id>\n<role>\n<name>".
type AccountDeviceRegisterRequest struct {
	SchemaVersion int    `json:"schema_version,omitempty"`
	Role          string `json:"role"` // "phone" or "mac"
	Name          string `json:"name"` // 1 to 40 printable characters
	PublicKey     string `json:"public_key"`
	Proof         string `json:"proof"`
}

// AccountDevice is one registered device key. Thumbprint is the lowercase hex
// SHA-256 of the raw public key.
type AccountDevice struct {
	ID         string `json:"id"`
	Role       string `json:"role"`
	Name       string `json:"name"`
	Thumbprint string `json:"thumbprint"`
	CreatedAt  string `json:"created_at"`
}

// AccountDeviceResponse is the body of POST /v1/devices (201).
type AccountDeviceResponse struct {
	SchemaVersion int           `json:"schema_version"`
	Device        AccountDevice `json:"device"`
}

// AccountDevicesResponse is the body of GET /v1/devices. DELETE
// /v1/devices/{id} removes one device.
type AccountDevicesResponse struct {
	SchemaVersion int             `json:"schema_version"`
	Devices       []AccountDevice `json:"devices"`
}

// AccountAssertionRequest is the body of POST /v1/devices/{phone id}/assertion.
// Audience is the id of one of the same account's Macs. The call must come
// from the session that registered the phone key.
type AccountAssertionRequest struct {
	SchemaVersion int    `json:"schema_version,omitempty"`
	Audience      string `json:"audience"`
}

// AccountAssertionResponse carries a compact ES256 token (valid five
// minutes). Verify with the keys at GET /v1/device-assertion/jwks. The claims
// are schema_version, use ("commandem-device-link"), iss (the service
// origin), sub (account id), aud (the Mac's device id), dev, thp (the phone
// key thumbprint), name, iat, exp, jti.
type AccountAssertionResponse struct {
	SchemaVersion int    `json:"schema_version"`
	Assertion     string `json:"assertion"`
	Audience      string `json:"audience"`
	ExpiresAt     string `json:"expires_at"`
}

// LinkChallengeResponse is the body of POST /api/link/challenge on the Mac
// (empty request body). Nonce is single use and lives about two minutes.
// Audience is the Mac's device id; ask the account service for an assertion
// addressed to it. 403 means linking is off, or the Mac is signed out.
type LinkChallengeResponse struct {
	SchemaVersion int    `json:"schema_version"`
	Nonce         string `json:"nonce"`
	ExpiresIn     int    `json:"expires_in_seconds"`
	Audience      string `json:"audience"`
}

// LinkRequest is the body of POST /api/link/request. Proof is the base64url
// Ed25519 signature, by the phone's device key, over
// "commandem-link-proof-v1\n<nonce>\n<key thumbprint>\n<audience>".
type LinkRequest struct {
	SchemaVersion int    `json:"schema_version,omitempty"`
	Assertion     string `json:"assertion"`
	PublicKey     string `json:"public_key"`
	Nonce         string `json:"nonce"`
	Proof         string `json:"proof"`
}

// LinkRequestResponse acknowledges that a confirm card is waiting on the Mac.
// PollSecret is shown once and is the only credential for LinkPollRequest.
type LinkRequestResponse struct {
	SchemaVersion int    `json:"schema_version"`
	RequestID     string `json:"request_id"`
	PollSecret    string `json:"poll_secret"`
	Status        string `json:"status"` // "pending"
	ExpiresIn     int    `json:"expires_in_seconds"`
}

// LinkPollRequest is the body of POST /api/link/poll.
type LinkPollRequest struct {
	SchemaVersion int    `json:"schema_version,omitempty"`
	PollSecret    string `json:"poll_secret"`
}

// LinkPollResponse reports the owner's decision. Status is "pending",
// "allowed", "denied" or "expired". Token, Name, Scope and AllowDispatch are
// present once, with "allowed", exactly as in PairResponse; the phone then
// uses the token as it would a code-paired one. Scope is "read" unless the
// owner chose dispatch on the card.
type LinkPollResponse struct {
	SchemaVersion int    `json:"schema_version"`
	Status        string `json:"status"`
	Token         string `json:"token,omitempty"`
	Name          string `json:"name,omitempty"`
	Scope         string `json:"scope,omitempty"`
	AllowDispatch bool   `json:"allow_dispatch,omitempty"`
}
