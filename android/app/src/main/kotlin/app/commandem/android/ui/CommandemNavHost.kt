package app.commandem.android.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Email
import androidx.compose.material.icons.filled.Home
import androidx.compose.material.icons.filled.Info
import androidx.compose.material.icons.filled.Notifications
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.TextButton
import androidx.compose.material3.Text
import androidx.compose.material3.adaptive.navigationsuite.NavigationSuiteScaffold
import androidx.compose.material3.adaptive.navigationsuite.NavigationSuiteType
import androidx.compose.material3.windowsizeclass.ExperimentalMaterial3WindowSizeClassApi
import androidx.compose.material3.windowsizeclass.WindowSizeClass
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.DpSize
import androidx.compose.ui.unit.dp
import androidx.navigation.NavController
import androidx.navigation.NavType
import androidx.navigation.compose.NavHost
import androidx.navigation.compose.composable
import androidx.navigation.compose.currentBackStackEntryAsState
import androidx.navigation.compose.rememberNavController
import androidx.navigation.navArgument
import app.commandem.android.data.AccessModeStore
import app.commandem.android.data.InMemoryAccessModeStore
import app.commandem.android.data.IncomingPairingLink
import app.commandem.android.data.OwnerGate
import app.commandem.android.data.PairingScanner
import app.commandem.android.data.CommandemApi
import app.commandem.android.data.ConnectChangeStreamSource
import app.commandem.android.data.Connection
import app.commandem.android.data.CredentialStore
import app.commandem.android.data.HttpCommandemApi
import app.commandem.android.data.commandemApiFor
import app.commandem.android.data.pairDevice
import app.commandem.android.ui.adaptive.FoldPosture
import app.commandem.android.ui.adaptive.NavChrome
import app.commandem.android.ui.adaptive.navChromeFor
import app.commandem.android.ui.adaptive.paneArrangementFor
import java.net.URLDecoder
import java.net.URLEncoder

/**
 * The app's whole navigation graph: Setup (first run / re-auth) -> Home
 * (status) -> Inbox / Queue / a project's detail. [credentialStore] is the
 * single source of truth for "is this app configured" -- loaded once at
 * entry, written on a successful [SetupScreen] connect, cleared by a
 * future sign-out affordance (not yet wired to any screen in P1; deferred
 * alongside multi-profile support, see android/README.md).
 *
 * [apiFactory] is a test seam: SwiftUI's/iOS's equivalent is
 * `CommandemAPI`'s own `demo`/explicit-init constructor params (ios/
 * Sources/CommandemAPI.swift) -- here a fake [CommandemApi] can be
 * injected for a future Compose UI test without a real server.
 *
 * [windowSizeClass] and [foldPosture] (owner, 2026-10-21: fold-layout
 * optimization) drive the adaptive chrome: a [NavigationSuiteScaffold]
 * around the top-level destinations (bottom bar on
 * [app.commandem.android.ui.adaptive.NavChrome.BOTTOM_BAR], a rail on
 * [app.commandem.android.ui.adaptive.NavChrome.RAIL]) and, for Home
 * specifically, [HomeAdaptiveHost]'s list+detail split. Both default to
 * the smallest/flattest case (a compact phone, no fold in play) so every
 * existing call site -- and this file's own previous behavior -- is
 * unchanged when a caller doesn't pass them.
 */
