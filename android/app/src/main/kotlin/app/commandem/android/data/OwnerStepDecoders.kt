package app.commandem.android.data

import app.commandem.android.model.AdmiralLane
import app.commandem.android.model.OwnerStep
import app.commandem.android.model.OwnerStepActionResult
import app.commandem.android.model.OwnerStepsResponse
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject

// Owner steps and the Admiral (Mission m-5ff993a5). These wire shapes mirror
// internal/contract/owner_steps.go and admiral.go. They are hand-written here
// because the Kotlin generator has no schema for them yet; the shapes are small
// and every field is optional so an older or newer server never breaks a read.

@Serializable
internal data class WireOwnerStep(
    val id: String? = null,
    val project: String? = null,
    val mission_title: String? = null,
    val title: String? = null,
    val note: String? = null,
    val options: List<String>? = null,
    val options_hash: String? = null,
    val kind: String? = null,
    val status: String? = null,
    val age: String? = null,
    val asked_by: String? = null,
)

@Serializable
internal data class WireOwnerStepAction(
    val ok: Boolean? = null,
    val id: String? = null,
    val recorded: Boolean? = null,
    val closed: Boolean? = null,
    val relay: String? = null,
    val error: String? = null,
)

@Serializable
internal data class WireAdmiralLane(
    val registered: Boolean? = null,
    val live: Boolean? = null,
    val busy: Boolean? = null,
    val session_id: String? = null,
    val project: String? = null,
)

@Serializable
internal data class WireAdmiralSay(
    val ok: Boolean? = null,
    val id: String? = null,
    val error: String? = null,
)

@Serializable
internal data class WireOwnerStepAnswerRequest(val id: String, val option_index: Int, val options_hash: String)

@Serializable
internal data class WireOwnerStepDoneRequest(val id: String)

@Serializable
internal data class WireAdmiralSayRequest(val text: String)

object OwnerStepsDecoder {
    fun decode(raw: String): OwnerStepsResponse {
        // One malformed step drops only that row, like every other list read.
        val root: JsonObject = parseLenientRoot(raw)
        val rows = (root["steps"] as? JsonArray).orEmpty().mapNotNull { element ->
            try {
                lenientApiJson.decodeFromJsonElement(WireOwnerStep.serializer(), element)
            } catch (_: Exception) {
                null
            }
        }
        val steps = rows.filter { !it.id.isNullOrBlank() }.map {
            OwnerStep(
                id = it.id.orEmpty(),
                project = it.project.orEmpty(),
                missionTitle = it.mission_title?.takeIf { t -> t.isNotBlank() },
                title = it.title.orEmpty(),
                note = it.note.orEmpty(),
                options = it.options.orEmpty(),
                optionsHash = it.options_hash.orEmpty(),
                kind = it.kind.orEmpty(),
                status = it.status.orEmpty(),
                age = it.age?.takeIf { a -> a.isNotBlank() },
                askedBy = it.asked_by?.takeIf { a -> a.isNotBlank() },
            )
        }
        val count = (root["count"] as? kotlinx.serialization.json.JsonPrimitive)?.content?.toIntOrNull()
        val awaiting = (root["awaiting"] as? kotlinx.serialization.json.JsonPrimitive)?.content?.toIntOrNull()
        val nextId = (root["next_id"] as? kotlinx.serialization.json.JsonPrimitive)?.content?.takeIf { it.isNotBlank() }
        return OwnerStepsResponse(count ?: steps.size, awaiting ?: steps.size, nextId, steps)
    }

    fun decodeAction(raw: String): OwnerStepActionResult {
        val wire = try {
            lenientApiJson.decodeFromString(WireOwnerStepAction.serializer(), raw)
        } catch (_: Exception) {
            throw ApiException("Unexpected response from the server.")
        }
        if (wire.ok != true) {
            throw ApiException(wire.error?.takeIf { it.isNotBlank() } ?: "The server did not accept that.")
        }
        return OwnerStepActionResult(
            id = wire.id.orEmpty(),
            recorded = wire.recorded == true,
            closed = wire.closed == true,
            relay = wire.relay?.takeIf { it.isNotBlank() },
        )
    }
}

object AdmiralDecoder {
    fun decodeLane(raw: String): AdmiralLane {
        val wire = lenientApiJson.decodeFromString(WireAdmiralLane.serializer(), raw)
        return AdmiralLane(
            registered = wire.registered == true,
            live = wire.live == true,
            busy = wire.busy == true,
            sessionId = wire.session_id?.takeIf { it.isNotBlank() },
            project = wire.project?.takeIf { it.isNotBlank() },
        )
    }

    /** The staged note's id; the text is never echoed back. */
    fun decodeSay(raw: String): String {
        val wire = try {
            lenientApiJson.decodeFromString(WireAdmiralSay.serializer(), raw)
        } catch (_: Exception) {
            throw ApiException("Unexpected response from the server.")
        }
        if (wire.ok != true) {
            throw ApiException(wire.error?.takeIf { it.isNotBlank() } ?: "The Admiral did not take that note.")
        }
        return wire.id.orEmpty()
    }
}

/**
 * Chips for a decision step. The words come from the note's fenced
 * options block (the same block chat uses); when the note has none, the
 * server's own option list stands in. A task step has no chips: it is
 * marked Done instead. The answer always goes by the server's index, so a
 * chip's position must match the server's options.
 */
data class OwnerStepChips(val multi: Boolean, val options: List<String>)

object OwnerStepChoice {
    fun chips(step: app.commandem.android.model.OwnerStep): OwnerStepChips? {
        if (step.kind == "task") return null
        val block = parseOptionsBlock(step.note)
        return when {
            step.options.isNotEmpty() -> OwnerStepChips(multi = block?.multi == true, options = step.options)
            block != null -> OwnerStepChips(multi = block.multi, options = block.options)
            else -> null
        }
    }

    /** The note's prose without the machine-readable block. */
    fun prose(step: app.commandem.android.model.OwnerStep): String = stripOptionsBlock(step.note).trim()
}

/** Plain words for what happened to a recorded answer; ids and relay codes never reach the screen. */
object OwnerStepOutcome {
    fun answered(result: app.commandem.android.model.OwnerStepActionResult): String = when (result.relay) {
        "delivered" -> "Answer saved and sent to the agent."
        "staged" -> "Answer saved. It will reach the agent shortly."
        "failed", "gave_up" -> "Answer saved, but it could not reach the agent."
        else -> "Answer saved."
    }

    const val DONE = "Marked done."
}
