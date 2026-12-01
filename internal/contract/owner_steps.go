package contract

// Owner steps for paired clients (Mission m-5ff993a5, Admiral on iOS, Android
// and web). A client lists the open steps, picks one of a step's own options
// by index and sends back the options hash it saw; it never sends option text.

// OwnerStepRow is one open owner step.
type OwnerStepRow struct {
	ID           string   `json:"id"`
	Project      string   `json:"project"`
	TaskID       string   `json:"task_id"`
	MissionID    string   `json:"mission_id"`
	MissionTitle string   `json:"mission_title,omitempty"`
	Title        string   `json:"title"`
	Note         string   `json:"note,omitempty"`
	Options      []string `json:"options"`
	// OptionsHash pins Options: it must be echoed back with an answer.
	OptionsHash string `json:"options_hash"`
	Kind        string `json:"kind"`
	Status      string `json:"status"`
	Age         string `json:"age,omitempty"`
	AskedBy     string `json:"asked_by,omitempty"`
	AnsweredAt  string `json:"answered_at,omitempty"`
}

// OwnerStepsResponse is the body of GET /api/steps.
type OwnerStepsResponse struct {
	Count    int            `json:"count"`
	Awaiting int            `json:"awaiting"`
	NextID   string         `json:"next_id,omitempty"`
	Steps    []OwnerStepRow `json:"steps"`
}

// OwnerStepAnswerRequest is the body of POST /api/steps/answer. OptionIndex is
// 1-based into the step's options.
type OwnerStepAnswerRequest struct {
	ID          string `json:"id"`
	OptionIndex int    `json:"option_index"`
	OptionsHash string `json:"options_hash"`
}

// OwnerStepDoneRequest is the body of POST /api/steps/done.
type OwnerStepDoneRequest struct {
	ID string `json:"id"`
}

// OwnerStepActionResponse answers both mutating step routes. Relay is one of
// vocab.json owner_step_relay_statuses.
type OwnerStepActionResponse struct {
	OK       bool   `json:"ok"`
	ID       string `json:"id,omitempty"`
	Recorded bool   `json:"recorded,omitempty"`
	Closed   bool   `json:"closed,omitempty"`
	Relay    string `json:"relay,omitempty"`
	Error    string `json:"error,omitempty"`
}
