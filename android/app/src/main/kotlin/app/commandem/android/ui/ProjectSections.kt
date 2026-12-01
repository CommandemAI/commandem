package app.commandem.android.ui

/** A screen reached from a project page rather than from the tab bar. */
data class ProjectSection(val id: String, val label: String, val route: String)

/** Queue, Roadmap and Review live under the project page, not in the bar. */
internal object ProjectSections {
    val all: List<ProjectSection> = listOf(
        ProjectSection("queue", "Queue", Routes.QUEUE),
        ProjectSection("roadmap", "Roadmap", Routes.ROADMAP),
        ProjectSection("review", "Review", Routes.INBOX),
    )
}
