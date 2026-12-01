package app.commandem.android.ui

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.Card
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import app.commandem.android.data.CommandemApi
import app.commandem.android.model.BridgeCard
import app.commandem.android.model.BridgeResponse
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay

/** The same cadence as the web Bridge poll. */
private const val BRIDGE_POLL_MS = 8000L

/**
 * Network wrapper for [BridgeScreen]: reads GET /api/bridge on open and every
 * few seconds, keeping the last good read when a refresh fails.
 */
@Composable
fun BridgeScreenHost(api: CommandemApi, modifier: Modifier = Modifier, onOpenProject: (String) -> Unit = {}) {
    var data by remember(api) { mutableStateOf<BridgeResponse?>(null) }
    var error by remember(api) { mutableStateOf<String?>(null) }
    var retry by remember { mutableIntStateOf(0) }
    LaunchedEffect(api, retry) {
        while (true) {
            try {
                data = api.bridge()
                error = null
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                error = e.message?.takeIf { it.isNotBlank() } ?: "Could not read the Bridge."
            }
            delay(BRIDGE_POLL_MS)
        }
    }
    BridgeScreen(data, error, modifier, onOpenProject, onRetry = { retry++ })
}

/** The Bridge tab: the four count tiles, then one capped card per active project. Read-only. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun BridgeScreen(
    data: BridgeResponse?,
    error: String?,
    modifier: Modifier = Modifier,
    onOpenProject: (String) -> Unit = {},
    onRetry: () -> Unit = {},
) {
    val phase = BridgeModel.phase(data, error)
    val tiles = BridgeModel.tiles(data, phase, error)
    val notes = BridgeModel.notes(data)
    Scaffold(modifier = modifier, topBar = { TopAppBar(title = { Text(AppTabs.BRIDGE_LABEL) }) }) { padding ->
        LazyColumn(
            Modifier.padding(padding).fillMaxSize().testTag("bridge.list"),
            contentPadding = androidx.compose.foundation.layout.PaddingValues(16.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            item {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    tiles.chunked(2).forEach { pair ->
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            pair.forEach { TileCard(it, Modifier.weight(1f)) }
                        }
                    }
                }
            }
            if (phase == BridgePhase.Failed) {
                item {
                    Column(Modifier.testTag("bridge.error")) {
                        Text(
                            "The Bridge could not be read: $error. The counts above are unknown, not zero.",
                            color = MaterialTheme.colorScheme.error,
                        )
                        TextButton(onClick = onRetry) { Text("Try again") }
                    }
                }
            }
            if (phase == BridgePhase.Stale) {
                item {
                    Text(
                        "The last read failed ($error). Showing the last counts that were read.",
                        style = MaterialTheme.typography.bodySmall,
                        modifier = Modifier.testTag("bridge.stale"),
                    )
                }
            }
            items(notes) { Text(it, style = MaterialTheme.typography.bodySmall) }
            if (data != null) {
                item { Text("Active projects", style = MaterialTheme.typography.titleMedium) }
                if (data.cardsTotal == 0 && data.cards.isEmpty()) {
                    item {
                        Text(
                            if (notes.isNotEmpty()) "No active project was found in what could be read." else "Nothing is running or waiting.",
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            modifier = Modifier.testTag("bridge.empty"),
                        )
                    }
                } else {
                    items(data.cards, key = { it.project }) { ProjectCard(it, onOpenProject) }
                    val hidden = BridgeModel.hiddenCards(data)
                    if (hidden > 0) {
                        item {
                            Text(
                                "Showing ${data.cards.size} of ${data.cardsTotal} active projects. Every project is listed on Fleet.",
                                style = MaterialTheme.typography.bodySmall,
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun TileCard(tile: TileView, modifier: Modifier) {
    val color = when (tile.tone) {
        TileTone.Needs -> MaterialTheme.colorScheme.primary
        TileTone.Failed -> MaterialTheme.colorScheme.error
        TileTone.Quiet, TileTone.Unknown, TileTone.Loading -> MaterialTheme.colorScheme.onSurfaceVariant
        TileTone.Neutral -> MaterialTheme.colorScheme.onSurface
    }
    Card(modifier.testTag("bridge.tile.${tile.id}")) {
        Column(Modifier.padding(12.dp)) {
            Text(tile.label, style = MaterialTheme.typography.labelMedium)
            Text(tile.value, style = MaterialTheme.typography.headlineMedium, fontWeight = FontWeight.Bold, color = color)
            Text(tile.detail, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
    }
}

@Composable
private fun ProjectCard(card: BridgeCard, onOpenProject: (String) -> Unit) {
    Card(Modifier.fillMaxWidth().clickable { onOpenProject(card.project) }.testTag("bridge.card.${card.project}")) {
        Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Text(card.project, style = MaterialTheme.typography.titleSmall, fontWeight = FontWeight.SemiBold)
            val chips = BridgeModel.chips(card)
            if (chips.isNotEmpty()) Text(chips.joinToString("  "), style = MaterialTheme.typography.bodySmall)
            card.rows.forEach { row ->
                val meta = listOf(row.detail, row.age, if (row.node.isNotEmpty()) "on ${row.node}" else "")
                    .filter { it.isNotEmpty() }.joinToString(" · ")
                Text(
                    "${BridgeModel.rowLabel(row.kind)}: ${row.title.ifEmpty { "Untitled run" }}" + if (meta.isNotEmpty()) " ($meta)" else "",
                    style = MaterialTheme.typography.bodySmall,
                    color = Color.Unspecified,
                )
            }
            val hidden = BridgeModel.hiddenRows(card)
            if (hidden > 0) Text("$hidden more in this project", style = MaterialTheme.typography.bodySmall)
        }
    }
}
