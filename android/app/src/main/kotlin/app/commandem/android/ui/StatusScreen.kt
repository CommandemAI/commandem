package app.commandem.android.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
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
import androidx.compose.material.icons.filled.MoreVert
import androidx.compose.material.icons.filled.Notifications
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import app.commandem.android.model.Project
import app.commandem.android.model.StatusResponse
import app.commandem.android.ui.adaptive.AppBarAction
import app.commandem.android.ui.adaptive.AppBarActionPlan
import app.commandem.android.ui.adaptive.NavChrome
import app.commandem.android.ui.adaptive.appBarActionPlanFor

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
 *
 * [navChrome] (owner/coordinator review, 2026-10-21 rounds 2-3) decides
 * the app-bar action layout via [appBarActionPlanFor], driven by the
 * LIVE measured width from the [BoxWithConstraints] this composable
 * wraps itself in (not just [navChrome] alone -- round 3 found the title
 * still truncates on [NavChrome.BOTTOM_BAR] below ~400dp, see
 * `appBarActionPlanFor`'s doc comment for the device evidence): on
 * [NavChrome.RAIL] (the narrow list pane of a two-pane layout) and on a
 * narrow [NavChrome.BOTTOM_BAR], the four actions that duplicate a
 * nav-destination are dropped outright rather than crowding the
 * "Commandem" title into truncating; on a wide-enough BOTTOM_BAR every
 * action stays inline, unchanged from round 2.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun StatusScreen(
    status: StatusResponse,
    modifier: Modifier = Modifier,
    colorBlindSafe: Boolean = false,
    navChrome: NavChrome = NavChrome.BOTTOM_BAR,
    onRefresh: () -> Unit = {},
    onProjectClick: (String) -> Unit = {},
    onOpenBots: (() -> Unit)? = null,
) = BoxWithConstraints(modifier) {
    val actionPlan = remember(navChrome, maxWidth) { appBarActionPlanFor(navChrome, maxWidth, listOf(AppBarAction.REFRESH)) }
    Scaffold(
        modifier = Modifier.fillMaxSize(),
        topBar = {
            TopAppBar(
                title = { Text("Commandem", maxLines = 1, overflow = TextOverflow.Ellipsis) },
                actions = {
                    StatusAppBarActions(
                        plan = actionPlan,
                        onRefresh = onRefresh,
                    )
                },
            )
        },
    ) { padding ->
        val isEmpty = status.attention.isEmpty() && status.active.isEmpty() && status.idle.isEmpty()
        if (isEmpty) {
            Column(Modifier.padding(padding).fillMaxSize()) {
                if (onOpenBots != null) BotsLinkRow(onOpenBots)
                EmptyState(Modifier.fillMaxSize())
            }
            return@Scaffold
        }
        LazyColumn(
            modifier = Modifier
                .padding(padding)
                .fillMaxSize()
                .testTag("status.list"),
            contentPadding = PaddingValues(vertical = 8.dp),
        ) {
            if (onOpenBots != null) item(key = "bots-link") { BotsLinkRow(onOpenBots) }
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

/**
 * Renders an [app.commandem.android.ui.adaptive.AppBarActionPlan]: every
 * [AppBarActionPlan.inline] action as an ordinary [IconButton] (unchanged
 * visual/behavior from before the plan existed), then -- only if
 * [AppBarActionPlan.overflow] is non-empty -- a trailing three-dot
 * [IconButton] opening a [DropdownMenu] of the rest, each row showing
 * BOTH the icon and a text label (the coordinator review's explicit
 * "standard overflow menu with text labels" ask, since an icon alone in
 * a dropdown loses the affordance a persistent app-bar icon's visible
 * position otherwise gives it).
 */
@Composable
private fun StatusAppBarActions(
    plan: AppBarActionPlan,
    onRefresh: () -> Unit,
) {
    val onClick: (AppBarAction) -> Unit = { action ->
        when (action) {
            // Fleet's bar is refresh-only; the other destinations live under a project page.
            AppBarAction.APPROVALS, AppBarAction.ROADMAP, AppBarAction.INBOX, AppBarAction.QUEUE -> Unit
            AppBarAction.REFRESH -> onRefresh()
        }
    }
    plan.inline.forEach { action ->
        IconButton(
            onClick = { onClick(action) },
            modifier = Modifier.testTag("status.appbar.${action.testTagSuffix()}"),
        ) {
            Icon(imageVector = action.icon(), contentDescription = action.contentDescriptionText())
        }
    }
    if (plan.overflow.isNotEmpty()) {
        var expanded by remember { mutableStateOf(false) }
        IconButton(
            onClick = { expanded = true },
            modifier = Modifier.testTag("status.appbar.overflow"),
        ) {
            Icon(imageVector = Icons.Filled.MoreVert, contentDescription = "More actions")
        }
        DropdownMenu(expanded = expanded, onDismissRequest = { expanded = false }) {
            plan.overflow.forEach { action ->
                DropdownMenuItem(
                    text = { Text(action.label()) },
                    leadingIcon = { Icon(imageVector = action.icon(), contentDescription = null) },
                    onClick = {
                        expanded = false
                        onClick(action)
                    },
                    modifier = Modifier.testTag("status.appbar.overflow.${action.testTagSuffix()}"),
                )
            }
        }
    }
}

private fun AppBarAction.icon(): ImageVector = when (this) {
    AppBarAction.APPROVALS -> Icons.Filled.CheckCircle
    AppBarAction.ROADMAP -> Icons.Filled.DateRange
    AppBarAction.INBOX -> Icons.Filled.Notifications
    AppBarAction.QUEUE -> Icons.AutoMirrored.Filled.List
    AppBarAction.REFRESH -> Icons.Filled.Refresh
}

/** The SAME short label `CommandemNavHost.kt`'s nav-suite items use for
 * these same four destinations, so an overflow-menu row and the rail
 * item it stands in for read identically. */
private fun AppBarAction.label(): String = when (this) {
    AppBarAction.APPROVALS -> "Approvals"
    AppBarAction.ROADMAP -> "Roadmap"
    AppBarAction.INBOX -> "Inbox"
    AppBarAction.QUEUE -> "Queue"
    AppBarAction.REFRESH -> "Refresh"
}

private fun AppBarAction.contentDescriptionText(): String = when (this) {
    AppBarAction.APPROVALS -> "Open approvals"
    AppBarAction.ROADMAP -> "Open roadmap"
    AppBarAction.INBOX -> "Open needs-you inbox"
    AppBarAction.QUEUE -> "Open agent run queue"
    AppBarAction.REFRESH -> "Refresh project status"
}

private fun AppBarAction.testTagSuffix(): String = name.lowercase()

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

/** The Fleet entry to the read-only Bots screen. */
@Composable
private fun BotsLinkRow(onOpenBots: () -> Unit) {
    TextButton(
        onClick = onOpenBots,
        modifier = Modifier.fillMaxWidth().padding(horizontal = 8.dp).testTag("status.bots"),
    ) {
        Text(BotsModel.TITLE, modifier = Modifier.fillMaxWidth())
    }
}
