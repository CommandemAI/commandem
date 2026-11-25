package app.commandem.android.data

import android.content.Context
import app.commandem.android.model.StatusResponse
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/**
 * Fixture-loading seam for the deterministic preview and its UI checks.
 * Live screens use [CommandemApi] and the canonical generated payloads.
 */
interface StatusRepository {
    suspend fun load(): StatusResponse
}

/**
 * Reads the same checked-in JSON fixture the instrumented UI test
 * screenshots against (`assets/fixtures/status_sample.json`), shaped
 * exactly like a real `GET /api/status` response (see android/README.md).
 *
 * This loader does no network I/O; it remains useful alongside the live
 * client for scripted UI verification without a server or credentials.
 */
class FixtureStatusRepository(
    private val context: Context,
    private val assetPath: String = "fixtures/status_sample.json",
) : StatusRepository {
    override suspend fun load(): StatusResponse = withContext(Dispatchers.IO) {
        val raw = context.assets.open(assetPath).bufferedReader().use { it.readText() }
        StatusDecoder.decode(raw)
    }
}
