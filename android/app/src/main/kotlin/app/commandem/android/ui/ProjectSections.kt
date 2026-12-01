package app.commandem.android.ui

/** A screen reached from a project page rather than from the tab bar. */
data class ProjectSection(val id: String, val label: String, val route: String)

/** Plan, Queue, Review and Diff live under the project page; same order and labels as iOS. */
internal object ProjectSections {
    val all: List<ProjectSection> = listOf(
        ProjectSection("plan", "Plan", Routes.ROADMAP),
        ProjectSection("queue", "Queue", Routes.QUEUE),
        ProjectSection("review", "Review", Routes.INBOX),
        ProjectSection("diff", "Diff", Routes.DIFF_PATTERN),
    )

    /** The route to open [section] for [project]; only Diff is project-scoped today. */
    fun routeFor(section: ProjectSection, project: String): String =
        if (section.route == Routes.DIFF_PATTERN) Routes.diff(project) else section.route
}
