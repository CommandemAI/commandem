package app.commandem.android.ui

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp

/** The Chats tab: recent sessions across projects. One tap opens a chat with its composer ready. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun ChatsScreen(
    state: LoadState<List<ChatRow>>,
    modifier: Modifier = Modifier,
    partial: String? = null,
    onOpen: (ChatRow) -> Unit = {},
) {
    Scaffold(modifier = modifier, topBar = { TopAppBar(title = { Text(AppTabs.all[1].label) }) }) { padding ->
        when (state) {
            is LoadState.Loading -> LoadingBox(Modifier.padding(padding).fillMaxSize())
            is LoadState.Error -> ErrorBox(state.message, Modifier.padding(padding).fillMaxSize())
            is LoadState.Loaded -> {
                if (state.value.isEmpty()) {
                    if (partial != null) PartialBanner(partial, "chats.partial", Modifier.padding(padding))
                    else EmptyBox("No chats yet. Open a project in Fleet to start one.", Modifier.padding(padding).fillMaxSize())
                    return@Scaffold
                }
                Column(Modifier.padding(padding).fillMaxSize()) {
                if (partial != null) PartialBanner(partial, "chats.partial")
                LazyColumn(
                    Modifier.padding(padding).fillMaxSize().testTag("chats.list"),
                    contentPadding = PaddingValues(vertical = 8.dp),
                ) {
                    items(state.value, key = { it.key }) { row ->
                        Column(
                            Modifier.fillMaxWidth()
                                .testTag("chats.item.${row.session.id}")
                                .clickable { onOpen(row) }
                                .padding(horizontal = 16.dp, vertical = 10.dp),
                        ) {
                            Text(row.project, style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.primary)
                            Text(
                                row.session.title?.takeIf { it.isNotBlank() } ?: "Untitled chat",
                                style = MaterialTheme.typography.bodyLarge,
                                fontWeight = FontWeight.Medium,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                            Text(
                                "${row.session.messages} message" + if (row.session.messages == 1) "" else "s",
                                style = MaterialTheme.typography.bodySmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                    }
                }
                }
            }
        }
    }
}
