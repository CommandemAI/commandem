package app.commandem.android.ui

/** One top-level tab. [id] and [label] are the shared vocabulary's values. */
internal data class AppTab(val id: String, val label: String)

/**
 * The top-level tabs, a strict match of the iOS pair and of contract/vocab.json
 * (app_tabs, app_tab_labels): exactly Needs you, Chats, Fleet, Bridge, in that order. Owner decision
 * 2026-12-01 put Bridge 4th on every shell; vocab.json app_tabs gains it in the
 * lane that edits the vocabulary, and until then its id and label are the
 * web_extra_sections entry "bridge".
 */
internal object AppTabs {
    const val NEEDS_YOU = "needs_you"
    const val CHATS = "chats"
    const val FLEET = "fleet"
    const val BRIDGE = "bridge"
    const val BRIDGE_LABEL = "Bridge"

    val all: List<AppTab> = listOf(
        AppTab(NEEDS_YOU, "Needs you"),
        AppTab(CHATS, "Chats"),
        AppTab(FLEET, "Fleet"),
        AppTab(BRIDGE, BRIDGE_LABEL),
    )
}
