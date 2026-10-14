package app.commandem.android.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.unit.dp
import app.commandem.android.model.ProjectDetail

/**
 * GET /api/project?name=... detail drill-down, plus the P1 dispatch
 * surface: Acknowledge (ack) and Snooze 24h, mirroring ios/Sources/
 * ProjectDetailView.swift's two `actionButton` calls -- the same two
 * actions, same place (the project's own detail screen, not a list-row
 * swipe action, which is deferred for Android).
 *
 * Dispatch is attempted, never pre-judged: this screen does not ask
 * whether the server was started with `--allow-dispatch` or whether this
 * paired device has `dispatch` scope before showing the buttons -- it
 * shows them always and surfaces whatever the server's own 403 says
 * (`deviceScopeDeniedMessage` / the --allow-dispatch message from
 * `handleDispatch`) via [dispatchError] when it fires. That mirrors
 * `CommandemAPI.dispatch`'s own "shell owns no business logic" contract.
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

                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        OutlinedButton(
                            onClick = onAck,
                            enabled = !dispatching,
                            modifier = Modifier.testTag("project.ack"),
                        ) { Text("Acknowledge") }
                        OutlinedButton(
                            onClick = onSnooze,
                            enabled = !dispatching,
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
                }
            }
        }
    }
}
