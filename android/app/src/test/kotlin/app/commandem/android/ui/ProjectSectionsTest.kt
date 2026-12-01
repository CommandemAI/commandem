package app.commandem.android.ui

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class ProjectSectionsTest {
    @Test
    fun planQueueReviewDiffMoveUnderTheProjectPage() {
        // Same order and labels as iOS MobileProjectSection.
        assertEquals(listOf("Plan", "Queue", "Review", "Diff"), ProjectSections.all.map { it.label })
    }

    @Test
    fun noProjectSectionIsATopLevelTab() {
        assertTrue(ProjectSections.all.none { it.route in Routes.TOP_LEVEL })
        assertEquals(setOf("needs_you", "chats", "fleet", "bridge"), Routes.TOP_LEVEL)
    }

    @Test
    fun everySectionRouteExistsAsAScreen() {
        val known = setOf(Routes.ROADMAP, Routes.QUEUE, Routes.INBOX, Routes.DIFF_PATTERN)
        assertEquals(known, ProjectSections.all.map { it.route }.toSet())
    }
}
