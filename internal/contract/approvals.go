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
