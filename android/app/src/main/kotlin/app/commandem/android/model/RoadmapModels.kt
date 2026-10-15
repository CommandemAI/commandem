package app.commandem.android.model

/** One project row in GET /api/roadmap's cross-project rollup. */
data class RoadmapProjectRollup(
    val project: String,
    val now: String?,
    val done: Int,
    val total: Int,
)

/** One Mission card in GET /api/roadmap's "missions" board. */
data class RoadmapMission(
    val project: String,
    val id: String?,
    val index: Int,
    val title: String,
    val status: String,
    val note: String?,
    val due: String?,
    val tasksDone: Int?,
    val tasksTotal: Int?,
)

/** One campaign drill-down entry in GET /api/roadmap's "campaigns" list. */
data class RoadmapCampaign(
    val project: String,
    val id: String?,
    val index: Int,
    val title: String,
    val status: String,
    val why: String?,
    val due: String?,
    val missionsDone: Int?,
    val missionsTotal: Int?,
)

/** Domain-level decode of a GET /api/roadmap response. */
data class RoadmapResponse(
    val projects: List<RoadmapProjectRollup>,
    val active: Int,
    val missionsDone: Int,
    val missionsTotal: Int,
    val missions: List<RoadmapMission>,
    val campaigns: List<RoadmapCampaign>,
)
