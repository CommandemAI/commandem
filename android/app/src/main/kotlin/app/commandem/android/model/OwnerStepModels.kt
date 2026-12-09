package app.commandem.android.model

/**
 * One open owner step as a paired device sees it (GET /api/steps, Mission
 * m-5ff993a5). [options] and [optionsHash] are the server's own: an answer
 * names an option by its 1-based index plus the hash, never by text.
 */
data class OwnerStep(
    val id: String,
    val project: String,
    val missionTitle: String?,
    val title: String,
    val note: String,
    val options: List<String>,
    val optionsHash: String,
    val kind: String,
    val status: String,
    val age: String?,
    val askedBy: String?,
)

data class OwnerStepsResponse(
    val count: Int,
    val awaiting: Int,
    val nextId: String?,
    val steps: List<OwnerStep>,
)

/** Outcome of an answer or a done: [relay] is one of vocab.json owner_step_relay_statuses. */
data class OwnerStepActionResult(
    val id: String,
    val recorded: Boolean,
    val closed: Boolean,
    val relay: String?,
)

/** GET /api/admiral: where the Admiral lane stands. Never carries transcript text. */
data class AdmiralLane(
    val registered: Boolean,
    val live: Boolean,
    val busy: Boolean,
    val sessionId: String?,
    /** The project whose chat thread holds the Admiral session; null from an older server. */
    val project: String? = null,
)
