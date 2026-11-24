package app.commandem.android.data

import android.content.Context
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import java.security.KeyStore
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

/**
 * One saved server: a base URL and its bearer token.
 *
 * Mirrors the iOS app's single-profile credential shape (ios/Sources/
 * Keychain.swift stores one `commandem.bearer` account per Mac). P1 scope
 * is one server, not iOS's later multi-profile `ConnectionProfiles.swift` --
 * see android/README.md's P1 note.
 *
 * [pin] is the paired Mac's certificate pin (`sha256/<base64>`), saved so
 * every later https request checks the same key. Null for a connection
 * paired without one (plain http over Tailscale, or an older pairing).
 */
data class Connection(val baseUrl: String, val token: String, val pin: String? = null)

/** The seam SetupScreen/HomeViewModel read and write; swappable for a test fake. */
interface CredentialStore {
    fun load(): Connection?
    fun save(connection: Connection)
    fun clear()
}

/**
 * Encrypts the saved [Connection] with an AES-256-GCM key that never leaves
 * the Android Keystore (the StrongBox/TEE-backed hardware keystore on
 * devices that have one, software-backed otherwise -- the OS decides, this
 * code does not need to know which), and stores only the resulting
 * ciphertext in a private `SharedPreferences` file.
 *
 * Deliberately NOT `androidx.security.crypto.EncryptedSharedPreferences`:
 * that Jetpack Security library has sat in alpha for years with Google's
 * own release notes now steering new code away from it, and the Keystore +
 * `Cipher` APIs this class uses are stable, first-party Android SDK surface
 * -- no new Gradle dependency, consistent with this project's "stdlib/
 * platform first, add a dep only when the platform genuinely doesn't fit"
 * doctrine (see the root CLAUDE.md's "Dependencies" section and this
 * module's own kotlinx.serialization note in android/README.md).
 *
 * The AndroidKeyStore provider only exists on a real device/emulator, so
 * this class is exercised by the instrumented test suite, not a JVM unit
 * test (mirrors the existing split: StatusDecoderTest is JVM-only,
 * StatusScreenTest is instrumented).
 */
class KeystoreCredentialStore(
    context: Context,
    private val prefsName: String = "commandem_secure_prefs",
    private val keyAlias: String = "commandem_credentials_key",
) : CredentialStore {
    private val appContext = context.applicationContext
    private val prefs by lazy {
        appContext.getSharedPreferences(prefsName, Context.MODE_PRIVATE)
    }

    override fun load(): Connection? {
        val encodedURL = prefs.getString(KEY_URL, null) ?: return null
        val encodedToken = prefs.getString(KEY_TOKEN, null) ?: return null
        val url = decrypt(encodedURL) ?: return null
        val token = decrypt(encodedToken) ?: return null
        // A stored pin that no longer decrypts must not read back as "no
        // pin": that would silently drop the certificate check.
        val encodedPin = prefs.getString(KEY_PIN, null)
        val pin = if (encodedPin == null) null else decrypt(encodedPin) ?: return null
        return Connection(baseUrl = url, token = token, pin = pin)
    }

    override fun save(connection: Connection) {
        prefs.edit()
            .putString(KEY_URL, encrypt(connection.baseUrl))
            .putString(KEY_TOKEN, encrypt(connection.token))
            .apply {
                val pin = connection.pin
                if (pin.isNullOrBlank()) remove(KEY_PIN) else putString(KEY_PIN, encrypt(pin))
            }
            .apply()
    }

    override fun clear() {
        prefs.edit().remove(KEY_URL).remove(KEY_TOKEN).remove(KEY_PIN).apply()
    }

    private fun secretKey(): SecretKey {
        val keyStore = KeyStore.getInstance(ANDROID_KEYSTORE).apply { load(null) }
        (keyStore.getKey(keyAlias, null) as? SecretKey)?.let { return it }
        val generator = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, ANDROID_KEYSTORE)
        val spec = KeyGenParameterSpec.Builder(
            keyAlias,
            KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT,
        )
            .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
            .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
            .setKeySize(256)
            .build()
        generator.init(spec)
        return generator.generateKey()
    }

    // Stored as base64(iv) + "." + base64(ciphertext) so the per-encryption
    // random IV (required for GCM; reusing an IV with the same key breaks
    // its confidentiality guarantee) travels with the value it decrypts.
    private fun encrypt(plaintext: String): String {
        val cipher = Cipher.getInstance(TRANSFORMATION)
        cipher.init(Cipher.ENCRYPT_MODE, secretKey())
        val ciphertext = cipher.doFinal(plaintext.toByteArray(Charsets.UTF_8))
        val iv = Base64.encodeToString(cipher.iv, Base64.NO_WRAP)
        val body = Base64.encodeToString(ciphertext, Base64.NO_WRAP)
        return "$iv.$body"
    }

    private fun decrypt(stored: String): String? {
        val parts = stored.split(".", limit = 2)
        if (parts.size != 2) return null
        return try {
            val iv = Base64.decode(parts[0], Base64.NO_WRAP)
            val ciphertext = Base64.decode(parts[1], Base64.NO_WRAP)
            val cipher = Cipher.getInstance(TRANSFORMATION)
            cipher.init(Cipher.DECRYPT_MODE, secretKey(), GCMParameterSpec(GCM_TAG_BITS, iv))
            String(cipher.doFinal(ciphertext), Charsets.UTF_8)
        } catch (_: Exception) {
            // A key rotated out from under stored ciphertext (e.g. the
            // Keystore entry was wiped by a factory-reset-protection event)
            // must read back as "not configured", never crash the app on
            // launch -- the same "never silently corrupt, degrade instead"
            // contract CLAUDE.md's "Contract resilience" section documents
            // for every other commandem state store.
            null
        }
    }

    private companion object {
        const val ANDROID_KEYSTORE = "AndroidKeyStore"
        const val TRANSFORMATION = "AES/GCM/NoPadding"
        const val GCM_TAG_BITS = 128
        const val KEY_URL = "connection_url"
        const val KEY_TOKEN = "connection_token"
        const val KEY_PIN = "connection_pin"
    }
}
