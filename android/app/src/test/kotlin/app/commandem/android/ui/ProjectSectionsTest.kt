package app.commandem.android.ui

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class ProjectSectionsTest {
    @Test
    fun queueRoadmapReviewMoveUnderTheProjectPage() {
        assertEquals(listOf("Queue", "Roadmap", "Review"), ProjectSections.all.map { it.label })
    }

    @Test
    fun noProjectSectionIsATopLevelTab() {
        assertTrue(ProjectSections.all.none { it.route in Routes.TOP_LEVEL })
        assertEquals(setOf("needs_you", "chats", "fleet"), Routes.TOP_LEVEL)
    }

    @Test
    fun everySectionRouteExistsAsAScreen() {
        val known = setOf(Routes.QUEUE, Routes.ROADMAP, Routes.INBOX)
        assertEquals(known, ProjectSections.all.map { it.route }.toSet())
    }
}
