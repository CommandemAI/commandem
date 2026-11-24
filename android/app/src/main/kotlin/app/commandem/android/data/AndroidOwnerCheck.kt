package app.commandem.android.data

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.os.Build
import android.os.SystemClock
import androidx.biometric.BiometricManager
import androidx.biometric.BiometricManager.Authenticators.BIOMETRIC_STRONG
import androidx.biometric.BiometricManager.Authenticators.BIOMETRIC_WEAK
import androidx.biometric.BiometricManager.Authenticators.DEVICE_CREDENTIAL
import androidx.biometric.BiometricPrompt
import androidx.core.content.ContextCompat
import androidx.fragment.app.FragmentActivity
import java.lang.ref.WeakReference
import kotlin.coroutines.resume
import kotlinx.coroutines.suspendCancellableCoroutine

/**
 * Per-chat Access modes and the Security setting, in one private
 * SharedPreferences file. The file is excluded from backup and device
 * transfer (res/xml/backup_rules.xml, data_extraction_rules.xml): a
 * restore on another phone must not arrive with a chat already in Full
 * or with a choice about the owner check carried over.
 */
class SharedPreferencesAccessStore(
    context: Context,
    prefsName: String = "commandem_access_prefs",
) : AccessModeStore, SecuritySettingsStore {
    private val prefs = context.applicationContext.getSharedPreferences(prefsName, Context.MODE_PRIVATE)

    override fun load(chatKey: String): String? = prefs.getString(MODE_PREFIX + chatKey, null)

    override fun save(chatKey: String, mode: String) {
        prefs.edit().putString(MODE_PREFIX + chatKey, mode).apply()
    }

    override fun requireOwnerCheck(): Boolean = prefs.getBoolean(REQUIRE_OWNER_CHECK, false)

    override fun setRequireOwnerCheck(required: Boolean) {
        // commit, not apply: the setting must be on disk before the UI shows it.
        prefs.edit().putBoolean(REQUIRE_OWNER_CHECK, required).commit()
    }

    private companion object {
        const val MODE_PREFIX = "mode."
        const val REQUIRE_OWNER_CHECK = "security.requireOwnerCheck"
    }
}

/**
 * BiometricPrompt with the screen lock (PIN, pattern or password) as
 * fallback. From API 30 it accepts a Class 3 biometric or the device
 * credential. On API 26 to 29 androidx.biometric cannot combine
 * BIOMETRIC_STRONG with DEVICE_CREDENTIAL, so it accepts any enrolled
 * biometric or the device credential there.
 *
 * A device with no screen lock at all fails the check with a message; it
 * never passes by default. Call from the main thread.
 */
class BiometricOwnerAuthenticator(private val activity: () -> FragmentActivity?) : OwnerAuthenticator {
    override suspend fun authenticate(reason: String): OwnerAuthResult {
        val host = activity() ?: return OwnerAuthResult.Failed("The screen lock check is not available right now.")
        val allowed = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
            BIOMETRIC_STRONG or DEVICE_CREDENTIAL
        } else {
            BIOMETRIC_WEAK or DEVICE_CREDENTIAL
        }
        if (BiometricManager.from(host).canAuthenticate(allowed) != BiometricManager.BIOMETRIC_SUCCESS) {
            return OwnerAuthResult.Failed("Set a screen lock on this device to use this check.")
        }
        return suspendCancellableCoroutine { continuation ->
            val callback = object : BiometricPrompt.AuthenticationCallback() {
                override fun onAuthenticationSucceeded(result: BiometricPrompt.AuthenticationResult) {
                    if (continuation.isActive) continuation.resume(OwnerAuthResult.Success)
                }

                override fun onAuthenticationError(errorCode: Int, errString: CharSequence) {
                    if (!continuation.isActive) return
                    val canceled = errorCode == BiometricPrompt.ERROR_USER_CANCELED ||
                        errorCode == BiometricPrompt.ERROR_NEGATIVE_BUTTON ||
                        errorCode == BiometricPrompt.ERROR_CANCELED
                    continuation.resume(
                        if (canceled) OwnerAuthResult.Canceled else OwnerAuthResult.Failed(errString.toString()),
                    )
                }
                // onAuthenticationFailed is one rejected attempt; the prompt stays
                // open and ends in success or an error, so it is not a result.
            }
            val prompt = BiometricPrompt(host, ContextCompat.getMainExecutor(host), callback)
            val info = BiometricPrompt.PromptInfo.Builder()
                .setTitle("Confirm it is you")
                .setSubtitle(reason)
                .setAllowedAuthenticators(allowed)
                .build()
            continuation.invokeOnCancellation { prompt.cancelAuthentication() }
            prompt.authenticate(info)
        }
    }
}

/**
 * The process-wide owner check. Held in an object so an Activity
 * recreation keeps the unlock window while a process restart starts
 * locked. The screen turning off is treated as the device locking: that
 * can be earlier than the real lock on a phone with a lock delay, which
 * errs toward asking again.
 */
object OwnerCheck {
    private var activity = WeakReference<FragmentActivity>(null)
    private var screenOffRegistered = false

    val session = OwnerUnlockSession(
        authenticator = BiometricOwnerAuthenticator { activity.get() },
        now = SystemClock::elapsedRealtime,
    )

    fun attach(host: FragmentActivity) {
        activity = WeakReference(host)
        if (screenOffRegistered) return
        screenOffRegistered = true
        val receiver = object : BroadcastReceiver() {
            override fun onReceive(context: Context, intent: Intent) = session.onDeviceLocked()
        }
        ContextCompat.registerReceiver(
            host.applicationContext,
            receiver,
            IntentFilter(Intent.ACTION_SCREEN_OFF),
            ContextCompat.RECEIVER_NOT_EXPORTED,
        )
    }

    fun detach(host: FragmentActivity) {
        if (activity.get() === host) activity = WeakReference(null)
    }
}