@OptIn(ExperimentalMaterial3WindowSizeClassApi::class)
@Composable
fun CommandemNavHost(
    credentialStore: CredentialStore,
    modifier: Modifier = Modifier,
    apiFactory: (Connection) -> CommandemApi = { HttpCommandemApi(it) },
    windowSizeClass: WindowSizeClass = WindowSizeClass.calculateFromSize(DpSize(360.dp, 640.dp)),
    foldPosture: FoldPosture = FoldPosture.FLAT,
    accessModeStore: AccessModeStore = remember { InMemoryAccessModeStore() },
    ownerGate: OwnerGate = rememberUnavailableOwnerGate(),
    demoApiFactory: (() -> CommandemApi)? = null,
    scanner: PairingScanner? = null,
    pairingLink: IncomingPairingLink? = null,
) {
    var inDemo by rememberSaveable { mutableStateOf(false) }
    // A pairing link opened from outside leaves the offline sample so the
    // setup form can show it.
    LaunchedEffect(pairingLink) { if (pairingLink != null) inDemo = false }
    val demoApi = remember(inDemo) { if (inDemo) demoApiFactory?.invoke() else null }
    Column(if (demoApi == null) modifier else modifier.statusBarsPadding()) {
        if (demoApi != null) {
            Row(
                Modifier.fillMaxWidth().padding(horizontal = 16.dp),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text("Demo · Sample data", style = MaterialTheme.typography.labelLarge)
                TextButton(onClick = { inDemo = false }) { Text("Exit demo") }
            }
        }
        key(demoApi != null) {
            CommandemNavigation(
                credentialStore, Modifier.weight(1f), apiFactory, windowSizeClass, foldPosture,
                if (demoApi == null) accessModeStore else remember { InMemoryAccessModeStore() },
                if (demoApi == null) ownerGate else rememberUnavailableOwnerGate(),
                demoApi, onTryDemo = if (demoApiFactory == null) null else { { inDemo = true } },
                scanner = scanner,
                pairingLink = pairingLink,
            )
        }
    }
}

