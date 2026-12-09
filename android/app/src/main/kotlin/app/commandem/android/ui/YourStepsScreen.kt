package app.commandem.android.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material3.AssistChip
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import app.commandem.android.data.MutationAccess
import app.commandem.android.data.OwnerStepChoice
import app.commandem.android.model.OwnerStep
import app.commandem.android.model.OwnerStepsResponse

/** The label shared with the Needs you category (contract/vocab.json needs_you_categories: your_steps). */
internal const val YOUR_STEPS_LABEL = "Your steps"

/**
 * Your steps: what agents are waiting on you for. A decision shows its
 * question and one chip per option, directly under that question; a task
 * shows Done. The screen only renders and dispatches: the server records the
 * answer and relays it to the asking agent. A chip sends the option's
 * position and the options hash the step was shown with, never text.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun YourStepsScreen(
    state: LoadState<OwnerStepsResponse>,
    modifier: Modifier = Modifier,
    onBack: () -> Unit = {},
    mutationAccess: MutationAccess = MutationAccess.Unknown,
    busyId: String? = null,
    notice: String? = null,
    error: String? = null,
    onAnswer: (OwnerStep, Int) -> Unit = { _, _ -> },
    onDone: (OwnerStep) -> Unit = {},
) {
    Scaffold(
        modifier = modifier,
        topBar = {
            TopAppBar(
                title = { Text(YOUR_STEPS_LABEL) },
                navigationIcon = {
                    IconButton(onClick = onBack) { Icon(Icons.AutoMirrored.Filled.ArrowBack, contentDescription = "Back") }
                },
            )
        },
    ) { padding ->
        when (state) {
            is LoadState.Loading -> LoadingBox(Modifier.padding(padding).fillMaxSize())
            is LoadState.Error -> ErrorBox(state.message, Modifier.padding(padding).fillMaxSize())
            is LoadState.Loaded -> Column(Modifier.padding(padding).fillMaxSize()) {
                if (!mutationAccess.canMutate && mutationAccess.reason != null) {
                    Text(mutationAccess.reason, style = MaterialTheme.typography.bodySmall,
                        modifier = Modifier.padding(16.dp).testTag("steps.accessReason"))
                }
                if (notice != null) {
                    Text(notice, style = MaterialTheme.typography.bodySmall,
                        modifier = Modifier.padding(horizontal = 16.dp, vertical = 4.dp).testTag("steps.notice"))
                }
                if (error != null) {
                    Text(error, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall,
                        modifier = Modifier.padding(horizontal = 16.dp, vertical = 4.dp).testTag("steps.error"))
                }
                if (state.value.steps.isEmpty()) {
                    EmptyBox("Nothing is waiting on you.", Modifier.fillMaxSize())
                } else {
                    LazyColumn(Modifier.fillMaxSize().testTag("steps.list"), contentPadding = PaddingValues(vertical = 8.dp)) {
                        items(state.value.steps, key = { it.id }) { step ->
                            StepCard(step, enabled = mutationAccess.canMutate && busyId == null, onAnswer, onDone)
                        }
                    }
                }
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun StepCard(step: OwnerStep, enabled: Boolean, onAnswer: (OwnerStep, Int) -> Unit, onDone: (OwnerStep) -> Unit) {
    Card(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 6.dp).testTag("steps.item.${step.id}")) {
        Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            val where = listOfNotNull(step.project.takeIf { it.isNotBlank() }, step.missionTitle).joinToString(" · ")
            if (where.isNotEmpty()) {
                Text(where, style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.primary)
            }
            Text(step.title, style = MaterialTheme.typography.bodyMedium, fontWeight = FontWeight.Medium)
            val prose = OwnerStepChoice.prose(step)
            if (prose.isNotEmpty()) Text(prose, style = MaterialTheme.typography.bodySmall)
            val chips = OwnerStepChoice.chips(step)
            if (chips != null) {
                FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    chips.options.forEachIndexed { index, option ->
                        AssistChip(
                            onClick = { onAnswer(step, index + 1) },
                            enabled = enabled,
                            label = { Text(option) },
                            modifier = Modifier.testTag("steps.option.${step.id}.${index + 1}"),
                        )
                    }
                }
            } else {
                Button(onClick = { onDone(step) }, enabled = enabled, modifier = Modifier.testTag("steps.done.${step.id}")) {
                    Text("Done")
                }
            }
            val meta = listOfNotNull(step.askedBy?.let { "Asked by $it" }, step.age).joinToString(" · ")
            if (meta.isNotEmpty()) Text(meta, style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
    }
}
