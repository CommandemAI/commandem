package app.commandem.android.ui

/** One top-level tab. [id] and [label] are the shared vocabulary's values. */
internal data class AppTab(val id: String, val label: String)

/**
 * The top-level tabs, a strict match of the iOS pair and of contract/vocab.json
 * (app_tabs, app_tab_labels): exactly Needs you, Chats, Fleet, in that order.
 */
internal object AppTabs {
    const val NEEDS_YOU = "needs_you"
    const val CHATS = "chats"
    const val FLEET = "fleet"

    val all: List<AppTab> = listOf(
        AppTab(NEEDS_YOU, "Needs you"),
        AppTab(CHATS, "Chats"),
        AppTab(FLEET, "Fleet"),
    )
}
