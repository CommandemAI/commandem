package app.commandem.android.ui

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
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
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import app.commandem.android.model.InboxItem
import app.commandem.android.model.InboxResponse

/**
 * GET /api/inbox, read-only for P1: the unified "everything that needs
 * you" view (approvals/plans/killed runs/failed runs/reviews), already
 * ranked most-urgent-first by the server (`gatherInbox`'s
 * `sortInboxItems`, mirroring rules.Urgency). This screen renders that
 * order; it does not re-sort.
 *
 * Deferred: tapping an item to act on it (`/api/inbox/decision`, which
 * today only supports plan approve/deny) -- out of P1 scope, which is the
 * READ surfaces plus ack/snooze on a project. See android/README.md.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun InboxScreen(
    state: LoadState<InboxResponse>,
    modifier: Modifier = Modifier,
    onBack: () -> Unit = {},
) {
    Scaffold(
        modifier = modifier,
        topBar = {
            TopAppBar(
                title = { Text("Needs you") },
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
                val items = state.value.items
                if (items.isEmpty()) {
                    EmptyBox("Nothing needs you.", Modifier.padding(padding).fillMaxSize())
                    return@Scaffold
                }
                LazyColumn(
                    modifier = Modifier.padding(padding).fillMaxSize().testTag("inbox.list"),
                    contentPadding = PaddingValues(vertical = 8.dp),
                ) {
                    items(items, key = { it.ref + it.kind + it.project }) { item ->
                        InboxRow(item)
                    }
                }
            }
        }
    }
}

@Composable
private fun InboxRow(item: InboxItem) {
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .testTag("inbox.item.${item.ref}")
            .padding(horizontal = 16.dp, vertical = 10.dp),
    ) {
        Text(
            text = "${Labels.inboxKindLabel(item.kind)} · ${item.project}",
            style = MaterialTheme.typography.labelMedium,
            color = MaterialTheme.colorScheme.primary,
        )
        Text(
            text = item.title,
            style = MaterialTheme.typography.bodyLarge,
            fontWeight = FontWeight.Medium,
        )
        if (!item.detail.isNullOrBlank()) {
            Text(
                text = item.detail,
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        if (!item.age.isNullOrBlank()) {
            Text(
                text = item.age,
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}

@Composable
internal fun LoadingBox(modifier: Modifier = Modifier) {
    androidx.compose.foundation.layout.Box(modifier = modifier, contentAlignment = Alignment.Center) {
        CircularProgressIndicator()
    }
}

@Composable
internal fun ErrorBox(message: String, modifier: Modifier = Modifier, onRetry: (() -> Unit)? = LocalReadRetry.current) {
    androidx.compose.foundation.layout.Box(modifier = modifier, contentAlignment = Alignment.Center) {
        androidx.compose.foundation.layout.Column(
            horizontalAlignment = Alignment.CenterHorizontally,
            modifier = Modifier.padding(24.dp),
        ) {
            Text(
                text = ReadFailure.TITLE,
                style = MaterialTheme.typography.titleMedium,
                modifier = Modifier.testTag("error.title"),
            )
            Text(
                text = message,
                color = MaterialTheme.colorScheme.error,
                style = MaterialTheme.typography.bodyMedium,
                modifier = Modifier.padding(top = 8.dp).testTag("error.message"),
            )
            if (onRetry != null) {
                androidx.compose.material3.OutlinedButton(
                    onClick = onRetry,
                    modifier = Modifier.padding(top = 12.dp).testTag("error.retry"),
                ) { Text(ReadFailure.RETRY) }
            }
        }
    }
}

/**
 * A warning above (or instead of) a list that loaded only in part: says which
 * read failed and offers Try again, so a failed read is never an all-clear.
 */
@Composable
internal fun PartialBanner(message: String, tag: String, modifier: Modifier = Modifier, onRetry: (() -> Unit)? = LocalReadRetry.current) {
    androidx.compose.foundation.layout.Column(modifier = modifier.padding(16.dp)) {
        Text(
            text = message,
            color = MaterialTheme.colorScheme.error,
            style = MaterialTheme.typography.bodyMedium,
            modifier = Modifier.testTag(tag),
        )
        if (onRetry != null) {
            androidx.compose.material3.OutlinedButton(
                onClick = onRetry,
                modifier = Modifier.padding(top = 8.dp).testTag("error.retry"),
            ) { Text(ReadFailure.RETRY) }
        }
    }
}

@Composable
internal fun EmptyBox(message: String, modifier: Modifier = Modifier) {
    androidx.compose.foundation.layout.Box(modifier = modifier, contentAlignment = Alignment.Center) {
        Text(
            text = message,
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
    }
}

/**
 * The shared tri-state a network-backed screen renders: in flight, failed
 * (with the server/transport message to show), or decoded. A plain sealed
 * class rather than a loading/error/data triple of nullable fields, so a
 * screen's `when` is exhaustive and can't render two states at once.
 */
sealed class LoadState<out T> {
    data object Loading : LoadState<Nothing>()
    data class Error(val message: String) : LoadState<Nothing>()
    data class Loaded<T>(val value: T) : LoadState<T>()
}
