package app.commandem.android.ui

import app.commandem.android.model.BridgeCard
import app.commandem.android.model.BridgeResponse
import app.commandem.android.model.BridgeTile

/** Where the Bridge read stands. [Stale] is a failed refresh over older data. */
internal enum class BridgePhase { Loading, Failed, Ok, Stale }

internal enum class TileTone { Needs, Failed, Neutral, Quiet, Unknown, Loading }

internal data class TileView(
    val id: String,
    val label: String,
    val value: String,
    val detail: String,
    val help: String,
    val tone: TileTone,
)

/**
 * The Bridge's pure screen model, the Kotlin twin of web/src/format/bridge.ts:
 * the server counts, this only words them. Unknown is never drawn as zero and a
 * failed read never looks like an empty one.
 */
internal object BridgeModel {
    const val UNKNOWN = "Unknown"
    const val LOADING = "..."

    private val defs = listOf(
        "waiting" to "Decisions",
        "running" to "Running",
        "queued" to "Queued",
        "failed" to "Failed, last 24h",
    )

    fun phase(data: BridgeResponse?, error: String?): BridgePhase = when {
        data != null -> if (error != null) BridgePhase.Stale else BridgePhase.Ok
        error != null -> BridgePhase.Failed
        else -> BridgePhase.Loading
    }

    /** A count the server vouched for, or null. State "unknown" wins over any value. */
    fun knownCount(tile: BridgeTile?): Int? {
        if (tile == null || (tile.state != "ok" && tile.state != "partial")) return null
        return tile.value?.takeIf { it >= 0 }
    }

    fun tiles(data: BridgeResponse?, phase: BridgePhase, error: String? = null): List<TileView> =
        defs.map { (id, fallback) ->
            val tile = data?.tiles?.firstOrNull { it.id == id }
            val label = tile?.label?.takeIf { it.isNotBlank() } ?: fallback
            if (tile == null) {
                if (phase == BridgePhase.Loading) {
                    TileView(id, label, LOADING, "Reading", "Not read yet.", TileTone.Loading)
                } else {
                    TileView(
                        id, label, UNKNOWN, "Could not be read",
                        error?.let { "The Bridge could not be read: $it" } ?: "The server did not report this count.",
                        TileTone.Unknown,
                    )
                }
            } else {
                val n = knownCount(tile)
                if (n == null) {
                    TileView(
                        id, label, UNKNOWN,
                        if (tile.state == "unknown" && tile.detail.isNotBlank()) tile.detail else "Could not be read",
                        "${tile.help} ${tile.reason.orEmpty()}".trim().ifEmpty { "The count is unknown, not zero." },
                        TileTone.Unknown,
                    )
                } else {
                    val partial = tile.state == "partial"
                    val tone = when {
                        n == 0 && !partial -> TileTone.Quiet
                        id == "waiting" -> TileTone.Needs
                        id == "failed" -> TileTone.Failed
                        else -> TileTone.Neutral
                    }
                    TileView(id, label, if (partial) "$n+" else "$n", tile.detail, tile.help, tone)
                }
            }
        }

    /** One note per tile that is not an exact count; Running and Queued share a source, so one note. */
    fun notes(data: BridgeResponse?): List<String> {
        val out = mutableListOf<String>()
        val seen = mutableSetOf<String>()
        for (tile in data?.tiles.orEmpty()) {
            val reason = tile.reason
            if (tile.state == "ok" || reason.isNullOrBlank()) continue
            val shared = tile.id == "running" || tile.id == "queued"
            if (!seen.add(if (shared) "runs" else tile.id)) continue
            val subject = if (shared) "Running and Queued" else tile.label
            out += if (tile.state == "partial") {
                "$subject may be incomplete. $reason"
            } else {
                "$subject ${if (shared) "are" else "is"} unknown, not zero. $reason"
            }
        }
        return out
    }

    private fun chip(noun: String, count: Int?, singular: String = noun): String? = when (count) {
        null -> "$noun: unknown"
        0 -> null
        1 -> "1 $singular"
        else -> "$count $noun"
    }

    fun chips(card: BridgeCard): List<String> = listOfNotNull(
        chip("decisions", card.waiting, "decision"),
        chip("running", card.running),
        chip("queued", card.queued),
        chip("failed in 24h", card.failed),
    )

    fun hiddenCards(data: BridgeResponse): Int = (data.cardsTotal - data.cards.size).coerceAtLeast(0)

    fun hiddenRows(card: BridgeCard): Int = (card.rowsTotal - card.rows.size).coerceAtLeast(0)

    fun rowLabel(kind: String): String = when (kind) {
        "waiting" -> "Decisions"
        "running" -> "Running"
        "queued" -> "Queued"
        "failed" -> "Failed"
        else -> kind
    }
}
