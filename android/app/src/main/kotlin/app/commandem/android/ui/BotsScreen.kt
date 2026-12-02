package app.commandem.android.ui

import androidx.compose.foundation.layout.Arrangement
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
import androidx.compose.material3.Card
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
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import app.commandem.android.data.CommandemApi
import app.commandem.android.model.BotsResponse
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay

/** The same cadence as the web Bots poll. */
private const val BOTS_POLL_MS = 30000L

/** Network wrapper for [BotsScreen]: reads GET /api/bots on open and every 30 s, keeping the last good read. */
@Composable
fun BotsScreenHost(api: CommandemApi, onBack: () -> Unit, modifier: Modifier = Modifier) {
    var data by remember(api) { mutableStateOf<BotsResponse?>(null) }
    var error by remember(api) { mutableStateOf<String?>(null) }
    var retry by remember { mutableIntStateOf(0) }
    LaunchedEffect(api, retry) {
        while (true) {
            try {
                data = api.bots()
                error = null
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                error = e.message?.takeIf { it.isNotBlank() } ?: "Could not read Bots."
            }
            delay(BOTS_POLL_MS)
        }
    }
    BotsScreen(data, error, modifier, onBack, onRetry = { retry++ })
}

/** The read-only Bots screen: templates with version and a Built-in or Yours badge, then Loadouts. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun BotsScreen(
    data: BotsResponse?,
    error: String?,
    modifier: Modifier = Modifier,
    onBack: () -> Unit = {},
    onRetry: () -> Unit = {},
) {
    val phase = BotsModel.phase(data, error)
    Scaffold(
        modifier = modifier,
        topBar = {
            TopAppBar(
                title = { Text(BotsModel.TITLE) },
                navigationIcon = {
                    IconButton(onClick = onBack) { Icon(Icons.AutoMirrored.Filled.ArrowBack, contentDescription = "Back") }
                },
            )
        },
    ) { padding ->
        LazyColumn(
            Modifier.padding(padding).fillMaxSize().testTag("bots.list"),
            contentPadding = PaddingValues(16.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            if (phase == BotsPhase.Loading) {
                item { CircularProgressIndicator(Modifier.testTag("bots.loading")) }
            }
            BotsModel.failureMessage(data, error)?.let { message ->
                item {
                    Column(Modifier.testTag("bots.error")) {
                        Text(message, color = MaterialTheme.colorScheme.error)
                        TextButton(onClick = onRetry) { Text("Try again") }
                    }
                }
            }
            BotsModel.staleMessage(data, error)?.let { message ->
                item { Text(message, style = MaterialTheme.typography.bodySmall, modifier = Modifier.testTag("bots.stale")) }
            }
            if (data != null) {
                item { Text("Squadron templates", style = MaterialTheme.typography.titleMedium) }
                BotsModel.templatesEmptyMessage(data)?.let {
                    item { Text(it, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.testTag("bots.templates.empty")) }
                }
                items(BotsModel.templateRows(data), key = { "t:" + it.name }) { row ->
                    Card(Modifier.fillMaxWidth().testTag("bots.template.${row.name}")) {
                        Column(Modifier.padding(12.dp)) {
                            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                Text(row.name, fontWeight = FontWeight.SemiBold)
                                Badge(row.badge)
                            }
                            Text(row.versionLine, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                            row.description?.let { Text(it, style = MaterialTheme.typography.bodySmall) }
                        }
                    }
                }
                item { Text("Loadouts", style = MaterialTheme.typography.titleMedium) }
                BotsModel.loadoutsEmptyMessage(data)?.let {
                    item { Text(it, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.testTag("bots.loadouts.empty")) }
                }
                items(BotsModel.loadoutRows(data), key = { "l:" + it.id }) { row ->
                    Card(Modifier.fillMaxWidth().testTag("bots.loadout.${row.id}")) {
                        Row(Modifier.padding(12.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            Text(row.name)
                            row.badge?.let { Badge(it) }
                        }
                    }
                }
                item {
                    Text(
                        "Read-only. Templates and Loadouts are authored on the Mac.",
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
            }
        }
    }
}

@Composable
private fun Badge(text: String) {
    val tint = if (text == "Yours") MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant
    Text(text, style = MaterialTheme.typography.labelSmall, color = tint, fontWeight = FontWeight.SemiBold)
}
