package app.commandem.android

import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Surface
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import app.commandem.android.data.FixtureStatusRepository
import app.commandem.android.data.StatusRepository
import app.commandem.android.model.StatusResponse
import app.commandem.android.ui.StatusScreen
import app.commandem.android.ui.theme.CommandemTheme

/**
 * P0 skeleton's single screen. Loads the checked-in status fixture through
 * [StatusRepository] (no network client yet -- scope is docs/design-
 * client-architecture.md's "P0 toolchain... project skeleton... status")
 * and renders the same attention/active/idle grouping the CLI, menubar and
 * iOS apps all show, because the Go core computes the bucket -- this app
 * only renders it (CLAUDE.md: "the shell renders the grouping rather than
 * re-deriving it").
 */
class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        val repository: StatusRepository = FixtureStatusRepository(applicationContext)
        setContent {
            CommandemTheme {
                Surface(modifier = Modifier.fillMaxSize()) {
                    StatusHost(repository)
                }
            }
        }
    }
}

@Composable
private fun StatusHost(repository: StatusRepository) {
    var status by remember { mutableStateOf<StatusResponse?>(null) }
    LaunchedEffect(repository) { status = repository.load() }
    val current = status
    if (current == null) {
        Box(
            modifier = Modifier.fillMaxSize(),
            contentAlignment = Alignment.Center,
        ) {
            CircularProgressIndicator()
        }
    } else {
        StatusScreen(status = current)
    }
}
