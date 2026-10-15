package app.commandem.android.data

import java.io.File
import org.junit.Assert.assertEquals
import org.junit.Test

class RoadmapDecoderTest {
    @Test
    fun decodesTheRealFixture() {
        val path = File("../../contract/fixtures/roadmap/normal.json")
        check(path.exists()) { "fixture missing at ${path.absolutePath}" }
        val response = RoadmapDecoder.decode(path.readText())
        assertEquals(1, response.active)
        assertEquals(16, response.missionsDone)
        assertEquals(24, response.missionsTotal)

        assertEquals(2, response.projects.size)
        assertEquals("Commandem", response.projects[0].project)
        assertEquals("Android Phase 2", response.projects[0].now)
        assertEquals(12, response.projects[0].done)
        assertEquals(20, response.projects[0].total)

        assertEquals(1, response.missions.size)
        val mission = response.missions[0]
        assertEquals("m-de50a0d6", mission.id)
        assertEquals("now", mission.status)
        assertEquals(3, mission.tasksDone)
        assertEquals(8, mission.tasksTotal)

        assertEquals(1, response.campaigns.size)
        val campaign = response.campaigns[0]
        assertEquals("C5", campaign.id)
        assertEquals("Versioned API contract + generated clients", campaign.title)
        assertEquals(2, campaign.missionsDone)
        assertEquals(6, campaign.missionsTotal)
    }
}
