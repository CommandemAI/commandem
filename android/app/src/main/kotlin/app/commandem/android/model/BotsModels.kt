package app.commandem.android.model

/**
 * GET /api/bots: the read-only Bots list. Squadron templates (shipped and the
 * owner's own) and Loadout names; both are authored on the Mac.
 */
data class BotTemplate(
    val name: String,
    val description: String,
    val version: Int,
    val builtin: Boolean,
    val shadowsBuiltin: Boolean,
)

data class BotLoadout(
    val id: String,
    val name: String,
    val builtIn: Boolean,
    val agent: String,
)

data class BotsResponse(
    val templates: List<BotTemplate>,
    val loadouts: List<BotLoadout>,
    val loadoutsError: String?,
)
