package app.commandem.android.ui

import android.os.Build
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import app.commandem.android.data.ApiException
import app.commandem.android.data.Connection
import app.commandem.android.data.IncomingPairingLink
import app.commandem.android.data.PairingPayload
import app.commandem.android.data.PairingScanner
import app.commandem.android.data.SpkiPin
import app.commandem.android.model.PairResult
import kotlinx.coroutines.launch

/**
 * First-run (and re-auth) config. The PRIMARY path is a one-time pairing
 * code (`commandem pair`'s "Manual entry: URL + Code" fallback -- the
 * SAME code a scanned QR encodes, typed instead of scanned; "Scan QR"
 * reads it through [scanner] when one is supplied). "Advanced: manual
 * token" is the fallback [testConnection] flow P1 shipped, kept for a
 * static `--token-file` token (`commandem web`'s own token, not a paired
 * device's).
 *
 * [testConnection] validates the manual-token candidate by calling
 * `GET /api/status` with it (mirroring `CommandemAPI.connect(url:token:)`'s
 * "validate before saving" contract); [pair] exchanges a one-time code for
 * a per-device token via `POST /api/pair` (unauthenticated by design --
 * the code IS the credential, so there is nothing to pre-validate).
 */
@Composable
fun SetupScreen(
    modifier: Modifier = Modifier,
    testConnection: suspend (Connection) -> Unit,
    pair: suspend (baseUrl: String, code: String, name: String, pin: String?) -> PairResult = { _, _, _, _ ->
        error("pair not wired")
    },
    onConnected: (Connection) -> Unit,
    onTryDemo: (() -> Unit)? = null,
    scanner: PairingScanner? = null,
    pairingLink: IncomingPairingLink? = null,
) {
    var pairUrl by remember { mutableStateOf("") }
    var pairCode by remember { mutableStateOf("") }
    var pairPin by remember { mutableStateOf("") }
    var pairing by remember { mutableStateOf(false) }
    var pairError by remember { mutableStateOf<String?>(null) }

    var url by remember { mutableStateOf("") }
    var token by remember { mutableStateOf("") }
    var testing by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()

    fun startPair(baseUrl: String, code: String, enteredPin: String) {
        pairError = null
        pairing = true
        scope.launch {
            try {
                // Canonical form, or a clear error for a pin
                // that was mistyped. Never "no pin" by accident.
                val pin = SpkiPin.normalize(enteredPin)
                val result = pair(baseUrl, code, deviceDisplayName(), pin)
                pairing = false
                onConnected(Connection(baseUrl = baseUrl, token = result.token, pin = pin))
            } catch (e: ApiException) {
                pairing = false
                pairError = ReadFailure.reason(e, "Could not pair.", pairing = true)
            } catch (e: Exception) {
                pairing = false
                pairError = ReadFailure.reason(e, "Could not pair.", pairing = true)
            }
        }
    }

    // A pairing link opened from outside the app (a commandem:// link or a
    // pair link) fills the form; the person still taps Pair.
    LaunchedEffect(pairingLink) {
        if (pairingLink != null) {
            pairUrl = pairingLink.payload.url
            pairCode = pairingLink.payload.code
            pairPin = pairingLink.payload.pin.orEmpty()
            pairError = null
        }
    }

    Scaffold(modifier = modifier) { padding ->
        Column(
            modifier = Modifier
                .padding(padding)
                .fillMaxSize()
                .verticalScroll(rememberScrollState())
                .padding(24.dp)
                .testTag("setup.screen"),
            verticalArrangement = Arrangement.spacedBy(16.dp),
        ) {
            Text(text = "Commandem", style = MaterialTheme.typography.headlineSmall)
            if (onTryDemo != null) {
                TextButton(onClick = onTryDemo, enabled = !pairing && !testing) {
                    Text("Try demo")
                }
                Text("Browse sample projects without pairing.", style = MaterialTheme.typography.bodySmall)
            }
            Text(
                text = "Pair this device with a `commandem web` server using a one-time code.",
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            if (scanner != null) {
                Button(
                    enabled = !pairing,
                    onClick = {
                        pairError = null
                        scope.launch {
                            val scanned = try {
                                scanner.scan()
                            } catch (e: Exception) {
                                pairError = "The QR scanner is not available on this device. Enter the code by hand."
                                return@launch
                            }
                            // Cancelled: leave the form as it was.
                            if (scanned == null) return@launch
                            val link = PairingPayload.parse(scanned)
                            if (link == null) {
                                pairError = "That QR is not a Commandem pairing code. Run `commandem pair` on your Mac."
                                return@launch
                            }
                            pairUrl = link.url
                            pairCode = link.code
                            pairPin = link.pin.orEmpty()
                            startPair(link.url, link.code, link.pin.orEmpty())
                        }
                    },
                    modifier = Modifier.fillMaxWidth().testTag("setup.scan"),
                ) { Text("Scan QR") }
            }
            OutlinedTextField(
                value = pairUrl,
                onValueChange = { entered ->
                    // A pasted pairing link fills in the address, the code
                    // and the certificate pin in one step.
                    val link = PairingPayload.parse(entered)
                    if (link != null) {
                        pairUrl = link.url
                        pairCode = link.code
                        pairPin = link.pin.orEmpty()
                    } else {
                        pairUrl = entered
                    }
                    pairError = null
                },
                label = { Text("Server URL or pairing link") },
                placeholder = { Text("https://your-mac:7375") },
                supportingText = { Text("Plain http works only over Tailscale (100.x.y.z).") },
                singleLine = true,
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri),
                modifier = Modifier.fillMaxWidth().testTag("setup.pairUrl"),
            )
            OutlinedTextField(
                value = pairCode,
                onValueChange = { pairCode = it; pairError = null },
                label = { Text("Pairing code") },
                placeholder = { Text("from `commandem pair` on your Mac") },
                singleLine = true,
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                modifier = Modifier.fillMaxWidth().testTag("setup.pairCode"),
            )
            OutlinedTextField(
                value = pairPin,
                onValueChange = { pairPin = it; pairError = null },
                label = { Text("Certificate pin (optional)") },
                placeholder = { Text("sha256/... from `commandem pair`") },
                singleLine = true,
                modifier = Modifier.fillMaxWidth().testTag("setup.pairPin"),
            )
            if (pairError != null) {
                Text(
                    text = pairError!!,
                    color = MaterialTheme.colorScheme.error,
                    style = MaterialTheme.typography.bodySmall,
                    modifier = Modifier.testTag("setup.pairError"),
                )
            }
            Button(
                enabled = !pairing && pairUrl.isNotBlank() && pairCode.isNotBlank(),
                onClick = { startPair(pairUrl.trim(), pairCode.trim(), pairPin) },
                modifier = Modifier.testTag("setup.pair"),
            ) {
                if (pairing) {
                    CircularProgressIndicator(modifier = Modifier.size(18.dp))
                } else {
                    Text("Pair")
                }
            }

            HorizontalDivider(modifier = Modifier.padding(vertical = 8.dp))

            Text(text = "Advanced: manual token", style = MaterialTheme.typography.titleSmall)
            Text(
                text = "Or point this at `commandem web` and paste the static token from your token file.",
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            OutlinedTextField(
                value = url,
                onValueChange = { url = it; error = null },
                label = { Text("Server URL") },
                placeholder = { Text("https://your-mac:7375") },
                singleLine = true,
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri),
                modifier = Modifier.fillMaxWidth().testTag("setup.url"),
            )
            OutlinedTextField(
                value = token,
                onValueChange = { token = it; error = null },
                label = { Text("Bearer token") },
                singleLine = true,
                visualTransformation = PasswordVisualTransformation(),
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password),
                modifier = Modifier.fillMaxWidth().testTag("setup.token"),
            )
            if (error != null) {
                Text(
                    text = error!!,
                    color = MaterialTheme.colorScheme.error,
                    style = MaterialTheme.typography.bodySmall,
                    modifier = Modifier.testTag("setup.error"),
                )
            }
            Button(
                enabled = !testing && url.isNotBlank() && token.isNotBlank(),
                onClick = {
                    error = null
                    testing = true
                    val candidate = Connection(baseUrl = url.trim(), token = token.trim())
                    scope.launch {
                        try {
                            testConnection(candidate)
                            testing = false
                            onConnected(candidate)
                        } catch (e: ApiException) {
                            testing = false
                            error = ReadFailure.reason(e, "Could not connect.", pairing = true)
                        } catch (e: Exception) {
                            testing = false
                            error = ReadFailure.reason(e, "Could not connect.", pairing = true)
                        }
                    }
                },
                modifier = Modifier.testTag("setup.connect"),
            ) {
                if (testing) {
                    CircularProgressIndicator(modifier = Modifier.size(18.dp))
                } else {
                    Text("Connect")
                }
            }
            PrivacyPolicyLink()
        }
    }
}

/**
 * A readable per-device name for the paired-device roster (`commandem pair
 * --list`'s "name" column) -- `Build.MODEL` alone is often a terse SKU
 * ("SM-S911U"); prefixing the manufacturer when it isn't already part of
 * the model string reads closer to a marketing name ("Google Pixel 9"),
 * mirroring what `UIDevice.current.name` gives the iOS app for free.
 */
internal fun deviceDisplayName(): String {
    val manufacturer = Build.MANUFACTURER.orEmpty()
    val model = Build.MODEL.orEmpty()
    if (manufacturer.isBlank()) return model.ifBlank { "Android device" }
    if (model.isBlank()) return manufacturer
    return if (model.startsWith(manufacturer, ignoreCase = true)) model else "$manufacturer $model"
}
