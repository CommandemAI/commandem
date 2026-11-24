package app.commandem.android.data

import java.net.URLEncoder

/** Where each chat's Access mode is kept. */
interface AccessModeStore {
    fun load(chatKey: String): String?
    fun save(chatKey: String, mode: String)
}

class InMemoryAccessModeStore : AccessModeStore {
    private val modes = mutableMapOf<String, String>()
    override fun load(chatKey: String): String? = modes[chatKey]
    override fun save(chatKey: String, mode: String) { modes[chatKey] = mode }
}

sealed interface AccessSwitchResult {
    data class Applied(val mode: String) : AccessSwitchResult
    /** The mode did not change; [reason] is shown to the owner. */
    data class Refused(val reason: String) : AccessSwitchResult
    /** The owner dismissed the check; the mode did not change. */
    data object Canceled : AccessSwitchResult
}

/** One chat's storage key. Both parts are encoded so neither can forge the other. */
fun accessChatKey(project: String, sessionId: String): String =
    "${URLEncoder.encode(project, "UTF-8")}/${URLEncoder.encode(sessionId, "UTF-8")}"

/**
 * One chat's Access mode: loads the saved mode, switches it under the
 * agent's rules and the owner check, and saves each change.
 *
 * [mode] is what the chat sends as `mode` on every POST /api/chat. A chat
 * the server has not named yet ([sessionId] null) keeps its mode in memory
 * only, so one new chat's choice never becomes the next new chat's
 * default; [bindSession] saves it once the server assigns an id.
 *
 * Switching to Full passes [gate] first. A failed or canceled check
 * leaves the mode as it was. A mode already saved as Full stays Full
 * across a restart: the check guards the switch, not each message.
 */
class ChatAccessController(
    val agent: String,
    private val project: String,
    sessionId: String?,
    private val store: AccessModeStore,
    private val gate: OwnerGate,
) {
    private var chatKey: String? = sessionId?.let { accessChatKey(project, it) }

    var mode: String = AccessModes.effective(chatKey?.let(store::load), agent)
        private set

    suspend fun select(requested: String): AccessSwitchResult {
        AccessModes.unavailableReason(requested, agent)?.let { return AccessSwitchResult.Refused(it) }
        if (!AccessModes.selectable(requested, agent)) {
            return AccessSwitchResult.Refused("That access mode is not available for this agent.")
        }
        if (requested == mode) return AccessSwitchResult.Applied(mode)
        if (requested == AccessModes.FULL) {
            when (val result = gate.authorize("Confirm it is you to switch to Full")) {
                is OwnerAuthResult.Success -> Unit
                is OwnerAuthResult.Failed -> return AccessSwitchResult.Refused(result.message)
                is OwnerAuthResult.Canceled -> return AccessSwitchResult.Canceled
            }
        }
        mode = requested
        chatKey?.let { store.save(it, requested) }
        return AccessSwitchResult.Applied(requested)
    }

    /** The server named this chat: save its mode under the new id. */
    fun bindSession(sessionId: String) {
        val key = accessChatKey(project, sessionId)
        chatKey = key
        store.save(key, mode)
    }
}
