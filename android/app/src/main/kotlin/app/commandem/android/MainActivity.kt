package app.commandem.android

import android.content.Intent
import android.os.Bundle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.material3.Surface
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.fragment.app.FragmentActivity
import app.commandem.android.data.DemoCommandemApi
import app.commandem.android.data.FixtureStatusRepository
import app.commandem.android.data.GmsPairingScanner
import app.commandem.android.data.IncomingPairingLink
import app.commandem.android.data.KeystoreCredentialStore
import app.commandem.android.data.OwnerCheck
import app.commandem.android.data.OwnerGate
import app.commandem.android.data.PairingIntent
import app.commandem.android.data.SharedPreferencesAccessStore
import app.commandem.android.ui.CommandemNavHost
import app.commandem.android.ui.adaptive.rememberAppWindowSizeClass
import app.commandem.android.ui.adaptive.rememberFoldPosture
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
 * The setup screen can also open an offline, read-only sample using
 * [FixtureStatusRepository]. It leaves the saved server unchanged.
 *
 * Foldable/adaptive layout (owner, 2026-10-21): [rememberAppWindowSizeClass]
 * and [rememberFoldPosture] (ui/adaptive/WindowState.kt) are computed
 * HERE, once, off this Activity, and threaded down through
 * [CommandemNavHost] -- so every screen that needs to know "how much
 * room do I have" / "is this device folded tabletop right now" reads the
 * same live values rather than each re-deriving them. See the
 * `android:configChanges` entry on this Activity in AndroidManifest.xml
 * for why a fold/unfold recomputes these without tearing the whole
 * composition (and its in-memory state) down.
 *
 * A FragmentActivity (still a ComponentActivity) because BiometricPrompt
 * needs one. The owner check ([OwnerCheck]) lives for the process; this
 * Activity tells it when the app leaves and returns to the foreground so
 * the unlock window can close after 10 minutes in the background.
 */
class MainActivity : FragmentActivity() {
    private var incomingLink by mutableStateOf<IncomingPairingLink?>(null)

    private fun readPairingLink(intent: Intent?) {
        PairingIntent.linkFrom(intent?.action, intent?.dataString)?.let {
            incomingLink = IncomingPairingLink(it)
        }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        readPairingLink(intent)
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        readPairingLink(intent)
        val credentialStore = KeystoreCredentialStore(applicationContext)
        val accessStore = SharedPreferencesAccessStore(applicationContext)
        OwnerCheck.attach(this)
        val ownerGate = OwnerGate(accessStore, OwnerCheck.session)
        setContent {
            CommandemTheme {
                Surface(modifier = Modifier.fillMaxSize()) {
                    CommandemNavHost(
                        credentialStore = credentialStore,
                        windowSizeClass = rememberAppWindowSizeClass(this),
                        foldPosture = rememberFoldPosture(this),
                        accessModeStore = accessStore,
                        ownerGate = ownerGate,
                        scanner = GmsPairingScanner(this),
                        pairingLink = incomingLink,
                        demoApiFactory = { DemoCommandemApi(FixtureStatusRepository(applicationContext)::load) },
                    )
                }
            }
        }
    }

    override fun onStart() {
        super.onStart()
        OwnerCheck.session.onForegrounded()
    }

    override fun onStop() {
        super.onStop()
        // A rotation or fold that recreates the Activity is not the app
        // leaving the foreground.
        if (!isChangingConfigurations) OwnerCheck.session.onBackgrounded()
    }

    override fun onDestroy() {
        OwnerCheck.detach(this)
        super.onDestroy()
    }
}
