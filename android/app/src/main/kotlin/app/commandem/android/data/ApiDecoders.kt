package app.commandem.android.data

import app.commandem.android.model.BridgeCard
import app.commandem.android.model.BridgeResponse
import app.commandem.android.model.BridgeRow
import app.commandem.android.model.BridgeSource
import app.commandem.android.model.BridgeTile
import app.commandem.android.model.Bucket
import app.commandem.android.model.InboxItem
import app.commandem.android.model.InboxResponse
import app.commandem.android.model.ProjectCheck
import app.commandem.android.model.ProjectDetail
import app.commandem.android.model.QueueResponse
import app.commandem.android.model.RunDiff
import app.commandem.android.model.RunReceipt
import app.commandem.android.model.Run
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.intOrNull

/** Parses [raw] into a [JsonObject], degrading to an empty one rather
 * than throwing when the top level isn't actually an object -- the
 * typed decode right after this still enforces the real shape; this
 * only gives [sanitizeListField] something to filter arrays out of. */
internal fun parseLenientRoot(raw: String): JsonObject =
    lenientApiJson.parseToJsonElement(raw) as? JsonObject ?: JsonObject(emptyMap())

/**
 * Generated optional fields preserve older-server omissions and explicit
 * nulls; unknown fields stay forward compatible. The adapters below supply
 * presentation defaults. Mutation authority has its own fail-closed probe.
 */
internal val lenientApiJson = Json {
    ignoreUnknownKeys = true
    coerceInputValues = true
}

/** Decodes a raw GET /api/inbox JSON body into the domain [InboxResponse]. */
object InboxDecoder {
    fun decode(raw: String): InboxResponse {
        // One malformed inbox item drops only that row -- see
        // LenientListDecoding.kt.
        val sanitized = parseLenientRoot(raw).sanitizeListField("items", WireInboxItem.serializer())
        val wire = lenientApiJson.decodeFromJsonElement(WireInboxResponse.serializer(), sanitized)
        return InboxResponse(
            items = wire.items.orEmpty().map { it.toDomain() },
            total = wire.total?.toInt() ?: 0,
            byKind = wire.byKind.toIntMap(),
        )
    }

    private fun WireInboxItem.toDomain() = InboxItem(
        kind = kind.orEmpty(),
        urgency = urgency?.toInt() ?: 0,
        project = project.orEmpty(),
        title = title.orEmpty(),
        detail = detail,
        ref = ref.orEmpty(),
        action = action.orEmpty(),
        url = url,
        age = age,
        created = parseGoInstant(created),
        node = node,
        risk = risk?.toInt(),
        riskWhy = riskWhy,
    )
}

/** Decodes a raw GET /api/queue JSON body into the domain [QueueResponse]. */
object QueueDecoder {
    fun decode(raw: String): QueueResponse {
        // One malformed run drops only that row -- see LenientListDecoding.kt.
        val sanitized = parseLenientRoot(raw).sanitizeListField("runs", WireRun.serializer())
        val wire = lenientApiJson.decodeFromJsonElement(WireQueueResponse.serializer(), sanitized)
        return QueueResponse(
            runs = wire.runs.orEmpty().map { it.toDomain() },
            total = wire.total?.toInt() ?: 0,
            counts = wire.counts.toIntMap(),
            receipts = wire.receipts.orEmpty().map { RunReceipt(it.project.orEmpty(), it.branch, it.task.orEmpty()) },
        )
    }

    private fun WireRun.toDomain() = Run(
        runId = runID.orEmpty(),
        project = project.orEmpty(),
        task = task.orEmpty(),
        phase = phase.orEmpty(),
        kind = kind,
        account = account,
        err = err,
        outTokens = outTokens ?: 0,
        startedAt = parseGoInstant(startedAt),
        live = live,
        node = node,
        swarmId = swarmID,
        swarmWorker = swarmWorker,
    )
}

/** Decodes a raw GET /api/project JSON body into the domain [ProjectDetail]. */
object ProjectDetailDecoder {
    fun decode(raw: String): ProjectDetail {
        val wire = lenientApiJson.decodeFromString(WireProjectDetail.serializer(), raw)
        return ProjectDetail(
            name = wire.name.orEmpty(),
            workingDir = wire.workingDir,
            bucket = parseProjectDetailBucket(wire.bucket.orEmpty()),
            summary = wire.summary.orEmpty(),
            suggest = wire.suggest,
            gitBranch = wire.gitBranch,
            gitDirty = wire.gitDirty ?: false,
            gitAhead = wire.gitAhead?.toInt() ?: 0,
            gitBehind = wire.gitBehind?.toInt() ?: 0,
            checks = wire.checks.orEmpty().map { ProjectCheck(it.name.orEmpty(), it.ok ?: false) },
        )
    }

    // /api/project has no array-membership fallback the way /api/status'
    // three buckets give StatusDecoder.parseBucket one -- this endpoint
    // returns exactly one project, so an empty/unrecognized bucket string
    // decodes to UNKNOWN rather than guessing a default.
    private fun parseProjectDetailBucket(raw: String): Bucket = when (raw) {
        "attention" -> Bucket.ATTENTION
        "active" -> Bucket.ACTIVE
        "idle" -> Bucket.IDLE
        else -> Bucket.UNKNOWN
    }
}

