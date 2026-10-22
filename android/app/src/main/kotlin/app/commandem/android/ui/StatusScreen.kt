package app.commandem.android.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.List
import androidx.compose.material.icons.filled.CheckCircle
import androidx.compose.material.icons.filled.DateRange
import androidx.compose.material.icons.filled.Notifications
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import app.commandem.android.model.Project
import app.commandem.android.model.StatusResponse

/**
 * The phone's single P0 screen: the attention-bucketed cross-project view
 * ("what needs me right now?"), rendered from a [StatusResponse] the Go
 * core already sorted into Needs attention / Active / Idle. Mirrors the
 * CLI's `commandem status` grouping and the iOS app's StatusView
 * (ios/Sources/StatusView.swift) -- same three sections, same "the server
 * computed the bucket, this screen only renders it" contract.
 *
 * [onRefresh] re-fetches `/api/status` as of P1 (MainActivity wires it to
 * [app.commandem.android.data.CommandemApi.status]); [onProjectClick]
 * drills into [ProjectDetailScreen], and [onOpenInbox]/[onOpenQueue] open
 * the two other P1 read surfaces (needs-you inbox, paged agent-run queue).
 * All four default to no-ops so the existing instrumented
 * `StatusScreenTest` (which calls `StatusScreen(status = status)` with no
 * navigation wired up) keeps compiling and passing unchanged.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun StatusScreen(
    status: StatusResponse,
    modifier: Modifier = Modifier,
    colorBlindSafe: Boolean = false,
    onRefresh: () -> Unit = {},
    onProjectClick: (String) -> Unit = {},
    onOpenInbox: () -> Unit = {},
    onOpenQueue: () -> Unit = {},
    onOpenApprovals: () -> Unit = {},
    onOpenRoadmap: () -> Unit = {},
) {
    Scaffold(
        modifier = modifier,
        topBar = {
            TopAppBar(
                title = { Text("Commandem", maxLines = 1, overflow = TextOverflow.Ellipsis) },
                actions = {
                    IconButton(onClick = onOpenApprovals) {
                        Icon(
                            imageVector = Icons.Filled.CheckCircle,
                            contentDescription = "Open approvals",
                        )
                    }
                    IconButton(onClick = onOpenRoadmap) {
                        Icon(
                            imageVector = Icons.Filled.DateRange,
                            contentDescription = "Open roadmap",
                        )
                    }
                    IconButton(onClick = onOpenInbox) {
                        Icon(
                            imageVector = Icons.Filled.Notifications,
                            contentDescription = "Open needs-you inbox",
                        )
                    }
                    IconButton(onClick = onOpenQueue) {
                        Icon(
                            imageVector = Icons.AutoMirrored.Filled.List,
                            contentDescription = "Open agent run queue",
                        )
                    }
                    IconButton(onClick = onRefresh) {
                        Icon(
                            imageVector = Icons.Filled.Refresh,
                            contentDescription = "Refresh project status",
                        )
                    }
                },
            )
        },
    ) { padding ->
        val isEmpty = status.attention.isEmpty() && status.active.isEmpty() && status.idle.isEmpty()
        if (isEmpty) {
            EmptyState(Modifier.padding(padding).fillMaxSize())
            return@Scaffold
        }
        LazyColumn(
            modifier = Modifier
                .padding(padding)
                .fillMaxSize()
                .testTag("status.list"),
            contentPadding = PaddingValues(vertical = 8.dp),
        ) {
            bucketSection(
                title = "Needs attention",
                projects = status.attention,
                tone = StatusTone.WARN,
                showSuggest = true,
                colorBlindSafe = colorBlindSafe,
                onProjectClick = onProjectClick,
            )
            bucketSection(
                title = "Active",
                projects = status.active,
                tone = StatusTone.INFO,
                showSuggest = false,
                colorBlindSafe = colorBlindSafe,
                onProjectClick = onProjectClick,
            )
            bucketSection(
                title = "Idle",
                projects = status.idle,
                tone = StatusTone.NEUTRAL,
                showSuggest = false,
                colorBlindSafe = colorBlindSafe,
                onProjectClick = onProjectClick,
            )
        }
    }
}

private fun LazyListScope.bucketSection(
    title: String,
    projects: List<Project>,
    tone: StatusTone,
    showSuggest: Boolean,
    colorBlindSafe: Boolean,
    onProjectClick: (String) -> Unit,
) {
    if (projects.isEmpty()) return
    item(key = "header-$title") {
        SectionHeader(title = title, count = projects.size, tone = tone, colorBlindSafe = colorBlindSafe)
    }
    items(projects, key = { "$title-${it.name}" }) { project ->
        ProjectRow(
            project = project,
            tone = tone,
            showSuggest = showSuggest,
            colorBlindSafe = colorBlindSafe,
            onClick = { onProjectClick(project.name) },
        )
    }
}

@Composable
private fun SectionHeader(title: String, count: Int, tone: StatusTone, colorBlindSafe: Boolean) {
    val tint = statusColor(tone, colorBlindSafe, MaterialTheme.colorScheme.onSurfaceVariant)
    Text(
        text = "$title ($count)",
        style = MaterialTheme.typography.titleSmall,
        fontWeight = FontWeight.SemiBold,
        color = tint,
        modifier = Modifier
            .fillMaxWidth()
            .padding(horizontal = 16.dp, vertical = 8.dp),
    )
}

@Composable
private fun ProjectRow(
    project: Project,
    tone: StatusTone,
    showSuggest: Boolean,
    colorBlindSafe: Boolean,
    onClick: () -> Unit = {},
) {
    val tint = statusColor(tone, colorBlindSafe, MaterialTheme.colorScheme.onSurfaceVariant)
    val suggest = project.suggest?.takeIf { showSuggest && it.isNotBlank() }
    // One combined content description so TalkBack reads the whole row as a
    // sentence (name, then summary, then any suggestion) instead of three
    // disconnected fragments -- "plain-language labels" extended to
    // accessibility, not just visible text.
    val description = buildString {
        append(project.name)
        if (project.summary.isNotBlank()) append(". ").append(project.summary)
        if (suggest != null) append(". Suggested: ").append(suggest)
    }
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .testTag("status.project.${project.name}")
            .clickable(onClick = onClick)
            .semantics { contentDescription = description }
            .padding(horizontal = 16.dp, vertical = 8.dp),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Box(
                modifier = Modifier
                    .size(8.dp)
                    .clip(CircleShape)
                    .background(tint),
            )
            Spacer(modifier = Modifier.width(8.dp))
            Text(
                text = project.name,
                style = MaterialTheme.typography.bodyLarge,
                fontWeight = FontWeight.Medium,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
        if (project.summary.isNotBlank()) {
            Text(
                text = project.summary,
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.padding(start = 16.dp, top = 2.dp),
            )
        }
        if (suggest != null) {
            Text(
                text = suggest,
                style = MaterialTheme.typography.bodySmall,
                color = statusColor(StatusTone.WARN, colorBlindSafe, MaterialTheme.colorScheme.onSurfaceVariant),
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.padding(start = 16.dp, top = 2.dp),
            )
        }
    }
}

@Composable
private fun EmptyState(modifier: Modifier = Modifier) {
    Box(modifier = modifier, contentAlignment = Alignment.Center) {
        Column(
            modifier = Modifier.semantics(mergeDescendants = true) {
                contentDescription = "Nothing needs you. No projects are registered yet."
            },
        ) {
            Text(text = "Nothing needs you", style = MaterialTheme.typography.titleMedium)
            Text(
                text = "No projects are registered yet.",
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}