@OptIn(ExperimentalMaterial3WindowSizeClassApi::class)
@Composable
private fun CommandemNavigation(
    credentialStore: CredentialStore,
    modifier: Modifier,
    apiFactory: (Connection) -> CommandemApi,
    windowSizeClass: WindowSizeClass,
    foldPosture: FoldPosture,
    accessModeStore: AccessModeStore,
    ownerGate: OwnerGate,
    demoApi: CommandemApi?,
    onTryDemo: (() -> Unit)?,
    scanner: PairingScanner?,
    pairingLink: IncomingPairingLink?,
) {
    val navController = rememberNavController()
    var connection by remember { mutableStateOf(if (demoApi == null) credentialStore.load() else null) }
    val api = remember(connection, demoApi) { commandemApiFor(demoApi, connection, apiFactory) }
    val startDestination = remember { if (api == null) Routes.SETUP else Routes.NEEDS_YOU }

    val backStackEntry by navController.currentBackStackEntryAsState()
    val currentRoute = backStackEntry?.destination?.route
    val isTopLevelRoute = currentRoute != null && currentRoute in Routes.TOP_LEVEL
    val navChrome = navChromeFor(windowSizeClass.widthSizeClass)
    val navSuiteType = when (navChrome) {
        NavChrome.BOTTOM_BAR -> NavigationSuiteType.NavigationBar
        NavChrome.RAIL -> NavigationSuiteType.NavigationRail
    }
    val paneArrangement = paneArrangementFor(windowSizeClass.widthSizeClass, foldPosture)

    NavigationSuiteScaffold(
        modifier = modifier,
        navigationSuiteItems = {
            if (isTopLevelRoute) {
                topLevelDestinations.forEach { destination ->
                    item(
                        selected = currentRoute == destination.route,
                        onClick = { navController.navigateTopLevel(destination.route) },
                        icon = { Icon(destination.icon, contentDescription = destination.label) },
                        label = { Text(destination.label) },
                    )
                }
            }
        },
        layoutType = navSuiteType,
    ) {
    LaunchedEffect(pairingLink) {
        if (pairingLink != null && demoApi == null) {
            navController.navigate(Routes.SETUP) { launchSingleTop = true }
        }
    }
    NavHost(navController = navController, startDestination = startDestination) {
        if (demoApi == null) composable(Routes.SETUP) {
            SetupScreen(
                testConnection = { candidate -> apiFactory(candidate).status() },
                pair = { baseUrl, code, name, pin -> pairDevice(baseUrl, code, name, pin) },
                onTryDemo = onTryDemo,
                scanner = scanner,
                pairingLink = pairingLink,
                onConnected = { candidate ->
                    credentialStore.save(candidate)
                    connection = candidate
                    navController.navigate(Routes.NEEDS_YOU) {
                        popUpTo(Routes.SETUP) { inclusive = true }
                    }
                },
            )
        }
        composable(Routes.NEEDS_YOU) {
            val currentApi = api
            if (currentApi != null) {
                NeedsYouScreenHost(
                    api = currentApi,
                    ownerGate = ownerGate,
                    onOpenSteps = { navController.navigate(Routes.YOUR_STEPS) },
                    onOpenAdmiral = { navController.navigate(Routes.ADMIRAL) },
                    onOpenProject = { name -> navController.navigate(Routes.projectDetail(name)) },
                )
            }
        }
        composable(Routes.CHATS) {
            val currentApi = api
            if (currentApi != null) {
                ChatsScreenHost(
                    api = currentApi,
                    onOpenChat = { project, id -> navController.navigate(Routes.chat(project, id)) },
                )
            }
        }
        composable(Routes.FLEET) {
            val currentApi = api
            if (currentApi != null) {
                HomeAdaptiveHost(
                    api = currentApi,
                    arrangement = paneArrangement,
                    navChrome = navChrome,
                    onNavigateToProjectDetail = { name -> navController.navigate(Routes.projectDetail(name)) },
                    onOpenChat = { name -> navController.navigate(Routes.chatSessions(name)) },
                    onOpenBots = { navController.navigate(Routes.BOTS) },
                    onOpenSection = { project, section -> navController.navigate(ProjectSections.routeFor(section, project)) },
                )
            }
        }
        composable(Routes.BRIDGE) {
            val currentApi = api
            if (currentApi != null) {
                // One stream per token is plenty (the server allows two); demo and test fakes have none.
                val changeSource = remember(currentApi) {
                    (currentApi as? HttpCommandemApi)?.let { ConnectChangeStreamSource(it.connection) }
                }
                BridgeScreenHost(
                    api = currentApi,
                    changeSource = changeSource,
                    onOpenProject = { name -> navController.navigate(Routes.projectDetail(name)) },
                )
            }
        }
        composable(Routes.BOTS) {
            val currentApi = api
            if (currentApi != null) {
                BotsScreenHost(api = currentApi, onBack = { navController.popBackStack() })
            }
        }
        composable(Routes.INBOX) {
            val currentApi = api
            if (currentApi != null) {
                InboxScreenHost(api = currentApi, onBack = { navController.popBackStack() })
            }
        }
        composable(Routes.QUEUE) {
            val currentApi = api
            if (currentApi != null) {
                QueueScreenHost(api = currentApi, onBack = { navController.popBackStack() })
            }
        }
        composable(Routes.YOUR_STEPS) {
            val currentApi = api
            if (currentApi != null) {
                YourStepsScreenHost(api = currentApi, onBack = { navController.popBackStack() })
            }
        }
        composable(Routes.ADMIRAL) {
            val currentApi = api
            if (currentApi != null) {
                AdmiralScreenHost(api = currentApi, onBack = { navController.popBackStack() })
            }
        }
        composable(Routes.APPROVALS) {
            val currentApi = api
            if (currentApi != null) {
                ApprovalsScreenHost(
                    api = currentApi,
                    onBack = { navController.popBackStack() },
                    ownerGate = ownerGate,
                    onOpenSettings = { navController.navigate(Routes.SETTINGS) },
                )
            }
        }
        composable(Routes.SETTINGS) {
            SettingsScreenHost(
                ownerGate = ownerGate,
                onBack = { navController.popBackStack() },
                showPrivacyPolicy = demoApi == null,
            )
        }
        composable(
            route = Routes.DIFF_PATTERN,
            arguments = listOf(navArgument(Routes.PROJECT_NAME_ARG) { type = NavType.StringType }),
        ) { backStackEntry ->
            val currentApi = api
            val encodedName = backStackEntry.arguments?.getString(Routes.PROJECT_NAME_ARG)
            if (currentApi != null && encodedName != null) {
                DiffScreenHost(
                    api = currentApi,
                    projectName = URLDecoder.decode(encodedName, "UTF-8"),
                    onBack = { navController.popBackStack() },
                )
            }
        }
        composable(Routes.ROADMAP) {
            val currentApi = api
            if (currentApi != null) {
                RoadmapScreenHost(api = currentApi, onBack = { navController.popBackStack() })
            }
        }
        composable(
            route = Routes.PROJECT_DETAIL_PATTERN,
            arguments = listOf(navArgument(Routes.PROJECT_NAME_ARG) { type = NavType.StringType }),
        ) { backStackEntry ->
            val currentApi = api
            val encodedName = backStackEntry.arguments?.getString(Routes.PROJECT_NAME_ARG)
            if (currentApi != null && encodedName != null) {
                val projectName = URLDecoder.decode(encodedName, "UTF-8")
                ProjectDetailScreenHost(
                    api = currentApi,
                    projectName = projectName,
                    onBack = { navController.popBackStack() },
                    onOpenChat = { navController.navigate(Routes.chatSessions(projectName)) },
                    onOpenSection = { navController.navigate(ProjectSections.routeFor(it, projectName)) },
                )
            }
        }
        composable(
            route = Routes.CHAT_SESSIONS_PATTERN,
            arguments = listOf(navArgument(Routes.PROJECT_NAME_ARG) { type = NavType.StringType }),
        ) { backStackEntry ->
            val currentApi = api
            val encodedName = backStackEntry.arguments?.getString(Routes.PROJECT_NAME_ARG)
            if (currentApi != null && encodedName != null) {
                val projectName = URLDecoder.decode(encodedName, "UTF-8")
                ChatSessionsScreenHost(
                    api = currentApi,
                    projectName = projectName,
                    onBack = { navController.popBackStack() },
                    onSessionClick = { session ->
                        navController.navigate(Routes.chat(session.effectiveProject(projectName), session.id))
                    },
                    onNewChat = { navController.navigate(Routes.newChat(projectName)) },
                )
            }
        }
        composable(
            route = Routes.CHAT_PATTERN,
            arguments = listOf(
                navArgument(Routes.PROJECT_NAME_ARG) { type = NavType.StringType },
                navArgument(Routes.SESSION_ID_ARG) { type = NavType.StringType },
            ),
        ) { backStackEntry ->
            val currentApi = api
            val encodedName = backStackEntry.arguments?.getString(Routes.PROJECT_NAME_ARG)
            val encodedSessionId = backStackEntry.arguments?.getString(Routes.SESSION_ID_ARG)
            if (currentApi != null && encodedName != null && encodedSessionId != null) {
                val projectName = URLDecoder.decode(encodedName, "UTF-8")
                val sessionId = URLDecoder.decode(encodedSessionId, "UTF-8").takeIf { it != Routes.NEW_CHAT_SENTINEL }
                ChatScreenHost(
                    api = currentApi,
                    projectName = projectName,
                    sessionId = sessionId,
                    onBack = { navController.popBackStack() },
                    accessModeStore = accessModeStore,
                    ownerGate = ownerGate,
                    onOpenSettings = { navController.navigate(Routes.SETTINGS) },
                    onSessionStarted = { newId ->
                        // Replace the "new chat" back-stack entry with the now-
                        // real session id, so Back from here lands on the
                        // sessions list (not re-creates a second "new chat").
                        navController.navigate(Routes.chat(projectName, newId)) {
                            popUpTo(Routes.CHAT_PATTERN) { inclusive = true }
                        }
                    },
                )
            }
        }
    }
    }
}

