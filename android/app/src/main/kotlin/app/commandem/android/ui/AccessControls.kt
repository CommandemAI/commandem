package app.commandem.android.ui

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.padding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Check
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.unit.dp
import app.commandem.android.data.AccessModes

/**
 * The composer's Access menu: the modes [agent] offers, the current one
 * checked, and an unavailable one disabled with its reason as the second
 * line. Under it: the agent's warning for the current mode, any error
 * from the last switch, and the unlocked row.
 */
@Composable
fun AccessBar(
    agent: String,
    mode: String,
    onSelect: (String) -> Unit,
    enabled: Boolean,
    error: String?,
    sessionUnlocked: Boolean,
    onLockNow: () -> Unit,
    modifier: Modifier = Modifier,
    onOpenSettings: (() -> Unit)? = null,
) {
    var expanded by remember { mutableStateOf(false) }
    Column(modifier = modifier.padding(horizontal = 8.dp)) {
        Box {
            TextButton(
                onClick = { expanded = true },
                enabled = enabled,
                modifier = Modifier.testTag("chat.access"),
            ) {
                Text("Access: ${AccessModes.label(mode, agent)}")
            }
            DropdownMenu(expanded = expanded, onDismissRequest = { expanded = false }) {
                AccessModes.modes(agent).forEach { option ->
                    val reason = AccessModes.unavailableReason(option, agent)
                    DropdownMenuItem(
                        text = {
                            Column {
                                Text(
                                    if (reason == null) AccessModes.label(option, agent)
                                    else "${AccessModes.label(option, agent)} unavailable",
                                )
                                Text(
                                    text = AccessModes.description(option, agent),
                                    style = MaterialTheme.typography.bodySmall,
                                )
                            }
                        },
                        trailingIcon = {
                            if (option == mode) Icon(Icons.Filled.Check, contentDescription = "Selected")
                        },
                        enabled = reason == null,
                        onClick = {
                            expanded = false
                            onSelect(option)
                        },
                        modifier = Modifier.testTag("chat.access.option.$option"),
                    )
                }
                if (onOpenSettings != null) {
                    HorizontalDivider()
                    DropdownMenuItem(
                        text = { Text("Security settings") },
                        onClick = {
                            expanded = false
                            onOpenSettings()
                        },
                        modifier = Modifier.testTag("chat.access.settings"),
                    )
                }
            }
        }
        AccessModes.warning(agent, mode)?.let { warning ->
            Text(
                text = warning,
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.padding(horizontal = 8.dp, vertical = 2.dp).testTag("chat.access.warning"),
            )
        }
        if (error != null) {
            Text(
                text = error,
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.error,
                modifier = Modifier.padding(horizontal = 8.dp, vertical = 2.dp).testTag("chat.access.error"),
            )
        }
        if (sessionUnlocked) UnlockedRow(onLockNow = onLockNow)
    }
}

/** "Unlocked for this session" with Lock now; shown while the unlock window is open. */
@Composable
fun UnlockedRow(onLockNow: () -> Unit, modifier: Modifier = Modifier) {
    Row(
        verticalAlignment = Alignment.CenterVertically,
        modifier = modifier.padding(horizontal = 8.dp).testTag("unlock.indicator"),
    ) {
        Text(
            text = "Unlocked for this session",
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        TextButton(onClick = onLockNow, modifier = Modifier.testTag("unlock.lockNow")) {
            Text("Lock now")
        }
    }
}
