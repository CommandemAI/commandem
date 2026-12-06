package contract

// OperationalLaneRole describes responsibility in the fleet. It is independent
// of a provider, account and agent definition persona.
type OperationalLaneRole string

const (
	LaneRoleAdmiral      OperationalLaneRole = "admiral"
	LaneRoleCoordinator  OperationalLaneRole = "coordinator"
	LaneRoleSide         OperationalLaneRole = "side"
	LaneRolePlanner      OperationalLaneRole = "planner"
	LaneRoleSquadronLead OperationalLaneRole = "squadron_lead"
	LaneRoleWorker       OperationalLaneRole = "worker"
	LaneRoleTestLane     OperationalLaneRole = "test_lane"
)

func OperationalLaneRoles() []OperationalLaneRole {
	return []OperationalLaneRole{
		LaneRoleAdmiral, LaneRoleCoordinator, LaneRoleSide, LaneRolePlanner,
		LaneRoleSquadronLead, LaneRoleWorker, LaneRoleTestLane,
	}
}