/**
 * One top-level destination's [NavigationSuiteScaffold] entry: a stable
 * icon + label pair so `CommandemNavHost`'s items block (above) and any
 * future test can share one source of truth instead of re-typing each
 * icon/label at the call site.
 */
private data class TopLevelDestination(
    val route: String,
    val label: String,
    val icon: androidx.compose.ui.graphics.vector.ImageVector,
)

private fun tabIcon(id: String) = when (id) {
    AppTabs.NEEDS_YOU -> Icons.Filled.Notifications
    AppTabs.CHATS -> Icons.Filled.Email
    AppTabs.BRIDGE -> Icons.Filled.Info
    else -> Icons.Filled.Home
}

/** Built from [AppTabs] so the bar can never drift from the shared vocabulary. */
private val topLevelDestinations: List<TopLevelDestination> =
    AppTabs.all.map { TopLevelDestination(it.id, it.label, tabIcon(it.id)) }

/**
 * Navigate to one of the top-level destinations the way a
 * bottom-bar/rail item should: reuse a saved instance of the destination
 * if the user is returning to it (`restoreState`/`saveState`, so e.g.
 * Queue's scroll position survives switching to Inbox and back), never
 * stack duplicate copies of it (`launchSingleTop`), and pop everything
 * above Home so the back stack doesn't grow across repeated top-level
 * taps the way a plain `navigate` would.
 */
