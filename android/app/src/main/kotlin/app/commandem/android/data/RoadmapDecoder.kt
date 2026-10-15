package app.commandem.android.data

import app.commandem.android.contract.roadmap.Campaign as WireRoadmapCampaign
import app.commandem.android.contract.roadmap.Mission as WireRoadmapMission
import app.commandem.android.contract.roadmap.Project as WireRoadmapProjectRollup
import app.commandem.android.contract.roadmap.Roadmap as WireRoadmap
import app.commandem.android.model.RoadmapCampaign
import app.commandem.android.model.RoadmapMission
import app.commandem.android.model.RoadmapProjectRollup
import app.commandem.android.model.RoadmapResponse

/**
 * Decodes GET /api/roadmap through the GENERATED API-contract type
 * (app.commandem.android.contract.roadmap), per [SessionsDecoder]'s doc
 * comment.
 */
object RoadmapDecoder {
    fun decode(raw: String): RoadmapResponse {
        val wire = lenientApiJson.decodeFromString(WireRoadmap.serializer(), raw)
        return RoadmapResponse(
            projects = (wire.projects ?: emptyList()).map { it.toDomain() },
            active = wire.active?.toInt() ?: 0,
            missionsDone = wire.missionsDone?.toInt() ?: 0,
            missionsTotal = wire.missionsTotal?.toInt() ?: 0,
            missions = (wire.missions ?: emptyList()).map { it.toDomain() },
            campaigns = (wire.campaigns ?: emptyList()).map { it.toDomain() },
        )
    }

    private fun WireRoadmapProjectRollup.toDomain() = RoadmapProjectRollup(
        project = project.orEmpty(),
        now = now,
        done = missionsDone?.toInt() ?: 0,
        total = missionsTotal?.toInt() ?: 0,
    )

    private fun WireRoadmapMission.toDomain() = RoadmapMission(
        project = project.orEmpty(),
        id = id,
        index = index?.toInt() ?: 0,
        title = title.orEmpty(),
        status = status.orEmpty(),
        note = note,
        due = due,
        tasksDone = tasksDone?.toInt(),
        tasksTotal = tasksTotal?.toInt(),
    )

    private fun WireRoadmapCampaign.toDomain() = RoadmapCampaign(
        project = project.orEmpty(),
        id = id,
        index = index?.toInt() ?: 0,
        title = title.orEmpty(),
        status = status.orEmpty(),
        why = why,
        due = due,
        missionsDone = missionsDone?.toInt(),
        missionsTotal = missionsTotal?.toInt(),
    )
}