/** Schema maps decode as JsonObject; malformed individual counts stay absent. */
internal fun JsonObject?.toIntMap(): Map<String, Int> = this?.entries?.mapNotNull { (key, value) ->
    (value as? JsonPrimitive)?.intOrNull?.let { key to it }
}?.toMap().orEmpty()

@kotlinx.serialization.Serializable
private data class WireRunDiff(
    val project: String? = null,
    val branch: String? = null,
    val stat: String? = null,
    val diff: String? = null,
    val truncated: Boolean? = null,
)

/** Decodes a raw GET /api/run/diff JSON body (read-only branch diff, server-redacted and capped). */
object RunDiffDecoder {
    fun decode(raw: String): RunDiff {
        val wire = lenientApiJson.decodeFromString(WireRunDiff.serializer(), raw)
        return RunDiff(
            project = wire.project.orEmpty(),
            branch = wire.branch.orEmpty(),
            stat = wire.stat.orEmpty(),
            diff = wire.diff.orEmpty(),
            truncated = wire.truncated ?: false,
        )
    }
}

@kotlinx.serialization.Serializable
private data class WireBridgeTile(
    val id: String? = null,
    val label: String? = null,
    val state: String? = null,
    val value: Int? = null,
    val detail: String? = null,
    val help: String? = null,
    val reason: String? = null,
)

@kotlinx.serialization.Serializable
private data class WireBridgeRow(
    val kind: String? = null,
    val title: String? = null,
    val detail: String? = null,
    val age: String? = null,
    val node: String? = null,
)

@kotlinx.serialization.Serializable
private data class WireBridgeCard(
    val project: String? = null,
    val waiting: Int? = null,
    val running: Int? = null,
    val queued: Int? = null,
    val failed: Int? = null,
    val rows: List<WireBridgeRow>? = null,
    val rows_total: Int? = null,
)

@kotlinx.serialization.Serializable
private data class WireBridgeSource(val status: String? = null, val error: String? = null)

@kotlinx.serialization.Serializable
private data class WireBridge(
    val generated_at: String? = null,
    val tiles: List<WireBridgeTile>? = null,
    val cards: List<WireBridgeCard>? = null,
    val cards_total: Int? = null,
    val card_cap: Int? = null,
    val row_cap: Int? = null,
    val sources: Map<String, WireBridgeSource>? = null,
    val stale: Boolean? = null,
)

/** Decodes a raw GET /api/bridge body. Missing counts stay null (unknown), never 0. */
object BridgeDecoder {
    fun decode(raw: String): BridgeResponse {
        val wire = lenientApiJson.decodeFromString(WireBridge.serializer(), raw)
        val cards = wire.cards.orEmpty().map { c ->
            val rows = c.rows.orEmpty().map {
                BridgeRow(it.kind.orEmpty(), it.title.orEmpty(), it.detail.orEmpty(), it.age.orEmpty(), it.node.orEmpty())
            }
            BridgeCard(c.project.orEmpty(), c.waiting, c.running, c.queued, c.failed, rows, c.rows_total ?: rows.size)
        }
        return BridgeResponse(
            generatedAt = wire.generated_at.orEmpty(),
            tiles = wire.tiles.orEmpty().map {
                BridgeTile(it.id.orEmpty(), it.label.orEmpty(), it.state.orEmpty(), it.value, it.detail.orEmpty(), it.help.orEmpty(), it.reason)
            },
            cards = cards,
            cardsTotal = wire.cards_total ?: cards.size,
            cardCap = wire.card_cap ?: cards.size,
            rowCap = wire.row_cap ?: 0,
            sources = wire.sources.orEmpty().mapValues { BridgeSource(it.value.status.orEmpty(), it.value.error) },
            stale = wire.stale ?: false,
        )
    }
}

@kotlinx.serialization.Serializable
private data class WireBotTemplate(
    val name: String? = null,
    val description: String? = null,
    val version: Int? = null,
    val builtin: Boolean? = null,
    val shadows_builtin: Boolean? = null,
)

@kotlinx.serialization.Serializable
private data class WireBotLoadout(
    val id: String? = null,
    val name: String? = null,
    val built_in: Boolean? = null,
    val agent: String? = null,
)

@kotlinx.serialization.Serializable
private data class WireBots(
    val templates: List<WireBotTemplate>? = null,
    val loadouts: List<WireBotLoadout>? = null,
    val loadouts_error: String? = null,
)

/** Decodes a raw GET /api/bots body. Null lists and missing fields degrade to empty. */
object BotsDecoder {
    fun decode(raw: String): app.commandem.android.model.BotsResponse {
        val wire = lenientApiJson.decodeFromString(WireBots.serializer(), raw)
        return app.commandem.android.model.BotsResponse(
            templates = wire.templates.orEmpty().map {
                app.commandem.android.model.BotTemplate(
                    it.name.orEmpty(), it.description.orEmpty(), it.version ?: 0,
                    it.builtin ?: false, it.shadows_builtin ?: false,
                )
            },
            loadouts = wire.loadouts.orEmpty().map {
                app.commandem.android.model.BotLoadout(it.id.orEmpty(), it.name.orEmpty(), it.built_in ?: false, it.agent.orEmpty())
            },
            loadoutsError = wire.loadouts_error?.takeIf { it.isNotBlank() },
        )
    }
}
