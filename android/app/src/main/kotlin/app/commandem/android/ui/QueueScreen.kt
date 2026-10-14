package app.commandem.android.ui

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import app.commandem.android.data.QueueDefaults
import app.commandem.android.model.QueueResponse
import app.commandem.android.model.Run

/**
 * GET /api/queue, paged: the agent-run monitor. "Paged" here means the
 * server's own `?limit=N` contract (cmd/commandem/web.go's
 * `queueLimitFromRequest`/`webQueueDefaultLimit`/`webQueueMaxLimit`) --
 * there is no cursor/offset pagination server-side (in-flight runs are
 * NEVER capped; only the already-finished tail is), so "Load more" simply
 * re-requests a larger `limit` rather than walking a cursor. [state]'s
 * [QueueResponse.total]/[counts] are the FULL fleet-wide counts even
 * though [QueueResponse.runs] itself may be capped -- the footer shows
 * both so a "227 runs (50 shown)" count is honest rather than implying
 * the capped slice is everything.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun QueueScreen(
    state: LoadState<QueueResponse>,
    modifier: Modifier = Modifier,
    onBack: () -> Unit = {},
    onLoadMore: () -> Unit = {},
    canLoadMore: Boolean = false,
    loadingMore: Boolean = false,
) {
    Scaffold(
        modifier = modifier,
        topBar = {
            TopAppBar(
                title = { Text("Queue") },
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
                val runs = state.value.runs
                if (runs.isEmpty()) {
                    EmptyBox("No agent runs yet.", Modifier.padding(padding).fillMaxSize())
                    return@Scaffold
                }
                LazyColumn(
                    modifier = Modifier.padding(padding).fillMaxSize().testTag("queue.list"),
                    contentPadding = PaddingValues(vertical = 8.dp),
                ) {
                    items(runs, key = { it.runId }) { run -> RunRow(run) }
                    if (canLoadMore) {
                        item(key = "load-more") {
                            Row(
                                modifier = Modifier.fillMaxWidth().padding(16.dp),
                                horizontalArrangement = androidx.compose.foundation.layout.Arrangement.Center,
                            ) {
                                if (loadingMore) {
                                    CircularProgressIndicator(modifier = Modifier.testTag("queue.loadingMore"))
                                } else {
                                    TextButton(onClick = onLoadMore, modifier = Modifier.testTag("queue.loadMore")) {
                                        Text("Load more")
                                    }
                                }
                            }
                        }
                    }
                    item(key = "footer") {
                        Text(
                            text = "${runs.size} of ${state.value.total} runs shown",
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp),
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun RunRow(run: Run) {
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .testTag("queue.run.${run.runId}")
            .padding(horizontal = 16.dp, vertical = 10.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = androidx.compose.foundation.layout.Arrangement.SpaceBetween,
        ) {
            Text(
                text = run.project,
                style = MaterialTheme.typography.bodyLarge,
                fontWeight = FontWeight.Medium,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            Text(
                text = Labels.phaseLabel(run.phase),
                style = MaterialTheme.typography.labelMedium,
                color = phaseColor(run.phase),
            )
        }
        if (run.task.isNotBlank()) {
            Text(
                text = run.task,
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
        }
        val trailing = run.live?.takeIf { it.isNotBlank() } ?: run.err?.takeIf { it.isNotBlank() }
        if (trailing != null) {
            Text(
                text = trailing,
                style = MaterialTheme.typography.bodySmall,
                color = if (run.err.isNullOrBlank()) MaterialTheme.colorScheme.onSurfaceVariant
                        else statusColor(StatusTone.BAD, false, MaterialTheme.colorScheme.onSurfaceVariant),
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

@Composable
private fun phaseColor(phase: String) = when (phase) {
    "done" -> statusColor(StatusTone.GOOD, false, MaterialTheme.colorScheme.onSurfaceVariant)
    "failed", "killed" -> statusColor(StatusTone.BAD, false, MaterialTheme.colorScheme.onSurfaceVariant)
    "executing", "planning" -> statusColor(StatusTone.INFO, false, MaterialTheme.colorScheme.onSurfaceVariant)
    else -> MaterialTheme.colorScheme.onSurfaceVariant
}

/** Next `?limit=N` to request for "Load more", mirroring [QueueDefaults]. */
internal fun nextQueueLimit(currentLimit: Int): Int =
    (currentLimit + QueueDefaults.DEFAULT_LIMIT).coerceAtMost(QueueDefaults.MAX_LIMIT)
