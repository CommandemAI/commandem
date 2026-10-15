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
import androidx.compose.ui.unit.dp
import app.commandem.android.model.RoadmapMission
import app.commandem.android.model.RoadmapResponse

/**
 * GET /api/roadmap, read-only: the cross-project roadmap rollup plus the
 * Mission board, mirroring the desktop/iOS roadmap surfaces' DATA (not
 * their editing -- roadmap mutation stays a Mac-side `commandem roadmap`
 * action for this phase, see android/README.md). Rendered as one flat list
 * of Missions, newest-project-first the server already returns them in --
 * this screen does not re-sort, the same "shell owns no business logic"
 * contract every other P1/P2 screen follows.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun RoadmapScreen(
    state: LoadState<RoadmapResponse>,
    modifier: Modifier = Modifier,
    onBack: () -> Unit = {},
) {
    Scaffold(
        modifier = modifier,
        topBar = {
            TopAppBar(
                title = { Text("Roadmap") },
                navigationIcon = {
                    IconButton(onClick = onBack) {
                        Icon(Icons.AutoMirrored.Filled.ArrowBack, contentDescription = "Back")
                    }
                },
            )
        },
    ) { padding ->
        when (state) {
            is LoadState.Loading -> LoadingBox(Modifier.padding(padding).fillMaxSize())
            is LoadState.Error -> ErrorBox(state.message, Modifier.padding(padding).fillMaxSize())
            is LoadState.Loaded -> {
                val roadmap = state.value
                if (roadmap.missions.isEmpty()) {
                    EmptyBox("No Missions yet.", Modifier.padding(padding).fillMaxSize())
                    return@Scaffold
                }
                LazyColumn(
                    modifier = Modifier.padding(padding).fillMaxSize().testTag("roadmap.list"),
                    contentPadding = PaddingValues(vertical = 8.dp),
                ) {
                    item {
                        Text(
                            text = "${roadmap.missionsDone}/${roadmap.missionsTotal} Missions done · ${roadmap.active} project(s) active",
                            style = MaterialTheme.typography.labelMedium,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            modifier = Modifier.padding(horizontal = 16.dp, vertical = 8.dp),
                        )
                    }
                    items(roadmap.missions, key = { "${it.project}:${it.index}" }) { mission ->
                        MissionRow(mission)
                    }
                }
            }
        }
    }
}

@Composable
private fun MissionRow(mission: RoadmapMission) {
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .testTag("roadmap.mission.${mission.project}.${mission.index}")
            .padding(horizontal = 16.dp, vertical = 10.dp),
    ) {
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(
                text = Labels.roadmapStatusLabel(mission.status),
                style = MaterialTheme.typography.labelMedium,
                color = MaterialTheme.colorScheme.primary,
            )
            Text(
                text = mission.project,
                style = MaterialTheme.typography.labelMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        Text(text = mission.title, style = MaterialTheme.typography.bodyLarge, fontWeight = FontWeight.Medium)
        if (mission.tasksTotal != null && mission.tasksTotal > 0) {
            Text(
                text = "${mission.tasksDone ?: 0}/${mission.tasksTotal} tasks",
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        if (!mission.due.isNullOrBlank()) {
            Text(
                text = "Due ${mission.due}",
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}
