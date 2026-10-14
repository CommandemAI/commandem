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
        composable(
            route = Routes.PROJECT_DETAIL_PATTERN,
            arguments = listOf(navArgument(Routes.PROJECT_NAME_ARG) { type = NavType.StringType }),
        ) { backStackEntry ->
            val currentApi = api
            val encodedName = backStackEntry.arguments?.getString(Routes.PROJECT_NAME_ARG)
            if (currentApi != null && encodedName != null) {
                ProjectDetailScreenHost(
                    api = currentApi,
                    projectName = URLDecoder.decode(encodedName, "UTF-8"),
                    onBack = { navController.popBackStack() },
                )
            }
        }
    }
}

/** Route constants + the one parameterized route's build/pattern. */
internal object Routes {
    const val SETUP = "setup"
    const val HOME = "home"
    const val INBOX = "inbox"
    const val QUEUE = "queue"
    const val PROJECT_NAME_ARG = "name"
    const val PROJECT_DETAIL_PATTERN = "project/{$PROJECT_NAME_ARG}"

    fun projectDetail(name: String): String = "project/${URLEncoder.encode(name, "UTF-8")}"
}
