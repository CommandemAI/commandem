package app.commandem.android.model

import java.time.Instant

/** The per-device token minted by POST /api/pair, ready to [CredentialStore.save]. */
data class PairResult(
    val token: String,
    val name: String,
    val scope: String,
    val allowDispatch: Boolean,
)

/** One entry in GET /api/pair/devices' read-only roster. Never carries a token. */
data class PairedDevice(
    val name: String,
    val created: Instant?,
    val lastSeen: Instant?,
    val scope: String,
)

/** Domain-level decode of a GET /api/pair/devices response. */
data class PairDevicesResponse(val schemaVersion: Int, val devices: List<PairedDevice>)
