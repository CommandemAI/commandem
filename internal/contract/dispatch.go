package contract

// DispatchResponse is the {ok,error} body of POST /api/dispatch and
// POST /api/inbox/decision. Approval decisions instead return
// ApprovalDecisionResponse with the accepted approval identity and decision.
type DispatchResponse struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

// DispatchRequest is POST /api/dispatch's argv-backed action request.
// Relocated from webDispatchRequest without changing accepted flags.
type DispatchRequest struct {
	Action  string            `json:"action"`
	Project string            `json:"project"`
	Flags   map[string]string `json:"flags,omitempty"`
}
