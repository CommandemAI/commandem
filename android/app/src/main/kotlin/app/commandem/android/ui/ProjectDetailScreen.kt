package app.commandem.android.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.filled.Email
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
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
import app.commandem.android.model.ProjectDetail

/**
 * GET /api/project?name=... detail drill-down, plus the P1 dispatch
 * surface: Acknowledge (ack) and Snooze 24h, mirroring ios/Sources/
 * ProjectDetailView.swift's two `actionButton` calls -- the same two
 * actions, same place (the project's own detail screen, not a list-row
 * swipe action, which is deferred for Android).
 *
 * Mutation controls follow the authenticated caller's server capability
 * response. Unknown or read-only authority disables them while retaining
 * project details; the API rechecks every submit and preserves actual 403s.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ProjectDetailScreen(
    state: LoadState<ProjectDetail>,
    modifier: Modifier = Modifier,
    onBack: () -> Unit = {},
    onAck: () -> Unit = {},
    onSnooze: () -> Unit = {},
    dispatching: Boolean = false,
    dispatchError: String? = null,
    dispatchSuccessMessage: String? = null,
    onOpenChat: () -> Unit = {},
    onOpenSection: (ProjectSection) -> Unit = {},
    onEnqueue: (task: String) -> Unit = {},
    enqueuing: Boolean = false,
    mutationAccess: MutationAccess = MutationAccess.Unknown,
) {
    Scaffold(
        modifier = modifier,
        topBar = {
            TopAppBar(
                title = {
                    Text(
                        text = (state as? LoadState.Loaded)?.value?.name ?: "Project",
                        maxLines = 1,
                    )
                },
                navigationIcon = {
                    IconButton(onClick = onBack) {
                        Icon(Icons.AutoMirrored.Filled.ArrowBack, contentDescription = "Back")
                    }
                },
                actions = {
                    IconButton(onClick = onOpenChat, modifier = Modifier.testTag("project.openChat")) {
                        Icon(Icons.Filled.Email, contentDescription = "Chat")
                    }
                },
            )
        },
    ) { padding ->
        when (state) {
            is LoadState.Loading -> LoadingBox(Modifier.padding(padding).fillMaxSize())
            is LoadState.Error -> ErrorBox(state.message, Modifier.padding(padding).fillMaxSize())
            is LoadState.Loaded -> {
                val detail = state.value
                Column(
                    modifier = Modifier
                        .padding(padding)
                        .fillMaxSize()
                        .padding(16.dp)
                        .testTag("project.detail"),
                    verticalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    @OptIn(androidx.compose.foundation.layout.ExperimentalLayoutApi::class)
                    androidx.compose.foundation.layout.FlowRow(
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        ProjectSections.all.forEach { section ->
                            androidx.compose.material3.OutlinedButton(
                                onClick = { onOpenSection(section) },
                                modifier = Modifier.testTag("project.section.${section.id}"),
                            ) { Text(section.label) }
                        }
                    }
                    if (detail.summary.isNotBlank()) {
                        Text(text = detail.summary, style = MaterialTheme.typography.bodyLarge)
                    }
                    if (!detail.suggest.isNullOrBlank()) {
                        Text(
                            text = "Suggested: ${detail.suggest}",
                            style = MaterialTheme.typography.bodyMedium,
                            color = statusColor(StatusTone.WARN, false, MaterialTheme.colorScheme.onSurfaceVariant),
                        )
                    }
                    if (!detail.gitBranch.isNullOrBlank()) {
                        val gitLine = buildString {
                            append(detail.gitBranch)
                            if (detail.gitDirty) append(" · dirty")
                            if (detail.gitAhead > 0) append(" · ${detail.gitAhead} ahead")
                            if (detail.gitBehind > 0) append(" · ${detail.gitBehind} behind")
                        }
                        Text(
                            text = gitLine,
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                    if (detail.checks.isNotEmpty()) {
                        Text(text = "Checks", style = MaterialTheme.typography.titleSmall)
                        detail.checks.forEach { check ->
                            Row(modifier = Modifier.fillMaxWidth()) {
                                Text(
                                    text = if (check.ok) "✓" else "✗",
                                    color = statusColor(
                                        if (check.ok) StatusTone.GOOD else StatusTone.BAD,
                                        false,
                                        MaterialTheme.colorScheme.onSurfaceVariant,
                                    ),
                                    modifier = Modifier.testTag("project.check.${check.name}"),
                                )
                                Text(text = " ${check.name}", style = MaterialTheme.typography.bodyMedium)
                            }
                        }
                    }

                    if (!mutationAccess.canMutate && mutationAccess.reason != null) {
                        Text(
                            text = mutationAccess.reason,
                            style = MaterialTheme.typography.bodySmall,
                            modifier = Modifier.testTag("project.accessReason"),
                        )
                    }
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        OutlinedButton(
                            onClick = onAck,
                            enabled = mutationAccess.canMutate && !dispatching,
                            modifier = Modifier.testTag("project.ack"),
                        ) { Text("Acknowledge") }
                        OutlinedButton(
                            onClick = onSnooze,
                            enabled = mutationAccess.canMutate && !dispatching,
                            modifier = Modifier.testTag("project.snooze"),
                        ) { Text("Snooze 24h") }
                        if (dispatching) {
                            CircularProgressIndicator(modifier = Modifier.testTag("project.dispatching"))
                        }
                    }
                    if (dispatchError != null) {
                        Text(
                            text = dispatchError,
                            color = MaterialTheme.colorScheme.error,
                            style = MaterialTheme.typography.bodySmall,
                            modifier = Modifier.testTag("project.dispatchError"),
                        )
                    }
                    if (dispatchSuccessMessage != null) {
                        Text(
                            text = dispatchSuccessMessage,
                            color = statusColor(StatusTone.GOOD, false, MaterialTheme.colorScheme.onSurfaceVariant),
                            style = MaterialTheme.typography.bodySmall,
                            modifier = Modifier.testTag("project.dispatchSuccess"),
                        )
                    }

                    EnqueueTaskForm(enqueuing = enqueuing, onEnqueue = onEnqueue, canEnqueue = mutationAccess.canMutate)
                }
            }
        }
    }
}

/**
 * `commandem enqueue <project> "<task>"` from the phone: STAGES a durable
 * agent task (phase queued) and executes NOTHING -- `commandem runner`
 * still runs it only when the owner starts it, matching the Mac CLI's own
 * "no silent execution" contract (CLAUDE.md's agent-runtime doctrine).
 * Requires the SAME --allow-dispatch (+ dispatch-scoped pairing) gate as
 * ack/snooze; the server's own rejection surfaces via [onEnqueue]'s caller
 * exactly like every other dispatch action.
 */
@Composable
private fun EnqueueTaskForm(enqueuing: Boolean, onEnqueue: (String) -> Unit, canEnqueue: Boolean) {
    var task by remember { mutableStateOf("") }
    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
        Text(text = "Queue a task", style = MaterialTheme.typography.titleSmall)
        OutlinedTextField(
            value = task,
            onValueChange = { task = it },
            placeholder = { Text("What should an agent do here?") },
            enabled = canEnqueue && !enqueuing,
            modifier = Modifier.fillMaxWidth().testTag("project.enqueueTask"),
        )
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Button(
                onClick = { onEnqueue(task); task = "" },
                enabled = canEnqueue && !enqueuing && task.isNotBlank(),
                modifier = Modifier.testTag("project.enqueue"),
            ) { Text("Queue it") }
            if (enqueuing) {
                CircularProgressIndicator(modifier = Modifier.testTag("project.enqueuing"))
            }
        }
    }
}
