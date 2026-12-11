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
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextOverflow
import app.commandem.android.data.AccessModes
import app.commandem.android.data.ApiException
import app.commandem.android.data.PendingApproval
import app.commandem.android.data.SteerIdMemory
import app.commandem.android.data.chatTurnFlags
import app.commandem.android.data.visibleApproval
import androidx.compose.runtime.collectAsState
import app.commandem.android.data.AccessModeStore
import app.commandem.android.data.AccessSwitchResult
import app.commandem.android.data.ChatAccessController
import app.commandem.android.data.ChatEvent
import app.commandem.android.data.InMemoryAccessModeStore
import app.commandem.android.data.InMemorySecuritySettingsStore
import app.commandem.android.data.OwnerAuthResult
import app.commandem.android.data.OwnerGate
import app.commandem.android.data.OwnerUnlockSession
import app.commandem.android.data.decideApproval
import app.commandem.android.data.ChatTurnState
import app.commandem.android.data.CommandemApi
import app.commandem.android.data.MutationAccess
import app.commandem.android.data.QueueDefaults
import app.commandem.android.data.fold
import app.commandem.android.model.AdmiralLane
import app.commandem.android.model.ChatMessage
import app.commandem.android.model.ApprovalsResponse
import app.commandem.android.model.OwnerStep
import app.commandem.android.model.OwnerStepsResponse
import app.commandem.android.data.AdmiralComposer
import app.commandem.android.data.OwnerStepOutcome
import app.commandem.android.model.ChatSession
import app.commandem.android.model.ChatSessionsResponse
import app.commandem.android.model.InboxResponse
import app.commandem.android.model.ProjectDetail
import app.commandem.android.model.QueueResponse
import app.commandem.android.model.RoadmapResponse
import app.commandem.android.model.StatusResponse
import app.commandem.android.ui.adaptive.NavChrome
import java.time.Instant
import java.util.UUID
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.launch
import kotlinx.coroutines.CancellationException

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
 * Actual HTTP rejections retain the server's message. Capability refusals
 * describe the authenticated health response or its uncertainty locally;
 * they never invent an HTTP 403 that the server did not return.
 */
private fun Exception.userMessage(fallback: String): String = ReadFailure.reason(this, fallback)

