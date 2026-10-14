package app.commandem.android.data

import android.content.Context
import app.commandem.android.model.StatusResponse

/**
 * The seam the later versioned-contract Mission swaps: today it reads the
 * checked-in fixture; a future change points the same interface at a real
 * `GET /api/status` call (and generated Kotlin client types) without the
 * UI layer -- [app.commandem.android.ui.StatusScreen] -- changing at all.
 */
interface StatusRepository {
    suspend fun load(): StatusResponse
}

/**
 * Reads the same checked-in JSON fixture the instrumented UI test
 * screenshots against (`assets/fixtures/status_sample.json`), shaped
 * exactly like a real `GET /api/status` response (see android/README.md).
 *
 * P0 has no network client yet -- scope is docs/design-client-
 * architecture.md's "P0 toolchain... project skeleton... status" -- so
 * this is the only [StatusRepository] implementation for now.
 */
class FixtureStatusRepository(
    private val context: Context,
    private val assetPath: String = "fixtures/status_sample.json",
) : StatusRepository {
    override suspend fun load(): StatusResponse {
        val raw = context.assets.open(assetPath).bufferedReader().use { it.readText() }
        return StatusDecoder.decode(raw)
    }
}
