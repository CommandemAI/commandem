package agents

// PlanExecutionRecord is additive evidence from the project-form approve
// command. ExecutionExit is the observed approval execution outcome (not a final CLI exit or inferred
// provider-process exit). A missing value on an older run means unknown.
// BranchDisposition describes a verified retained branch or verified empty
// discarded branch; capture and inspection uncertainty stay unknown.
type PlanExecutionRecord struct {
	ExecutionExit     *int   `json:"execution_exit,omitempty"`
	BranchDisposition string `json:"branch_disposition"`
}

const (
	PlanBranchKept      = "kept"
	PlanBranchNoChanges = "no_changes"
	PlanBranchUnknown   = "unknown"
)
