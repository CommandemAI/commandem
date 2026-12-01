package app.commandem.android.model

/**
 * GET /api/bridge (cmd/commandem/web_bridge.go): the four tile counts and the
 * capped per-project cards. A null [BridgeTile.value] or card count is unknown,
 * never zero.
 */
data class BridgeTile(
    val id: String,
    val label: String,
    val state: String,
    val value: Int?,
    val detail: String,
    val help: String,
    val reason: String?,
)

data class BridgeRow(
    val kind: String,
    val title: String,
    val detail: String,
    val age: String,
    val node: String,
)

data class BridgeCard(
    val project: String,
    val waiting: Int?,
    val running: Int?,
    val queued: Int?,
    val failed: Int?,
    val rows: List<BridgeRow>,
    val rowsTotal: Int,
)

data class BridgeSource(val status: String, val error: String?)

data class BridgeResponse(
    val generatedAt: String,
    val tiles: List<BridgeTile>,
    val cards: List<BridgeCard>,
    val cardsTotal: Int,
    val cardCap: Int,
    val rowCap: Int,
    val sources: Map<String, BridgeSource>,
    val stale: Boolean,
)
