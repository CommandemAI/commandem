package app.commandem.android.ui

import androidx.activity.compose.BackHandler
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import app.commandem.android.data.CommandemApi
import app.commandem.android.model.RunDiff
import kotlinx.coroutines.CancellationException

/**
 * Network wrapper for [DiffScreen]: lists the project's finished-run branches
 * from GET /api/queue receipts, then loads GET /api/run/diff for the branch the
 * owner opens. Back steps file -> branch -> project page.
 */
@Composable
fun DiffScreenHost(api: CommandemApi, projectName: String, modifier: Modifier = Modifier, onBack: () -> Unit = {}) {
    var targets by remember(api, projectName) { mutableStateOf<LoadState<List<String>>>(LoadState.Loading) }
    var openBranch by rememberSaveable(projectName) { mutableStateOf<String?>(null) }
    var openFileRaw by rememberSaveable(projectName) { mutableIntStateOf(-1) }
    var diff by remember(api, projectName) { mutableStateOf<LoadState<RunDiff>?>(null) }
    var retry by remember { mutableIntStateOf(0) }

    LaunchedEffect(api, projectName, retry) {
        targets = try {
            LoadState.Loaded(DiffTargets.forProject(api.queue().receipts, projectName))
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            LoadState.Error(ReadFailure.reason(e, "Could not load diffs."))
        }
    }
    LaunchedEffect(api, projectName, openBranch, retry) {
        val branch = openBranch
        if (branch == null) {
            diff = null
        } else {
            diff = LoadState.Loading
            diff = try {
                LoadState.Loaded(api.runDiff(projectName, branch))
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                LoadState.Error(ReadFailure.reason(e, "Could not load changes."))
            }
        }
    }

    fun back() {
        when {
            openFileRaw >= 0 -> openFileRaw = -1
            openBranch != null -> openBranch = null
            else -> onBack()
        }
    }
    BackHandler(enabled = openBranch != null) { back() }

    ProvideReadRetry(onRetry = { retry++ }) {
        DiffScreen(
            project = projectName,
            targets = targets,
            openBranch = openBranch,
            diff = diff,
            openFile = openFileRaw.takeIf { it >= 0 },
            modifier = modifier,
            onBack = ::back,
            onOpenBranch = { openFileRaw = -1; openBranch = it },
            onOpenFile = { openFileRaw = it },
            onRetry = { retry++ },
        )
    }
}