private fun NavController.navigateTopLevel(route: String) {
    navigate(route) {
        popUpTo(Routes.NEEDS_YOU) { saveState = true }
        launchSingleTop = true
        restoreState = true
    }
}

/** Route constants + the parameterized routes' build/pattern pairs. */
internal object Routes {
    const val SETUP = "setup"
    const val NEEDS_YOU = AppTabs.NEEDS_YOU
    const val CHATS = AppTabs.CHATS
    const val FLEET = AppTabs.FLEET
    const val BRIDGE = AppTabs.BRIDGE
    const val BOTS = "bots"
    const val INBOX = "inbox"
    const val QUEUE = "queue"
    const val APPROVALS = "approvals"
    const val YOUR_STEPS = "your_steps"
    const val ADMIRAL = "admiral"
    const val ROADMAP = "roadmap"
    const val SETTINGS = "settings"

    /** The destinations the [NavigationSuiteScaffold] bottom bar/
     * rail switches between; every other route (Setup, a project's
     * detail, chat) is reached by pushing onto the stack and shows no
     * nav-suite chrome at all (an empty items block). */
    val TOP_LEVEL: Set<String> = AppTabs.all.map { it.id }.toSet()

    const val PROJECT_NAME_ARG = "name"
    const val SESSION_ID_ARG = "sessionId"
    const val DIFF_PATTERN = "diff/{$PROJECT_NAME_ARG}"
    const val PROJECT_DETAIL_PATTERN = "project/{$PROJECT_NAME_ARG}"
    const val CHAT_SESSIONS_PATTERN = "chat/{$PROJECT_NAME_ARG}"
    const val CHAT_PATTERN = "chat/{$PROJECT_NAME_ARG}/{$SESSION_ID_ARG}"

    /** The "start a new chat" sentinel on the [CHAT_PATTERN] route, so that
     * route never needs an optional/nullable nav argument (Navigation-
     * Compose string args are non-null). Real session ids are claude/codex/
     * gemini transcript identifiers (UUIDs or provider-specific slugs) and
     * never this exact literal. */
    const val NEW_CHAT_SENTINEL = "new-chat"

    fun diff(project: String): String = "diff/${URLEncoder.encode(project, "UTF-8")}"
    fun projectDetail(name: String): String = "project/${URLEncoder.encode(name, "UTF-8")}"
    fun chatSessions(project: String): String = "chat/${URLEncoder.encode(project, "UTF-8")}"
    fun chat(project: String, sessionId: String): String =
        "chat/${URLEncoder.encode(project, "UTF-8")}/${URLEncoder.encode(sessionId, "UTF-8")}"
    fun newChat(project: String): String = chat(project, NEW_CHAT_SENTINEL)
}
