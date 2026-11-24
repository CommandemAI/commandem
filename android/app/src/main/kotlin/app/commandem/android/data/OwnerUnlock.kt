package app.commandem.android.data

import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow

/** The outcome of one biometric or screen-lock check. */
sealed interface OwnerAuthResult {
    data object Success : OwnerAuthResult
    data class Failed(val message: String) : OwnerAuthResult
    data object Canceled : OwnerAuthResult
}

/**
 * Asks the person holding the phone to prove it is theirs. The app's
 * implementation is BiometricPrompt with the screen lock as fallback
 * (BiometricOwnerAuthenticator); JVM tests pass a fake that answers
 * success, failure or cancel.
 */
fun interface OwnerAuthenticator {
    suspend fun authenticate(reason: String): OwnerAuthResult
}

/**
 * The unlock window: one successful check covers every later request until
 * the app has been in the background for more than [backgroundTimeoutMs],
 * the device locks, the owner taps Lock now, or the process restarts (the
 * state is memory only, so a new process starts locked).
 *
 * Time in the foreground never closes the window. [now] is a monotonic
 * clock in milliseconds. Call from the main thread.
 */
class OwnerUnlockSession(
    private val authenticator: OwnerAuthenticator,
    private val now: () -> Long,
    private val backgroundTimeoutMs: Long = DEFAULT_BACKGROUND_TIMEOUT_MS,
) {
    private val state = MutableStateFlow(false)
    private var backgroundedAt: Long? = null

    /** True while the window is open. Drives the "Unlocked for this session" row. */
    val unlocked: StateFlow<Boolean> = state

    /** Returns Success at once inside the window; otherwise runs one check. */
    suspend fun ensureUnlocked(reason: String): OwnerAuthResult {
        expireIfBackgroundedTooLong()
        if (state.value) return OwnerAuthResult.Success
        return checkNow(reason)
    }

    /** Always runs a check, even inside the window. Success opens the window. */
    suspend fun checkNow(reason: String): OwnerAuthResult {
        val result = authenticator.authenticate(reason)
        if (result is OwnerAuthResult.Success) state.value = true
        return result
    }

    fun onBackgrounded() {
        if (backgroundedAt == null) backgroundedAt = now()
    }

    fun onForegrounded() {
        expireIfBackgroundedTooLong()
        backgroundedAt = null
    }

    fun onDeviceLocked() = lockNow()

    fun lockNow() {
        state.value = false
    }

    private fun expireIfBackgroundedTooLong() {
        val since = backgroundedAt ?: return
        if (now() - since > backgroundTimeoutMs) state.value = false
    }

    companion object {
        const val DEFAULT_BACKGROUND_TIMEOUT_MS = 10L * 60L * 1000L
    }
}

/** Where the Security setting is kept. Off until the owner turns it on. */
interface SecuritySettingsStore {
    fun requireOwnerCheck(): Boolean
    fun setRequireOwnerCheck(required: Boolean)
}

class InMemorySecuritySettingsStore(private var required: Boolean = false) : SecuritySettingsStore {
    override fun requireOwnerCheck(): Boolean = required
    override fun setRequireOwnerCheck(required: Boolean) { this.required = required }
}

/**
 * The Security setting "Require biometrics or screen lock for Full access
 * and remembered approvals" (owner decision 2026-11-24, off by default),
 * in front of the [session] unlock window.
 *
 * Off: [authorize] succeeds without a prompt. On: [authorize] is the unlock
 * window. Turning the setting on needs no check; turning it off needs one
 * fresh successful check, so someone holding an unlocked phone cannot
 * remove the protection during an open window.
 */
class OwnerGate(private val settings: SecuritySettingsStore, val session: OwnerUnlockSession) {
    private val state = MutableStateFlow(settings.requireOwnerCheck())

    val required: StateFlow<Boolean> = state

    suspend fun authorize(reason: String): OwnerAuthResult =
        if (state.value) session.ensureUnlocked(reason) else OwnerAuthResult.Success

    suspend fun setRequired(on: Boolean, reason: String): OwnerAuthResult {
        if (on == state.value) return OwnerAuthResult.Success
        if (!on) {
            val result = session.checkNow(reason)
            if (result !is OwnerAuthResult.Success) return result
        }
        // Either direction ends the window: turning the check on starts locked.
        session.lockNow()
        settings.setRequireOwnerCheck(on)
        state.value = on
        return OwnerAuthResult.Success
    }
}

/**
 * The scopes an Allow can be remembered for, with the Mac's labels
 * (ApprovalsInbox.swift's "Always allow" menu). A blank scope is allow once.
 */
object ApprovalScopes {
    val remembered: List<String> = listOf("session", "project", "global")

    fun label(scope: String): String = when (scope) {
        "session" -> "This session"
        "project" -> "This project"
        "global" -> "All projects"
        else -> "Once"
    }
}

/**
 * Sends one approval decision. Allow once and Deny go straight out. A
 * remembered scope is a standing grant, so it passes [gate] first and is
 * not sent unless that succeeds. Returns the gate's answer; network errors
 * throw as [CommandemApi.approvalDecision] does.
 */
suspend fun decideApproval(
    api: CommandemApi,
    gate: OwnerGate,
    id: String,
    decision: String,
    scope: String = "",
): OwnerAuthResult {
    if (scope.isNotBlank()) {
        if (decision != "allow" || scope !in ApprovalScopes.remembered) {
            return OwnerAuthResult.Failed("That approval scope is not available.")
        }
        val result = gate.authorize("Confirm it is you to remember this approval")
        if (result !is OwnerAuthResult.Success) return result
    }
    api.approvalDecision(id = id, decision = decision, scope = scope)
    return OwnerAuthResult.Success
}
