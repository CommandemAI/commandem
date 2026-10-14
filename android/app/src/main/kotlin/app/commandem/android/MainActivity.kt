package app.commandem.android

import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.material3.Surface
import androidx.compose.ui.Modifier
import app.commandem.android.data.KeystoreCredentialStore
import app.commandem.android.ui.CommandemNavHost
import app.commandem.android.ui.theme.CommandemTheme

/**
 * P1 entry point: Setup (first run) or Home (status), with Inbox, Queue
 * and a project's detail reachable from there -- see ui/
 * CommandemNavHost.kt for the full graph and android/README.md for scope.
 *
 * [KeystoreCredentialStore] decides which screen the app opens to: a
 * saved [app.commandem.android.data.Connection] (server URL + bearer
 * token, AES-256-GCM-encrypted under an Android Keystore key -- see that
 * class) means Home; none means Setup.
 *
 * P0's fixture-only `StatusHost`/`FixtureStatusRepository` path is
 * retired from this entry point (the real network client replaces it);
 * `FixtureStatusRepository` itself is left in place as the seam a future
 * demo mode (mirroring the iOS app's `demo` toggle) would reuse, not yet
 * wired to anything.
 */
class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        val credentialStore = KeystoreCredentialStore(applicationContext)
        setContent {
            CommandemTheme {
                Surface(modifier = Modifier.fillMaxSize()) {
                    CommandemNavHost(credentialStore = credentialStore)
                }
            }
        }
    }
}
