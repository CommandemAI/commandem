package app.commandem.android.data

import app.commandem.android.contract.pair_devices.Device as WirePairedDevice
import app.commandem.android.contract.pair_devices.PairDevices as WirePairDevices
import app.commandem.android.contract.pair_response.PairResponse as WirePairResponse
import app.commandem.android.model.PairDevicesResponse
import app.commandem.android.model.PairResult
import app.commandem.android.model.PairedDevice

/**
 * Decodes POST /api/pair and GET /api/pair/devices through the GENERATED
 * API-contract types (app.commandem.android.contract.{pair_response,
 * pair_devices}), per [SessionsDecoder]'s doc comment.
 */
object PairResponseDecoder {
    fun decode(raw: String): PairResult {
        val wire = lenientApiJson.decodeFromString(WirePairResponse.serializer(), raw)
        // Generated fields are nullable for compatibility, but a successful
        // code exchange cannot configure a connection without a credential.
        // Preserve the opaque token exactly; validation must not trim it.
        val token = wire.token?.takeIf { it.isNotBlank() }
            ?: throw IllegalArgumentException("Pairing response did not contain a token.")
        return PairResult(
            token = token,
            name = wire.name.orEmpty(),
            scope = wire.scope.orEmpty(),
            allowDispatch = wire.allowDispatch ?: false,
        )
    }
}

object PairDevicesDecoder {
    fun decode(raw: String): PairDevicesResponse {
        val wire = lenientApiJson.decodeFromString(WirePairDevices.serializer(), raw)
        return PairDevicesResponse(
            schemaVersion = wire.schemaVersion?.toInt() ?: 0,
            devices = (wire.devices ?: emptyList()).map { it.toDomain() },
        )
    }

    private fun WirePairedDevice.toDomain() = PairedDevice(
        name = name.orEmpty(),
        created = parseGoInstant(created),
        lastSeen = parseGoInstant(lastSeen),
        scope = scope.orEmpty(),
    )
}
