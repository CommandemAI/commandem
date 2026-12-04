package contract

// AdmiralLaneResponse is the body of GET /api/admiral: where the registered
// @admiral lane stands, with NO transcript content (Mission m-5ff993a5). A
// client uses it to show whether the Admiral can take a message now and to name
// the chat session it may read through the ordinary session routes.
type AdmiralLaneResponse struct {
	SchemaVersion int `json:"schema_version"`
	// Registered is false until the app registers the Admiral chat as @admiral.
	Registered bool `json:"registered"`
	// SessionID is the lane's provider session id; empty when unknown.
	SessionID string `json:"session_id,omitempty"`
	// Project is the registered project whose chat thread holds the Admiral
	// session; a client reads the transcript through that project's session
	// routes. Empty when unregistered.
	Project string `json:"project,omitempty"`
	// Live is true when the app's lane ledger lists the Admiral chat.
	Live bool `json:"live"`
	// Busy is true when that lane is mid-turn.
	Busy bool `json:"busy"`
}

// AdmiralSayRequest is the body of POST /api/admiral/say.
type AdmiralSayRequest struct {
	Text string `json:"text"`
}

// AdmiralSayResponse is the body of POST /api/admiral/say. ID is the staged
// announce id (poll `announce --receipt` or the history for its outcome). It
// never echoes the text.
type AdmiralSayResponse struct {
	SchemaVersion int    `json:"schema_version"`
	OK            bool   `json:"ok"`
	ID            string `json:"id,omitempty"`
	Error         string `json:"error,omitempty"`
}

// PushIDPayload is the Web Push body for an owner step or an Admiral message:
// a kind and an id only. The content is fetched by the client after it
// authenticates, so no step or chat text transits the push relay.
type PushIDPayload struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}
