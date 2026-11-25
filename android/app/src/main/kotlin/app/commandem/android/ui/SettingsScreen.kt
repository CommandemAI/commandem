package app.commandem.android.ui

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.unit.dp

/**
 * App settings. One section so far: Security, with the optional owner
 * check before Full access and remembered approvals (off by default).
 * Pure UI; [SettingsScreenHost] owns the gate.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SettingsScreen(
    requireOwnerCheck: Boolean,
    onRequireOwnerCheckChange: (Boolean) -> Unit,
    modifier: Modifier = Modifier,
    error: String? = null,
    sessionUnlocked: Boolean = false,
    onLockNow: () -> Unit = {},
    onBack: () -> Unit = {},
    showPrivacyPolicy: Boolean = true,
) {
    Scaffold(
        modifier = modifier,
        topBar = {
            TopAppBar(
                title = { Text("Settings") },
                navigationIcon = {
                    IconButton(onClick = onBack) {
                        Icon(Icons.AutoMirrored.Filled.ArrowBack, contentDescription = "Back")
                    }
                },
            )
        },
    ) { padding ->
        Column(modifier = Modifier.padding(padding).fillMaxSize().padding(16.dp)) {
            Text("Security", style = MaterialTheme.typography.titleMedium)
            Row(
                verticalAlignment = Alignment.CenterVertically,
                modifier = Modifier.fillMaxWidth().padding(vertical = 8.dp),
            ) {
                Text(
                    text = "Require biometrics or screen lock for Full access and remembered approvals",
                    modifier = Modifier.weight(1f).padding(end = 12.dp),
                )
                Switch(
                    checked = requireOwnerCheck,
                    onCheckedChange = onRequireOwnerCheckChange,
                    modifier = Modifier.testTag("settings.requireOwnerCheck"),
                )
            }
            Text(
                text = "One check lasts until the app has been in the background for more than 10 minutes, " +
                    "the phone locks, or the app restarts. Turning this off asks for one check.",
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            if (error != null) {
                Text(
                    text = error,
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.error,
                    modifier = Modifier.padding(top = 8.dp).testTag("settings.error"),
                )
            }
            if (sessionUnlocked) UnlockedRow(onLockNow = onLockNow, modifier = Modifier.padding(top = 8.dp))
            if (showPrivacyPolicy) PrivacyPolicyLink()
        }
    }
}