/** Screens begin with unknown authority. A failed probe never enables actions. */
@Composable
private fun rememberMutationAccess(api: CommandemApi): MutationAccess {
    var access by remember(api) { mutableStateOf(MutationAccess.Unknown) }
    LaunchedEffect(api) {
        access = try {
            api.mutationAccess()
        } catch (error: CancellationException) {
            throw error
        } catch (error: Exception) {
            MutationAccess(reason = error.userMessage("Could not verify this device's permissions."))
        }
    }
    return access
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun HomeScreenHost(
    api: CommandemApi,
    modifier: Modifier = Modifier,
    colorBlindSafe: Boolean = false,
    navChrome: NavChrome = NavChrome.BOTTOM_BAR,
    onProjectClick: (String) -> Unit = {},
    onOpenBots: (() -> Unit)? = null,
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
            navChrome = navChrome,
            onRefresh = { refreshToken++ },
            onProjectClick = onProjectClick,
            onOpenBots = onOpenBots,
        )
        is LoadState.Loading -> Scaffold(modifier = modifier, topBar = { TopAppBar(title = { Text("Commandem", maxLines = 1, overflow = TextOverflow.Ellipsis) }) }) { _ ->
            LoadingBox(Modifier.fillMaxSize())
        }
        is LoadState.Error -> Scaffold(
            modifier = modifier,
            topBar = {
                TopAppBar(
                    title = { Text("Commandem", maxLines = 1, overflow = TextOverflow.Ellipsis) },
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

/**
 * Loads the three existing feeds (status attention, approvals, inbox) and
 * merges them with [needsYouRows]. A feed that fails to load is skipped as long
 * as another one loaded; the tab errors only when all three fail. "Open" is
 * navigation, so it is handed to [onOpenProject] instead of dispatched.
 */
@Composable
fun NeedsYouScreenHost(
    api: CommandemApi,
    modifier: Modifier = Modifier,
    ownerGate: OwnerGate = rememberUnavailableOwnerGate(),
    onOpenProject: (String) -> Unit = {},
    onOpenSteps: (() -> Unit)? = null,
    onOpenAdmiral: (() -> Unit)? = null,
) {
    val access = rememberMutationAccess(api)
    var state by remember(api) { mutableStateOf<LoadState<List<NeedsYouRow>>>(LoadState.Loading) }
    var busyKey by remember(api) { mutableStateOf<String?>(null) }
    var error by remember(api) { mutableStateOf<String?>(null) }
    var partial by remember(api) { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()

    suspend fun load() {
        val loaded = needsYouLoad(
            approvals = readResult { api.approvals().approvals },
            attention = readResult { api.status().attention },
            inbox = readResult { api.inbox().items },
        )
        state = loaded.state
        partial = loaded.partial
    }
    var retryToken by remember { mutableIntStateOf(0) }
    LaunchedEffect(retryToken, api) { load() }

    fun act(key: String, fallback: String, block: suspend () -> OwnerAuthResult?) {
        if (busyKey != null) return
        error = null
        busyKey = key
        scope.launch {
            try {
                val result = block()
                if (result is OwnerAuthResult.Failed) error = result.message else if (result !is OwnerAuthResult.Canceled) load()
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                error = e.userMessage(fallback)
            } finally {
                busyKey = null
            }
        }
    }

    ProvideReadRetry(onRetry = { retryToken++ }) {
        NeedsYouScreen(
            state = state,
            modifier = modifier,
            mutationAccess = access,
            busyKey = busyKey,
            error = error,
            partial = partial,
            onApprove = { id -> act("approval:$id", "Could not record that decision.") { approveOnce(api, ownerGate, id) } },
            onDeny = { id -> act("approval:$id", "Could not record that decision.") { denyOnce(api, ownerGate, id) } },
            onProjectAction = { action, project ->
                if (action == ProjectAction.OPEN) onOpenProject(project)
                else act("project:$project", "Could not ${action.verb} this project.") { runProjectAction(api, action, project); null }
            },
            onOpenSteps = onOpenSteps,
            onOpenAdmiral = onOpenAdmiral,
        )
    }
}

/**
 * Loads recent sessions for the projects the status endpoint lists (attention
 * first, at most [CHAT_PROJECT_FANOUT]) and flattens them with [chatRows]. A
 * project whose sessions fail to load is skipped; the tab errors only when the
 * project list itself cannot be read.
 */
@Composable
fun ChatsScreenHost(
    api: CommandemApi,
    modifier: Modifier = Modifier,
    onOpenChat: (project: String, sessionId: String) -> Unit = { _, _ -> },
) {
    var state by remember(api) { mutableStateOf<LoadState<List<ChatRow>>>(LoadState.Loading) }
    var partial by remember(api) { mutableStateOf<String?>(null) }
    var retryToken by remember { mutableIntStateOf(0) }
    LaunchedEffect(retryToken, api) {
        state = LoadState.Loading
        val statusRead = readResult { api.status() }
        val status = statusRead.getOrNull()
        if (status == null) {
            state = LoadState.Error(ReadFailure.reason(statusRead.exceptionOrNull()!!, "Could not load chats."))
            partial = null
        } else {
            val names = (status.attention + status.active + status.idle).map { it.name }.distinct().take(CHAT_PROJECT_FANOUT)
            val perProject = coroutineScope {
                names.map { name -> async { name to readResult { api.sessions(name).sessions } } }.awaitAll()
            }
            val loaded = chatsLoad(perProject)
            state = loaded.state
            partial = loaded.partial
        }
    }
    ProvideReadRetry(onRetry = { retryToken++ }) {
        ChatsScreen(state = state, modifier = modifier, partial = partial, onOpen = { onOpenChat(it.project, it.session.id) })
    }
}

private const val CHAT_PROJECT_FANOUT = 12

@Composable
fun InboxScreenHost(api: CommandemApi, modifier: Modifier = Modifier, onBack: () -> Unit = {}) {
    var state by remember(api) { mutableStateOf<LoadState<InboxResponse>>(LoadState.Loading) }
    var retryToken by remember { mutableIntStateOf(0) }
    LaunchedEffect(retryToken, api) {
        state = LoadState.Loading
        state = try {
            LoadState.Loaded(api.inbox())
        } catch (e: ApiException) {
            LoadState.Error(e.userMessage("Could not load the inbox."))
        } catch (e: Exception) {
            LoadState.Error(e.userMessage("Could not load the inbox."))
        }
    }
    ProvideReadRetry(onRetry = { retryToken++ }) {
        InboxScreen(state = state, modifier = modifier, onBack = onBack)
    }
}

@Composable
fun QueueScreenHost(api: CommandemApi, modifier: Modifier = Modifier, onBack: () -> Unit = {}) {
    val access = rememberMutationAccess(api)
    var state by remember(api) { mutableStateOf<LoadState<QueueResponse>>(LoadState.Loading) }
    var limit by remember(api) { mutableIntStateOf(QueueDefaults.DEFAULT_LIMIT) }
    var loadingMore by remember(api) { mutableStateOf(false) }
    var killingRunId by remember(api) { mutableStateOf<String?>(null) }
    var killError by remember(api) { mutableStateOf<String?>(null) }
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

    var retryToken by remember { mutableIntStateOf(0) }
    LaunchedEffect(retryToken, api) { load(QueueDefaults.DEFAULT_LIMIT, isLoadMore = false) }

    val loaded = state as? LoadState.Loaded
    val canLoadMore = loaded != null &&
        loaded.value.runs.size < loaded.value.total &&
        limit < QueueDefaults.MAX_LIMIT

    ProvideReadRetry(onRetry = { retryToken++ }) {
        QueueScreen(
            mutationAccess = access,
            state = state,
            modifier = modifier,
            onBack = onBack,
            onLoadMore = { scope.launch { load(nextQueueLimit(limit), isLoadMore = true) } },
            canLoadMore = canLoadMore,
            loadingMore = loadingMore,
            killingRunId = killingRunId,
            killError = killError,
            onKill = { runId ->
                killError = null
                killingRunId = runId
                scope.launch {
                    try {
                        api.dispatch(action = "kill", flags = mapOf("run" to runId))
                        load(limit, isLoadMore = false)
                    } catch (e: ApiException) {
                        killError = e.userMessage("Could not kill that run.")
                    } catch (e: Exception) {
                        killError = e.userMessage("Could not kill that run.")
                    } finally {
                        killingRunId = null
                    }
                }
            },
        )
    }
}

@Composable
fun ProjectDetailScreenHost(
    api: CommandemApi,
    projectName: String,
    modifier: Modifier = Modifier,
    onBack: () -> Unit = {},
    onOpenChat: () -> Unit = {},
    onOpenSection: (ProjectSection) -> Unit = {},
) {
    val access = rememberMutationAccess(api)
    var state by remember(api, projectName) { mutableStateOf<LoadState<ProjectDetail>>(LoadState.Loading) }
    var dispatching by remember(projectName) { mutableStateOf(false) }
    var dispatchError by remember(projectName) { mutableStateOf<String?>(null) }
    var dispatchSuccess by remember(projectName) { mutableStateOf<String?>(null) }
    var enqueuing by remember(projectName) { mutableStateOf(false) }
    val scope = rememberCoroutineScope()

    var retryToken by remember { mutableIntStateOf(0) }
    LaunchedEffect(retryToken, api, projectName) {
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

    ProvideReadRetry(onRetry = { retryToken++ }) {
        ProjectDetailScreen(
            mutationAccess = access,
            state = state,
            modifier = modifier,
            onBack = onBack,
            onAck = { dispatch("ack", "Acknowledged.") },
            onSnooze = { dispatch("snooze", "Snoozed for 24h.") },
            dispatching = dispatching,
            dispatchError = dispatchError,
            dispatchSuccessMessage = dispatchSuccess,
            onOpenChat = onOpenChat,
            onOpenSection = onOpenSection,
            enqueuing = enqueuing,
            onEnqueue = { task ->
                enqueuing = true
                dispatchError = null
                dispatchSuccess = null
                scope.launch {
                    try {
                        api.dispatch(action = "enqueue", project = projectName, flags = mapOf("task" to task))
                        dispatchSuccess = "Queued."
                    } catch (e: ApiException) {
                        dispatchError = e.userMessage("Could not queue that task.")
                    } catch (e: Exception) {
                        dispatchError = e.userMessage("Could not queue that task.")
                    } finally {
                        enqueuing = false
                    }
                }
            },
        )
    }
}

/**
 * Loads pending approvals and sends decisions. Allow and Deny go straight
 * out; an "Always allow" scope goes through [decideApproval], which asks
 * [ownerGate] first and sends nothing when the check fails or is canceled.
 */
@Composable
fun ApprovalsScreenHost(
    api: CommandemApi,
    modifier: Modifier = Modifier,
    onBack: () -> Unit = {},
    ownerGate: OwnerGate = rememberUnavailableOwnerGate(),
    onOpenSettings: () -> Unit = {},
) {
    val access = rememberMutationAccess(api)
    var state by remember(api) { mutableStateOf<LoadState<ApprovalsResponse>>(LoadState.Loading) }
    var decidingId by remember(api) { mutableStateOf<String?>(null) }
    var decidingError by remember(api) { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    val checkRequired by ownerGate.required.collectAsState()
    val unlocked by ownerGate.session.unlocked.collectAsState()

    suspend fun load() {
        state = try {
            LoadState.Loaded(api.approvals())
        } catch (e: ApiException) {
            LoadState.Error(e.userMessage("Could not load approvals."))
        } catch (e: Exception) {
            LoadState.Error(e.userMessage("Could not load approvals."))
        }
    }

    var retryToken by remember { mutableIntStateOf(0) }
    LaunchedEffect(retryToken, api) { load() }

    fun decide(id: String, decision: String, rememberScope: String) {
        if (decidingId != null) return
        decidingError = null
        decidingId = id
        scope.launch {
            try {
                when (val result = decideApproval(api, ownerGate, id, decision, rememberScope)) {
                    is OwnerAuthResult.Success -> load()
                    is OwnerAuthResult.Failed -> decidingError = result.message
                    is OwnerAuthResult.Canceled -> Unit
                }
            } catch (e: ApiException) {
                decidingError = e.userMessage("Could not record that decision.")
            } catch (e: Exception) {
                decidingError = e.userMessage("Could not record that decision.")
            } finally {
                decidingId = null
            }
        }
    }

    ProvideReadRetry(onRetry = { retryToken++ }) {
        ApprovalsScreen(
            mutationAccess = access,
            state = state,
            modifier = modifier,
            onBack = onBack,
            decidingId = decidingId,
            decidingError = decidingError,
            onDecide = { id, decision -> decide(id, decision, "") },
            onAlwaysAllow = { id, rememberScope -> decide(id, "allow", rememberScope) },
            sessionUnlocked = checkRequired && unlocked,
            onLockNow = { ownerGate.session.lockNow() },
            onOpenSettings = onOpenSettings,
        )
    }
}

/** Owns the Security setting: turning it off runs one owner check first. */
@Composable
fun SettingsScreenHost(
    ownerGate: OwnerGate,
    modifier: Modifier = Modifier,
    onBack: () -> Unit = {},
    showPrivacyPolicy: Boolean = true,
) {
    val required by ownerGate.required.collectAsState()
    val unlocked by ownerGate.session.unlocked.collectAsState()
    var error by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    SettingsScreen(
        requireOwnerCheck = required,
        onRequireOwnerCheckChange = { on ->
            error = null
            scope.launch {
                val result = ownerGate.setRequired(on, "Confirm it is you to turn off this check")
                if (result is OwnerAuthResult.Failed) error = result.message
            }
        },
        modifier = modifier,
        error = error,
        sessionUnlocked = required && unlocked,
        onLockNow = { ownerGate.session.lockNow() },
        onBack = onBack,
        showPrivacyPolicy = showPrivacyPolicy,
    )
}

/**
 * The default gate for previews and tests that pass none: the setting is
 * off, and if it is turned on every check fails, so nothing is ever
 * unlocked by a host that forgot to pass the real gate.
 */
@Composable
fun rememberUnavailableOwnerGate(): OwnerGate = remember {
    OwnerGate(
        InMemorySecuritySettingsStore(),
        OwnerUnlockSession(
            authenticator = { OwnerAuthResult.Failed("The screen lock check is not available here.") },
            now = { 0L },
        ),
    )
}

@Composable
fun RoadmapScreenHost(api: CommandemApi, modifier: Modifier = Modifier, onBack: () -> Unit = {}) {
    var state by remember(api) { mutableStateOf<LoadState<RoadmapResponse>>(LoadState.Loading) }
    var retryToken by remember { mutableIntStateOf(0) }
    LaunchedEffect(retryToken, api) {
        state = try {
            LoadState.Loaded(api.roadmap())
        } catch (e: ApiException) {
            LoadState.Error(e.userMessage("Could not load the roadmap."))
        } catch (e: Exception) {
            LoadState.Error(e.userMessage("Could not load the roadmap."))
        }
    }
    ProvideReadRetry(onRetry = { retryToken++ }) {
        RoadmapScreen(state = state, modifier = modifier, onBack = onBack)
    }
}

@Composable
fun ChatSessionsScreenHost(
    api: CommandemApi,
    projectName: String,
    modifier: Modifier = Modifier,
    onBack: () -> Unit = {},
    onSessionClick: (ChatSession) -> Unit = {},
    onNewChat: () -> Unit = {},
) {
    val access = rememberMutationAccess(api)
    var state by remember(api, projectName) { mutableStateOf<LoadState<ChatSessionsResponse>>(LoadState.Loading) }
    var retryToken by remember { mutableIntStateOf(0) }
    LaunchedEffect(retryToken, api, projectName) {
        state = LoadState.Loading
        state = try {
            LoadState.Loaded(api.sessions(projectName))
        } catch (e: ApiException) {
            LoadState.Error(e.userMessage("Could not load this project's chats."))
        } catch (e: Exception) {
            LoadState.Error(e.userMessage("Could not load this project's chats."))
        }
    }
    ProvideReadRetry(onRetry = { retryToken++ }) {
        ChatSessionsScreen(
            mutationAccess = access,
            projectName = projectName,
            state = state,
            modifier = modifier,
            onBack = onBack,
            onSessionClick = onSessionClick,
            onNewChat = onNewChat,
        )
    }
}

/**
 * Owns a chat session's transcript + the live turn: loads history (when
 * [sessionId] is non-null), streams a sent turn through
 * [CommandemApi.sendChatTurn], and folds each [ChatEvent] via
 * [app.commandem.android.data.fold] into the still-accumulating
 * assistant reply shown while [sending]. [onSessionStarted] fires once
 * with the SERVER-assigned session id the first time a new chat gets one
 * (so the caller can update the back-stack / session list without this
 * host needing navigation knowledge of its own).
 */
@Composable
fun ChatScreenHost(
    api: CommandemApi,
    projectName: String,
    sessionId: String?,
    modifier: Modifier = Modifier,
    onBack: () -> Unit = {},
    onSessionStarted: (String) -> Unit = {},
    agent: String = "claude",
    accessModeStore: AccessModeStore = remember { InMemoryAccessModeStore() },
    ownerGate: OwnerGate = rememberUnavailableOwnerGate(),
    onOpenSettings: () -> Unit = {},
) {
    val access = rememberMutationAccess(api)
    // The chat's Access mode: loaded from the store for this chat, changed
    // only through the controller (agent rules + the owner check for Full),
    // and sent as `mode` on every turn below.
    val accessController = remember(agent, projectName, sessionId, accessModeStore, ownerGate) {
        ChatAccessController(agent, projectName, sessionId, accessModeStore, ownerGate)
    }
    var accessMode by remember(accessController) { mutableStateOf(accessController.mode) }
    var accessError by remember(accessController) { mutableStateOf<String?>(null) }
    val checkRequired by ownerGate.required.collectAsState()
    val unlocked by ownerGate.session.unlocked.collectAsState()
    var messages by remember(api, sessionId) { mutableStateOf<List<ChatMessage>>(emptyList()) }
    var currentSessionId by remember(sessionId) { mutableStateOf(sessionId) }
    var loadState by remember(sessionId) {
        mutableStateOf<LoadState<Unit>>(if (sessionId != null) LoadState.Loading else LoadState.Loaded(Unit))
    }
    // rememberSaveable (owner, 2026-10-21: fold-layout optimization --
    // "preserve ... an in-progress chat draft"): MainActivity's
    // configChanges keeps the whole composition alive across an
    // ordinary fold/unfold, but this is the deeper, universal fix --
    // it also survives the rarer case a plain `remember` cannot (the
    // OS reclaiming a backgrounded process and restoring it from its
    // saved Bundle), the same guarantee NavController's own back stack
    // and Compose foundation's `rememberLazyListState` already give
    // navigation and scroll position.
    var draft by rememberSaveable(sessionId) { mutableStateOf("") }
    var sending by remember(sessionId) { mutableStateOf(false) }
    var sendError by remember(sessionId) { mutableStateOf<String?>(null) }
    var streamingText by remember(sessionId) { mutableStateOf<String?>(null) }
    var pendingApproval by remember(sessionId) { mutableStateOf<PendingApproval?>(null) }
    var approvalError by remember(sessionId) { mutableStateOf<String?>(null) }
    // The running turn's idempotency key: it is the decision channel key.
    var activeTurnKey by remember(sessionId) { mutableStateOf<String?>(null) }
    var approvalBusy by remember(sessionId) { mutableStateOf(false) }
    var approvalNote by remember(sessionId) { mutableStateOf<String?>(null) }
    // Ids answered whose confirm_resolved has not arrived: never show them again.
    val answeredApprovals = remember(sessionId) { mutableSetOf<String>() }
    val steerIds = remember(sessionId) { SteerIdMemory() }
    var canSteer by remember(sessionId) { mutableStateOf(false) }
    var steerError by remember(sessionId) { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()

    var retryToken by remember { mutableIntStateOf(0) }
    LaunchedEffect(retryToken, api, sessionId) {
        if (sessionId == null) {
            messages = emptyList()
            loadState = LoadState.Loaded(Unit)
            return@LaunchedEffect
        }
        loadState = LoadState.Loading
        loadState = try {
            val transcript = api.sessionMessages(projectName, sessionId)
            messages = transcript.messages
            LoadState.Loaded(Unit)
        } catch (e: ApiException) {
            LoadState.Error(e.userMessage("Could not load this chat."))
        } catch (e: Exception) {
            LoadState.Error(e.userMessage("Could not load this chat."))
        }
    }

    fun steer(text: String) {
        val key = activeTurnKey ?: return
        val trimmed = text.trim()
        if (trimmed.isEmpty() || trimmed.startsWith("/")) {
            steerError = "A correction is plain text and cannot start with a slash."
            return
        }
        steerError = null
        draft = ""
        scope.launch {
            try {
                api.chatSteer(key, steerIds.idFor(trimmed), trimmed)
                steerIds.succeeded()
            } catch (e: Exception) {
                draft = trimmed
                steerError = e.userMessage("Could not send that correction.")
            }
        }
    }

    fun send(text: String) {
        if (sending && canSteer) {
            steer(text)
            return
        }
        val trimmed = text.trim()
        if (trimmed.isEmpty() || sending) return
        if (!access.canMutate) {
            sendError = access.reason ?: "This device cannot send messages."
            return
        }
        messages = messages + ChatMessage(role = "user", text = trimmed, ts = Instant.now(), details = emptyList())
        draft = ""
        sendError = null
        sending = true
        streamingText = ""
        val idempotencyKey = UUID.randomUUID().toString()
        activeTurnKey = idempotencyKey
        answeredApprovals.clear()
        approvalError = null
        approvalNote = null
        steerError = null
        val resumeId = currentSessionId
        val flags = chatTurnFlags(agent, accessController.mode)
        scope.launch {
            var turn = ChatTurnState()
            try {
                api.sendChatTurn(
                    project = projectName,
                    resume = resumeId ?: "",
                    message = trimmed,
                    idempotencyKey = idempotencyKey,
                    agent = agent,
                    mode = accessController.mode,
                    // Mirrors the server: approval in Ask mode, steering with it on Claude or Codex.
                    approve = flags.approve,
                    steering = flags.steering,
                ) { event ->
                    turn = turn.fold(event)
                    streamingText = turn.assistantText
                    val shown = turn.visibleApproval(answeredApprovals)
                    if (shown?.confirmId != pendingApproval?.confirmId) {
                        approvalError = null
                        approvalNote = null
                    }
                    pendingApproval = shown
                    canSteer = turn.canSteer
                    turn.steerError?.let { steerError = it }
                    val newSessionId = turn.sessionId
                    if (newSessionId != null && newSessionId != currentSessionId) {
                        currentSessionId = newSessionId
                        // Save the mode under the new id before the caller
                        // re-opens this chat by that id.
                        accessController.bindSession(newSessionId)
                        if (resumeId == null) onSessionStarted(newSessionId)
                    }
                }
            } catch (e: ApiException) {
                turn = turn.copy(error = e.userMessage("Could not send that message."))
            } catch (e: Exception) {
                turn = turn.copy(error = e.userMessage("Could not send that message."))
            }
            sending = false
            streamingText = null
            pendingApproval = null
            approvalError = null
            approvalNote = null
            approvalBusy = false
            steerError = null
            canSteer = false
            activeTurnKey = null
            if (turn.error != null) {
                sendError = turn.error
            } else if (turn.assistantText.isNotBlank()) {
                messages = messages + ChatMessage(
                    role = "assistant",
                    text = turn.assistantText,
                    ts = Instant.now(),
                    details = emptyList(),
                )
            }
        }
    }

    ProvideReadRetry(onRetry = { retryToken++ }) {
        ChatScreen(
            mutationAccess = access,
            title = projectName,
            messages = messages,
            loadState = loadState,
            draft = draft,
            onDraftChange = { draft = it },
            onSend = { send(draft) },
            onOptionSelected = { option -> send(option) },
            streamingAssistantText = streamingText,
            sending = sending,
            sendError = sendError,
            pendingApproval = pendingApproval,
            approvalError = approvalError,
            approvalBusy = approvalBusy,
            approvalNote = approvalNote,
            canSteer = canSteer,
            steerError = steerError,
            onApprovalChoice = { choice ->
                val key = activeTurnKey
                val pending = pendingApproval
                if (key != null && pending != null && !approvalBusy) {
                    approvalError = null
                    approvalBusy = true
                    scope.launch {
                        try {
                            api.chatDecision(key, pending.confirmId, choice.decision, choice.scope)
                            answeredApprovals.add(pending.confirmId)
                            pendingApproval = null
                            // "Sent": the server only confirms the answer reached the turn.
                            approvalNote = "Sent: ${choice.label}."
                        } catch (e: Exception) {
                            approvalError = e.userMessage("Could not send that answer.")
                        }
                        approvalBusy = false
                    }
                }
            },
            modifier = modifier,
            onBack = onBack,
            accessAgent = agent,
            accessMode = accessMode,
            onAccessModeSelected = { requested ->
                accessError = null
                scope.launch {
                    when (val result = accessController.select(requested)) {
                        is AccessSwitchResult.Applied -> accessMode = result.mode
                        is AccessSwitchResult.Refused -> accessError = result.reason
                        is AccessSwitchResult.Canceled -> Unit
                    }
                }
            },
            accessError = accessError,
            sessionUnlocked = checkRequired && unlocked,
            onLockNow = { ownerGate.session.lockNow() },
            onOpenSettings = onOpenSettings,
        )
    }
}

/** Loads Your steps and sends answers and Done through the server's own record path. */
@Composable
fun YourStepsScreenHost(api: CommandemApi, modifier: Modifier = Modifier, onBack: () -> Unit = {}) {
    val access = rememberMutationAccess(api)
    var state by remember(api) { mutableStateOf<LoadState<OwnerStepsResponse>>(LoadState.Loading) }
    var busyId by remember(api) { mutableStateOf<String?>(null) }
    var notice by remember(api) { mutableStateOf<String?>(null) }
    var error by remember(api) { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()

    suspend fun load() {
        state = try {
            LoadState.Loaded(api.ownerSteps())
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            LoadState.Error(e.userMessage("Could not load your steps."))
        }
    }
    var retryToken by remember { mutableIntStateOf(0) }
    LaunchedEffect(retryToken, api) { load() }

    fun send(step: OwnerStep, fallback: String, block: suspend () -> String) {
        if (busyId != null) return
        error = null
        notice = null
        busyId = step.id
        scope.launch {
            try {
                notice = block()
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                error = e.userMessage(fallback)
            } finally {
                busyId = null
            }
            // A conflict or a stale list is fixed by reading the steps again.
            load()
        }
    }

    ProvideReadRetry(onRetry = { retryToken++ }) {
        YourStepsScreen(
            state = state,
            modifier = modifier,
            onBack = onBack,
            mutationAccess = access,
            busyId = busyId,
            notice = notice,
            error = error,
            onAnswer = { step, index ->
                send(step, "Could not record that answer.") {
                    OwnerStepOutcome.answered(api.answerOwnerStep(step.id, index, step.optionsHash))
                }
            },
            onDone = { step ->
                send(step, "Could not mark that done.") {
                    api.markOwnerStepDone(step.id)
                    OwnerStepOutcome.DONE
                }
            },
        )
    }
}

/** Reads where the Admiral stands and stages one note at a time for it. */
@Composable
fun AdmiralScreenHost(api: CommandemApi, modifier: Modifier = Modifier, onBack: () -> Unit = {}) {
    val access = rememberMutationAccess(api)
    var state by remember(api) { mutableStateOf<LoadState<AdmiralLane>>(LoadState.Loading) }
    var sending by remember(api) { mutableStateOf(false) }
    val composer = remember(api) { AdmiralComposer(api) { e -> e.userMessage("Could not send that note.") } }
    var draft by remember(api) { mutableStateOf("") }
    var error by remember(api) { mutableStateOf<String?>(null) }
    var sent by remember(api) { mutableStateOf(listOf<String>()) }
    var messages by remember(api) { mutableStateOf(listOf<ChatMessage>()) }
    val scope = rememberCoroutineScope()

    suspend fun load() {
        state = try {
            val lane = api.admiral()
            // The replies are a read of their own: if they fail, the state and
            // the note box still work, so the failure is dropped here.
            messages = try {
                api.admiralTranscript(lane)
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
                messages
            }
            LoadState.Loaded(lane)
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            LoadState.Error(e.userMessage("Could not reach the Admiral."))
        }
    }
    var retryToken by remember { mutableIntStateOf(0) }
    LaunchedEffect(retryToken, api) { load() }

    ProvideReadRetry(onRetry = { retryToken++ }) {
        AdmiralScreen(
            state = state,
            sent = sent,
            messages = messages,
            modifier = modifier,
            onBack = onBack,
            mutationAccess = access,
            draft = draft,
            onDraftChange = { draft = it },
            sending = sending,
            error = error,
            onSay = {
                if (!sending) {
                    sending = true
                    composer.draft = draft
                    scope.launch {
                        try {
                            composer.send()
                            // The draft is cleared only when the note was staged.
                            draft = composer.draft
                            error = composer.error
                            sent = composer.sent.toList()
                        } finally {
                            sending = false
                        }
                        load()
                    }
                }
            },
        )
    }
}
