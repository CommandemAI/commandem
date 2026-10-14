package app.commandem.android.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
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
import kotlinx.coroutines.launch

/**
 * First-run (and re-auth) config: a server URL and its bearer token, the
 * manual-entry flow ios/Sources/SetupView.swift calls its "Advanced:
 * manual token" fallback -- this client's ONLY flow for P1 (no QR/scan-
 * to-pair yet; deferred, see android/README.md).
 *
 * [testConnection] validates the candidate by calling `GET /api/status`
 * with it (mirroring `CommandemAPI.connect(url:token:)`'s "validate before
 * saving" contract) rather than this screen guessing whether the
 * credentials are good; a rejection surfaces the server's own message
 * (wrong token -> 401, dispatch-disabled is irrelevant here since this is
 * a read-only call).
 */
@Composable
fun SetupScreen(
    modifier: Modifier = Modifier,
    testConnection: suspend (Connection) -> Unit,
    onConnected: (Connection) -> Unit,
) {
    var url by remember { mutableStateOf("") }
    var token by remember { mutableStateOf("") }
    var testing by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()

    Scaffold(modifier = modifier) { padding ->
        Column(
            modifier = Modifier
                .padding(padding)
                .fillMaxSize()
                .padding(24.dp)
                .testTag("setup.screen"),
            verticalArrangement = Arrangement.spacedBy(16.dp),
        ) {
            Text(text = "Commandem", style = MaterialTheme.typography.headlineSmall)
            Text(
                text = "Point this at a `commandem web` server and its bearer token.",
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            OutlinedTextField(
                value = url,
                onValueChange = { url = it; error = null },
                label = { Text("Server URL") },
                placeholder = { Text("http://100.x.y.z:7375") },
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
                            error = e.message ?: "Could not connect."
                        } catch (e: Exception) {
                            testing = false
                            error = e.message ?: "Could not connect."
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
        }
    }
}
