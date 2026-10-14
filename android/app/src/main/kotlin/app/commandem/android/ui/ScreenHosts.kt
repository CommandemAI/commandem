package app.commandem.android.ui

import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import app.commandem.android.data.ApiException
import app.commandem.android.data.CommandemApi
import app.commandem.android.data.QueueDefaults
import app.commandem.android.model.InboxResponse
import app.commandem.android.model.ProjectDetail
import app.commandem.android.model.QueueResponse
import app.commandem.android.model.StatusResponse
import kotlinx.coroutines.launch

/**
 * The network-aware wrapper per screen: owns the [LoadState] + the
 * `LaunchedEffect` fetch + (for [ProjectDetailScreenHost]) the dispatch
 * calls, and renders the plain, no-I/O screen composable
 * (StatusScreen/InboxScreen/QueueScreen/ProjectDetailScreen) with the
 * result. Keeping I/O out of those screen composables is what lets
 * StatusScreenTest (and a future InboxScreen/QueueScreen/
 * ProjectDetailScreen instrumented test) set fixed state directly instead
 * of needing a running server.
 *
 * Every [ApiException]/[Exception] message shown here is the server's own
 * ("dispatch is disabled...", the per-device scope-denied reason, a plain
 * network failure) -- this file never invents its own wording for *why*
 * something failed, only *that* it did.
 */
private fun Exception.userMessage(fallback: String): String = message?.takeIf { it.isNotBlank() } ?: fallback

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun HomeScreenHost(
    api: CommandemApi,
    modifier: Modifier = Modifier,
    colorBlindSafe: Boolean = false,
    onOpenInbox: () -> Unit = {},
    onOpenQueue: () -> Unit = {},
    onProjectClick: (String) -> Unit = {},
) {
    var state by remember(api) { mutableStateOf<LoadState<StatusResponse>>(LoadState.Loading) }
    var refreshToken by remember(api) { mutableIntStateOf(0) }
    LaunchedEffect(api, refreshToken) {
        state = LoadState.Loading
        state = try {
            LoadState.Loaded(api.status())
        } catch (e: ApiException) {
            LoadState.Error(e.userMessage("Could not load status."))
        } catch (e: Exception) {
            LoadState.Error(e.userMessage("Could not load status."))
        }
    }
    when (val current = state) {
        is LoadState.Loaded -> StatusScreen(
            status = current.value,
            modifier = modifier,
            colorBlindSafe = colorBlindSafe,
            onRefresh = { refreshToken++ },
            onProjectClick = onProjectClick,
            onOpenInbox = onOpenInbox,
            onOpenQueue = onOpenQueue,
        )
        is LoadState.Loading -> Scaffold(modifier = modifier, topBar = { TopAppBar(title = { Text("Commandem") }) }) { _ ->
            LoadingBox(Modifier.fillMaxSize())
        }
        is LoadState.Error -> Scaffold(
            modifier = modifier,
            topBar = {
                TopAppBar(
                    title = { Text("Commandem") },
                    actions = {
                        IconButton(onClick = { refreshToken++ }) {
                            Icon(Icons.Filled.Refresh, contentDescription = "Retry")
                        }
                    },
                )
            },
        ) { _ -> ErrorBox(current.message, Modifier.fillMaxSize()) }
    }
}

@Composable
fun InboxScreenHost(api: CommandemApi, modifier: Modifier = Modifier, onBack: () -> Unit = {}) {
    var state by remember(api) { mutableStateOf<LoadState<InboxResponse>>(LoadState.Loading) }
    LaunchedEffect(api) {
        state = LoadState.Loading
        state = try {
            LoadState.Loaded(api.inbox())
        } catch (e: ApiException) {
            LoadState.Error(e.userMessage("Could not load the inbox."))
        } catch (e: Exception) {
            LoadState.Error(e.userMessage("Could not load the inbox."))
        }
    }
    InboxScreen(state = state, modifier = modifier, onBack = onBack)
}

@Composable
fun QueueScreenHost(api: CommandemApi, modifier: Modifier = Modifier, onBack: () -> Unit = {}) {
    var state by remember(api) { mutableStateOf<LoadState<QueueResponse>>(LoadState.Loading) }
    var limit by remember(api) { mutableIntStateOf(QueueDefaults.DEFAULT_LIMIT) }
    var loadingMore by remember(api) { mutableStateOf(false) }
    val scope = rememberCoroutineScope()

    suspend fun load(requestedLimit: Int, isLoadMore: Boolean) {
        if (isLoadMore) loadingMore = true else state = LoadState.Loading
        try {
            val response = api.queue(requestedLimit)
            state = LoadState.Loaded(response)
            limit = requestedLimit
        } catch (e: ApiException) {
            if (!isLoadMore) state = LoadState.Error(e.userMessage("Could not load the queue."))
        } catch (e: Exception) {
            if (!isLoadMore) state = LoadState.Error(e.userMessage("Could not load the queue."))
        } finally {
            loadingMore = false
        }
    }

    LaunchedEffect(api) { load(QueueDefaults.DEFAULT_LIMIT, isLoadMore = false) }

    val loaded = state as? LoadState.Loaded
    val canLoadMore = loaded != null &&
        loaded.value.runs.size < loaded.value.total &&
        limit < QueueDefaults.MAX_LIMIT

    QueueScreen(
        state = state,
        modifier = modifier,
        onBack = onBack,
        onLoadMore = { scope.launch { load(nextQueueLimit(limit), isLoadMore = true) } },
        canLoadMore = canLoadMore,
        loadingMore = loadingMore,
    )
}

@Composable
fun ProjectDetailScreenHost(
    api: CommandemApi,
    projectName: String,
    modifier: Modifier = Modifier,
    onBack: () -> Unit = {},
) {
    var state by remember(api, projectName) { mutableStateOf<LoadState<ProjectDetail>>(LoadState.Loading) }
    var dispatching by remember(projectName) { mutableStateOf(false) }
    var dispatchError by remember(projectName) { mutableStateOf<String?>(null) }
    var dispatchSuccess by remember(projectName) { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()

    LaunchedEffect(api, projectName) {
        state = LoadState.Loading
        state = try {
            LoadState.Loaded(api.project(projectName))
        } catch (e: ApiException) {
            LoadState.Error(e.userMessage("Could not load this project."))
        } catch (e: Exception) {
            LoadState.Error(e.userMessage("Could not load this project."))
        }
    }

    fun dispatch(action: String, successMessage: String) {
        dispatching = true
        dispatchError = null
        dispatchSuccess = null
        scope.launch {
            try {
                api.dispatch(action = action, project = projectName)
                dispatchSuccess = successMessage
            } catch (e: ApiException) {
                dispatchError = e.userMessage("Could not $action this project.")
            } catch (e: Exception) {
                dispatchError = e.userMessage("Could not $action this project.")
            } finally {
                dispatching = false
            }
        }
    }

    ProjectDetailScreen(
        state = state,
        modifier = modifier,
        onBack = onBack,
        onAck = { dispatch("ack", "Acknowledged.") },
        onSnooze = { dispatch("snooze", "Snoozed for 24h.") },
        dispatching = dispatching,
        dispatchError = dispatchError,
        dispatchSuccessMessage = dispatchSuccess,
    )
}
