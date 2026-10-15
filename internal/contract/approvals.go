package contract

import "time"

// Approval is the paired-device projection of one pending tool-approval
// gate (socket, nonce, owner PID, and process start time stay server-only).
// Relocated verbatim from cmd/commandem/web_chat.go's webApproval.
type Approval struct {
	ID        string    `json:"id"`
	Project   string    `json:"project"`
	Tool      string    `json:"tool"`
	Preview   string    `json:"preview"`
	Diff      string    `json:"diff,omitempty"`
	Pattern   string    `json:"pattern,omitempty"`
	Kind      string    `json:"kind,omitempty"`
	RunID     string    `json:"run_id,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// ApprovalsResponse is the body of GET /api/approvals. Relocated from the
// anonymous map[string]any{"approvals": ..., "count": ...} handleApprovals
// previously built directly.
type ApprovalsResponse struct {
	Approvals []Approval `json:"approvals"`
	Count     int        `json:"count"`
}

// ApprovalDecisionRequest answers a pending tool approval; the server supplies
// the owning gate's socket and nonce, which never appear in this request.
type ApprovalDecisionRequest struct {
	ID       string `json:"id"`
	Decision string `json:"decision"`
	Reason   string `json:"reason,omitempty"`
	Scope    string `json:"scope,omitempty"`
	Source   string `json:"source,omitempty"`
}

// ApprovalDecisionResponse is the actual {ok,id,decision} success body of
// POST /api/approvals/decision. HTTP errors use the existing error body.
type ApprovalDecisionResponse struct {
	OK       bool   `json:"ok"`
	ID       string `json:"id"`
	Decision string `json:"decision"`
}
