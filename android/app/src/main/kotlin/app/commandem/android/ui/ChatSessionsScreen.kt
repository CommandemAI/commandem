package app.commandem.android.ui

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.filled.Add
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
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import app.commandem.android.model.ChatSession
import app.commandem.android.data.MutationAccess
import app.commandem.android.model.ChatSessionsResponse

/**
 * GET /api/sessions?project=X: one project's chat history, read-only list
 * + "new chat" entry point. Mirrors ios/Sources/MobileDestinationsView.swift's
 * session-picker role for a project's chat tab. A [ChatSession] whose
 * [ChatSession.sourceProject] differs from [projectName] came from a
 * workbench LANE folded into this project's list (CLAUDE.md's "mobile
 * workbench-clutter" fix); [ChatSession.workbenchAgent] renders as a small
 * badge so the lane is visible rather than silently merged.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ChatSessionsScreen(
    projectName: String,
    state: LoadState<ChatSessionsResponse>,
    modifier: Modifier = Modifier,
    onBack: () -> Unit = {},
    onSessionClick: (ChatSession) -> Unit = {},
    onNewChat: () -> Unit = {},
    mutationAccess: MutationAccess = MutationAccess.Unknown,
) {
    Scaffold(
        modifier = modifier,
        topBar = {
            TopAppBar(
                title = {
                    Column {
                        Text(projectName, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        if (!mutationAccess.canMutate && mutationAccess.reason != null) {
                            Text(mutationAccess.reason, style = MaterialTheme.typography.bodySmall)
                        }
                    }
                },
                navigationIcon = {
                    IconButton(onClick = onBack) {
                        Icon(Icons.AutoMirrored.Filled.ArrowBack, contentDescription = "Back")
                    }
                },
                actions = {
                    IconButton(onClick = onNewChat, enabled = mutationAccess.canMutate, modifier = Modifier.testTag("sessions.new")) {
                        Icon(Icons.Filled.Add, contentDescription = "New chat")
                    }
                },
            )
        },
    ) { padding ->
        when (state) {
            is LoadState.Loading -> LoadingBox(Modifier.padding(padding).fillMaxSize())
            is LoadState.Error -> ErrorBox(state.message, Modifier.padding(padding).fillMaxSize())
            is LoadState.Loaded -> {
                val sessions = state.value.sessions
                if (sessions.isEmpty()) {
                    EmptyBox("No chats yet. Tap + to start one.", Modifier.padding(padding).fillMaxSize())
                    return@Scaffold
                }
                LazyColumn(
                    modifier = Modifier.padding(padding).fillMaxSize().testTag("sessions.list"),
                    contentPadding = PaddingValues(vertical = 8.dp),
                ) {
                    items(sessions, key = { it.id }) { session ->
                        SessionRow(session, onClick = { onSessionClick(session) })
                    }
                }
            }
        }
    }
}

@Composable
private fun SessionRow(session: ChatSession, onClick: () -> Unit) {
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .testTag("sessions.item.${session.id}")
            .clickable(onClick = onClick)
            .padding(horizontal = 16.dp, vertical = 10.dp),
    ) {
        Text(
            text = session.title?.takeIf { it.isNotBlank() } ?: "Untitled chat",
            style = MaterialTheme.typography.bodyLarge,
            fontWeight = FontWeight.Medium,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
        val subtitle = buildString {
            append("${session.messages} message" + if (session.messages == 1) "" else "s")
            if (!session.workbenchAgent.isNullOrBlank()) append(" · ${session.workbenchAgent}")
        }
        Text(
            text = subtitle,
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
    }
}
