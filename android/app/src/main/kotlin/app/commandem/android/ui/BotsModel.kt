package app.commandem.android.ui

import app.commandem.android.model.BotsResponse

/** Where the Bots read stands. [Stale] is a failed refresh over an older list. */
internal enum class BotsPhase { Loading, Failed, Ok, Stale }

internal data class BotTemplateRow(
    val name: String,
    val versionLine: String,
    /** "Built-in" or "Yours". */
    val badge: String,
    val description: String?,
)

internal data class BotLoadoutRow(val id: String, val name: String, val badge: String?)

/**
 * The Bots screen's pure model, the Kotlin twin of web BotsScreen.tsx and the
 * iOS MobileBotsScreen: the server lists, this only words them. A failed read
 * never looks like an empty list; an unreadable Loadouts file keeps the templates.
 */
internal object BotsModel {
    /** The screen title and the Fleet link label; BotsModelTest asserts it equals vocab.json web_screen_labels.bots. */
    const val TITLE = "Bots"

    val templatesHeading: String = ConceptLabels.SQUADRON_TEMPLATE.plural
    val loadoutsHeading: String = ConceptLabels.LOADOUT.plural
    val readOnlyNote: String =
        "Read-only. ${ConceptLabels.SQUADRON_TEMPLATE.plural} and ${ConceptLabels.LOADOUT.plural} are authored on the Mac."

    fun phase(data: BotsResponse?, error: String?): BotsPhase = when {
        data != null -> if (error != null) BotsPhase.Stale else BotsPhase.Ok
        error != null -> BotsPhase.Failed
        else -> BotsPhase.Loading
    }

    fun failureMessage(data: BotsResponse?, error: String?): String? =
        if (phase(data, error) == BotsPhase.Failed) "Could not reach your Mac: $error" else null

    fun staleMessage(data: BotsResponse?, error: String?): String? =
        if (phase(data, error) == BotsPhase.Stale) {
            "The last refresh failed ($error). Showing the last list that was read."
        } else {
            null
        }

    fun templateRows(data: BotsResponse?): List<BotTemplateRow> = data?.templates.orEmpty().map {
        val badge = if (it.builtin) "Built-in" else "Yours"
        val shadow = if (it.shadowsBuiltin) " (replaces the built-in)" else ""
        BotTemplateRow(it.name, "Version ${it.version} · $badge$shadow", badge, it.description.ifEmpty { null })
    }

    fun loadoutRows(data: BotsResponse?): List<BotLoadoutRow> = data?.loadouts.orEmpty().map {
        BotLoadoutRow(it.id.ifEmpty { it.name }, it.name, if (it.builtIn) "Built-in" else null)
    }

    fun templatesEmptyMessage(data: BotsResponse?): String? =
        if (data != null && data.templates.isEmpty()) "No ${ConceptLabels.SQUADRON_TEMPLATE.plural.lowercase()} yet." else null

    fun loadoutsEmptyMessage(data: BotsResponse?): String? = when {
        data == null -> null
        !data.loadoutsError.isNullOrEmpty() -> "${ConceptLabels.LOADOUT.plural} could not be read: ${data.loadoutsError}"
        data.loadouts.isEmpty() -> "No ${ConceptLabels.LOADOUT.plural} yet."
        else -> null
    }
}
