package app.commandem.android.ui

import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.navigation.NavType
import androidx.navigation.compose.NavHost
import androidx.navigation.compose.composable
import androidx.navigation.compose.rememberNavController
import androidx.navigation.navArgument
import app.commandem.android.data.CommandemApi
import app.commandem.android.data.Connection
import app.commandem.android.data.CredentialStore
import app.commandem.android.data.HttpCommandemApi
import app.commandem.android.data.pairDevice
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
 */
@Composable
fun CommandemNavHost(
    credentialStore: CredentialStore,
    modifier: Modifier = Modifier,
    apiFactory: (Connection) -> CommandemApi = { HttpCommandemApi(it) },
) {
    val navController = rememberNavController()
    var connection by remember { mutableStateOf(credentialStore.load()) }
    val api = remember(connection) { connection?.let(apiFactory) }
    val startDestination = remember { if (connection == null) Routes.SETUP else Routes.HOME }

    NavHost(navController = navController, startDestination = startDestination, modifier = modifier) {
        composable(Routes.SETUP) {
            SetupScreen(
                testConnection = { candidate -> apiFactory(candidate).status() },
                pair = { baseUrl, code, name -> pairDevice(baseUrl, code, name) },
                onConnected = { candidate ->
                    credentialStore.save(candidate)
                    connection = candidate
                    navController.navigate(Routes.HOME) {
                        popUpTo(Routes.SETUP) { inclusive = true }
                    }
                },
            )
        }
        composable(Routes.HOME) {
            val currentApi = api
            if (currentApi != null) {
                HomeScreenHost(
                    api = currentApi,
                    onOpenInbox = { navController.navigate(Routes.INBOX) },
                    onOpenQueue = { navController.navigate(Routes.QUEUE) },
                    onOpenApprovals = { navController.navigate(Routes.APPROVALS) },
                    onOpenRoadmap = { navController.navigate(Routes.ROADMAP) },
                    onProjectClick = { name -> navController.navigate(Routes.projectDetail(name)) },
                )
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
        composable(Routes.APPROVALS) {
            val currentApi = api
            if (currentApi != null) {
                ApprovalsScreenHost(api = currentApi, onBack = { navController.popBackStack() })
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

/** Route constants + the parameterized routes' build/pattern pairs. */
internal object Routes {
    const val SETUP = "setup"
    const val HOME = "home"
    const val INBOX = "inbox"
    const val QUEUE = "queue"
    const val APPROVALS = "approvals"
    const val ROADMAP = "roadmap"
    const val PROJECT_NAME_ARG = "name"
    const val SESSION_ID_ARG = "sessionId"
    const val PROJECT_DETAIL_PATTERN = "project/{$PROJECT_NAME_ARG}"
    const val CHAT_SESSIONS_PATTERN = "chat/{$PROJECT_NAME_ARG}"
    const val CHAT_PATTERN = "chat/{$PROJECT_NAME_ARG}/{$SESSION_ID_ARG}"

    /** The "start a new chat" sentinel on the [CHAT_PATTERN] route, so that
     * route never needs an optional/nullable nav argument (Navigation-
     * Compose string args are non-null). Real session ids are claude/codex/
     * gemini transcript identifiers (UUIDs or provider-specific slugs) and
     * never this exact literal. */
    const val NEW_CHAT_SENTINEL = "new-chat"

    fun projectDetail(name: String): String = "project/${URLEncoder.encode(name, "UTF-8")}"
    fun chatSessions(project: String): String = "chat/${URLEncoder.encode(project, "UTF-8")}"
    fun chat(project: String, sessionId: String): String =
        "chat/${URLEncoder.encode(project, "UTF-8")}/${URLEncoder.encode(sessionId, "UTF-8")}"
    fun newChat(project: String): String = chat(project, NEW_CHAT_SENTINEL)
}
