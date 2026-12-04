package app.commandem.android.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material3.Button
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.unit.dp
import app.commandem.android.data.MutationAccess
import app.commandem.android.model.AdmiralLane

internal const val ADMIRAL_LABEL = "Admiral"

/** One plain sentence for where the Admiral stands; no ids or codes. */
internal fun admiralStatusWords(lane: AdmiralLane): String = when {
    !lane.registered -> "The Admiral chat is not set up yet. Open it in the Commandem app first."
    !lane.live -> "The Admiral is not running right now. A note will wait for it."
    lane.busy -> "The Admiral is working. A note will reach it when it is free."
    else -> "The Admiral is ready."
}

/**
 * The Admiral on a phone: its state and a box to send it one note. A note
 * from here is marked as coming from a paired device; an owner decision is
 * answered in Your steps, never here.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun AdmiralScreen(
    state: LoadState<AdmiralLane>,
    sent: List<String>,
    modifier: Modifier = Modifier,
    onBack: () -> Unit = {},
    mutationAccess: MutationAccess = MutationAccess.Unknown,
    sending: Boolean = false,
    error: String? = null,
    onSay: (String) -> Unit = {},
) {
    Scaffold(
        modifier = modifier,
        topBar = {
            TopAppBar(
                title = { Text(ADMIRAL_LABEL) },
                navigationIcon = {
                    IconButton(onClick = onBack) { Icon(Icons.AutoMirrored.Filled.ArrowBack, contentDescription = "Back") }
                },
            )
        },
    ) { padding ->
        when (state) {
            is LoadState.Loading -> LoadingBox(Modifier.padding(padding).fillMaxSize())
            is LoadState.Error -> ErrorBox(state.message, Modifier.padding(padding).fillMaxSize())
            is LoadState.Loaded -> Column(
                Modifier.padding(padding).padding(16.dp).fillMaxSize(),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                Text(admiralStatusWords(state.value), modifier = Modifier.testTag("admiral.status"))
                if (!mutationAccess.canMutate && mutationAccess.reason != null) {
                    Text(mutationAccess.reason, style = MaterialTheme.typography.bodySmall, modifier = Modifier.testTag("admiral.accessReason"))
                }
                sent.forEach { note ->
                    Text("Sent: $note", style = MaterialTheme.typography.bodySmall, modifier = Modifier.testTag("admiral.sent"))
                }
                if (error != null) {
                    Text(error, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall, modifier = Modifier.testTag("admiral.error"))
                }
                var draft by remember { mutableStateOf("") }
                OutlinedTextField(
                    value = draft,
                    onValueChange = { draft = it },
                    label = { Text("Note for the Admiral") },
                    modifier = Modifier.fillMaxWidth().testTag("admiral.input"),
                )
                Row {
                    Button(
                        onClick = { onSay(draft); draft = "" },
                        enabled = mutationAccess.canMutate && !sending && draft.isNotBlank() && state.value.registered,
                        modifier = Modifier.testTag("admiral.send"),
                    ) { Text("Send") }
                }
            }
        }
    }
}
