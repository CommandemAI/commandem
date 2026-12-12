package contract

// This file covers GET /api/roadmap (cmd/commandem/web.go's handleRoadmap).
// RoadmapProject and RoadmapMission are MIRRORS (not relocations) of
// internal/roadmap's RollupRow and MissionCard: that package imports
// internal/registry (tomledit, the project manifest parser), a real
// project-specific dependency this package's doc comment says it does not
// pull in -- the same "heavier package, so mirror rather than relocate"
// call chat.go's ChatEvent already made. roadmap_test.go's
// TestRoadmapTypesMirrorRoadmapPackage is the drift guard, structural
// parity in both directions via reflection (same helper
// contract_chatevent_test.go already established).
//
// RoadmapCampaign IS a true relocation: it mirrors the `mobileCampaign`
// type handleRoadmap previously declared as a local, unexported struct
// directly in cmd/commandem/web.go (not in internal/roadmap), so it is
// pulled out and aliased exactly like RunRow/Approval/etc.

// RoadmapProject is one project's roadmap rollup row. Mirrors
// internal/roadmap.RollupRow.
type RoadmapProject struct {
	Project string `json:"project"`
	Now     string `json:"now,omitempty"`
	NowRef  string `json:"now_ref,omitempty"`
	Done    int    `json:"missions_done"`
	Total   int    `json:"missions_total"`
}

// RoadmapMission is one Mission card across every registered project's
// roadmap. Mirrors internal/roadmap.MissionCard.
type RoadmapMission struct {
	Project           string   `json:"project"`
	WorkingDir        string   `json:"working_dir"`
	ID                string   `json:"id,omitempty"`
	Index             int      `json:"index"`
	Title             string   `json:"title"`
	Status            string   `json:"status"`
	Note              string   `json:"note,omitempty"`
	Issue             int      `json:"issue,omitempty"`
	TasksDone         int      `json:"tasks_done,omitempty"`
	TasksTotal        int      `json:"tasks_total,omitempty"`
	Due               string   `json:"due,omitempty"`
	Priority          *int     `json:"priority,omitempty"`
	Estimate          string   `json:"estimate,omitempty"`
	PlannedStart      string   `json:"planned_start,omitempty"`
	PlannedEnd        string   `json:"planned_end,omitempty"`
	DependsOn         []string `json:"depends_on,omitempty"`
	DependencyIssues  []string `json:"dependency_issues,omitempty"`
	GateID            string   `json:"gate_id,omitempty"`
	GateReadiness     string   `json:"gate_readiness,omitempty"`
	LastComment       string   `json:"last_comment,omitempty"`
	LastCommentAt     string   `json:"last_comment_at,omitempty"`
	LocalCommentCount int      `json:"local_comment_count,omitempty"`
	// Pinned is owner view state from the support-dir pin store
	// (internal/roadmap/pins.go); see the roadmap pin sort design note (internal).
	Pinned bool `json:"pinned,omitempty"`
	// Theater mirrors internal/roadmap.MissionCard.Theater -- the
	// cross-project Campaign group this card's own Campaign declares
	// (owner decision 5, `op plan --theater`, commit 020821481). Empty =
	// no Campaign, or a Campaign with no Theater.
	Theater string `json:"theater,omitempty"`
	// Campaign and CampaignDue mirror internal/roadmap.MissionCard: the
	// supported Campaign's title and that Campaign's own due date. A
	// Mission's effective deadline is Due, else CampaignDue (Mission
	// m-3dcd3ddc). Additive/omitempty.
	Campaign    string `json:"campaign,omitempty"`
	CampaignDue string `json:"campaign_due,omitempty"`
}

// RoadmapCampaign is the mobile-safe projection of one campaign (no host
// filesystem path). Relocated verbatim from cmd/commandem/web.go's local
// `mobileCampaign` type.
type RoadmapCampaign struct {
	Project           string `json:"project"`
	ID                string `json:"id,omitempty"`
	Index             int    `json:"index"`
	Title             string `json:"title"`
	Status            string `json:"status"`
	Why               string `json:"why,omitempty"`
	Due               string `json:"due,omitempty"`
	MissionsDone      int    `json:"missions_done,omitempty"`
	MissionsTotal     int    `json:"missions_total,omitempty"`
	LocalCommentCount int    `json:"local_comment_count,omitempty"`
	// Pinned mirrors RoadmapMission.Pinned; see that field's comment.
	Pinned bool `json:"pinned,omitempty"`
	// Theater mirrors RoadmapMission.Theater; see that field's comment.
	Theater string `json:"theater,omitempty"`
}

// RoadmapTheaterProgress is one cross-project theater's Mission/Campaign
// rollup across its member projects. Mirrors
// internal/roadmap.TheaterRollupRow (theater synergy #2,
// orchestration/evidence/theater-synergies-20261029/DESIGN.md section 2).
// A project whose own Campaigns span more than one theater contributes its
// full Mission rollup to every theater row it belongs to -- disclosed,
// never deduped (see TheaterRollupRow's own doc comment on the Go side).
type RoadmapTheaterProgress struct {
	Theater        string   `json:"theater"`
	Projects       []string `json:"projects"`
	MissionsDone   int      `json:"missions_done"`
	MissionsTotal  int      `json:"missions_total"`
	CampaignsDone  int      `json:"campaigns_done"`
	CampaignsTotal int      `json:"campaigns_total"`
	// Scope labels (additive): which denominator each count uses. See
	// internal/roadmap.TheaterRollupRow.
	MissionScope  string `json:"mission_scope,omitempty"`
	CampaignScope string `json:"campaign_scope,omitempty"`
	ProjectScope  string `json:"project_scope,omitempty"`
}

// RoadmapResponse is the body of GET /api/roadmap.
type RoadmapResponse struct {
	Projects      []RoadmapProject  `json:"projects"`
	Active        int               `json:"active"`
	MissionsDone  int               `json:"missions_done"`
	MissionsTotal int               `json:"missions_total"`
	Missions      []RoadmapMission  `json:"missions"`
	Campaigns     []RoadmapCampaign `json:"campaigns"`
	// TheaterProgress is additive: absent entirely when no project
	// declares a theater anywhere, mirroring
	// internal/roadmap.TheaterRollupWithOptions' own omit-when-empty
	// contract (the same shape `commandem roadmap --json`'s bare,
	// no-project-pattern rollup already emits under this same key).
	TheaterProgress []RoadmapTheaterProgress `json:"theater_progress,omitempty"`
}
