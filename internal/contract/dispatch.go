package contract

// DispatchResponse is the body of POST /api/dispatch, POST
// /api/inbox/decision, and POST /api/approvals/decision -- all three
// handlers answer with the same {ok, error} shape. Relocated verbatim from
// cmd/commandem/web.go's webDispatchResponse.
type DispatchResponse struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}
