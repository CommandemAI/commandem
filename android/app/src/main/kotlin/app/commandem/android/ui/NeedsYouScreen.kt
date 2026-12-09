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
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import app.commandem.android.data.MutationAccess
import app.commandem.android.model.Approval
import app.commandem.android.model.InboxItem
import app.commandem.android.model.Project

/**
 * The Needs you tab: pending tool approvals, attention projects and inbox
 * items in one list, each with its action inline. Ranking comes from Go; this
 * only renders and dispatches. Approve is a single tap on the row.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun NeedsYouScreen(
    state: LoadState<List<NeedsYouRow>>,
    modifier: Modifier = Modifier,
    mutationAccess: MutationAccess = MutationAccess.Unknown,
    busyKey: String? = null,
    error: String? = null,
    partial: String? = null,
    onApprove: (String) -> Unit = {},
    onDeny: (String) -> Unit = {},
    onProjectAction: (ProjectAction, String) -> Unit = { _, _ -> },
    onOpenSteps: (() -> Unit)? = null,
    onOpenAdmiral: (() -> Unit)? = null,
) {
    Scaffold(
        modifier = modifier,
        topBar = {
            TopAppBar(
                title = { Text(AppTabs.all.first().label) },
                actions = {
                    if (onOpenSteps != null) {
                        TextButton(onClick = onOpenSteps, modifier = Modifier.testTag("needsyou.steps")) { Text(YOUR_STEPS_LABEL) }
                    }
                    if (onOpenAdmiral != null) {
                        TextButton(onClick = onOpenAdmiral, modifier = Modifier.testTag("needsyou.admiral")) { Text(ADMIRAL_LABEL) }
                    }
                },
            )
        },
    ) { padding ->
        when (state) {
            is LoadState.Loading -> LoadingBox(Modifier.padding(padding).fillMaxSize())
            is LoadState.Error -> ErrorBox(state.message, Modifier.padding(padding).fillMaxSize())
            is LoadState.Loaded -> {
                if (state.value.isEmpty()) {
                    if (partial != null) PartialBanner(partial, "needsyou.partial", Modifier.padding(padding))
                    else EmptyBox("Nothing needs you.", Modifier.padding(padding).fillMaxSize())
                    return@Scaffold
                }
                Column(Modifier.padding(padding).fillMaxSize()) {
                    if (partial != null) PartialBanner(partial, "needsyou.partial")
                    if (!mutationAccess.canMutate && mutationAccess.reason != null) {
                        Text(
                            mutationAccess.reason,
                            style = MaterialTheme.typography.bodySmall,
                            modifier = Modifier.padding(16.dp).testTag("needsyou.accessReason"),
                        )
                    }
                    if (error != null) {
                        Text(
                            error,
                            color = MaterialTheme.colorScheme.error,
                            style = MaterialTheme.typography.bodySmall,
                            modifier = Modifier.padding(16.dp).testTag("needsyou.error"),
                        )
                    }
                    LazyColumn(
                        Modifier.fillMaxSize().testTag("needsyou.list"),
                        contentPadding = PaddingValues(vertical = 8.dp),
                    ) {
                        items(state.value, key = { it.key }) { row ->
                            val enabled = mutationAccess.canMutate && busyKey != row.key
                            when (row) {
                                is NeedsYouRow.ToolApproval -> ApprovalCard(row.approval, enabled, onApprove, onDeny, onProjectAction)
                                is NeedsYouRow.AttentionProject -> ProjectCard(row.project, enabled, onProjectAction)
                                is NeedsYouRow.InboxEntry -> InboxCard(row.item, onProjectAction)
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun RowCard(tag: String, content: @Composable () -> Unit) {
    Card(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 6.dp).testTag(tag)) {
        Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) { content() }
    }
}

@Composable
private fun ApprovalCard(
    approval: Approval,
    enabled: Boolean,
    onApprove: (String) -> Unit,
    onDeny: (String) -> Unit,
    onAction: (ProjectAction, String) -> Unit,
) = RowCard("needsyou.approval.${approval.id}") {
    Text("${approval.tool} · ${approval.project}", style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.primary)
    Text(approval.preview, style = MaterialTheme.typography.bodyMedium, fontWeight = FontWeight.Medium)
    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        Button(onClick = { onApprove(approval.id) }, enabled = enabled, modifier = Modifier.testTag("needsyou.approve.${approval.id}")) { Text("Approve") }
        OutlinedButton(onClick = { onDeny(approval.id) }, enabled = enabled, modifier = Modifier.testTag("needsyou.deny.${approval.id}")) { Text("Deny") }
        TextButton(onClick = { onAction(ProjectAction.OPEN, approval.project) }, modifier = Modifier.testTag("needsyou.open.${approval.id}")) { Text("Open") }
    }
}

@Composable
private fun ProjectCard(project: Project, enabled: Boolean, onAction: (ProjectAction, String) -> Unit) =
    RowCard("needsyou.project.${project.name}") {
        Text(project.name, style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.primary)
        Text(project.summary, style = MaterialTheme.typography.bodyMedium, fontWeight = FontWeight.Medium)
        if (!project.suggest.isNullOrBlank()) {
            Text(project.suggest, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
            TextButton(onClick = { onAction(ProjectAction.OPEN, project.name) }, modifier = Modifier.testTag("needsyou.open.${project.name}")) { Text("Open") }
            TextButton(onClick = { onAction(ProjectAction.ACK, project.name) }, enabled = enabled, modifier = Modifier.testTag("needsyou.ack.${project.name}")) { Text("Ack") }
            TextButton(onClick = { onAction(ProjectAction.SNOOZE, project.name) }, enabled = enabled, modifier = Modifier.testTag("needsyou.snooze.${project.name}")) { Text("Snooze") }
            TextButton(onClick = { onAction(ProjectAction.STOP, project.name) }, enabled = enabled, modifier = Modifier.testTag("needsyou.stop.${project.name}")) { Text("Stop") }
        }
    }

@Composable
private fun InboxCard(item: InboxItem, onAction: (ProjectAction, String) -> Unit) =
    RowCard("needsyou.inbox.${item.ref}") {
        Text("${Labels.inboxKindLabel(item.kind)} · ${item.project}", style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.primary)
        Text(item.title, style = MaterialTheme.typography.bodyLarge, fontWeight = FontWeight.Medium)
        if (!item.detail.isNullOrBlank()) {
            Text(item.detail, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        TextButton(onClick = { onAction(ProjectAction.OPEN, item.project) }, modifier = Modifier.testTag("needsyou.open.${item.ref}")) { Text("Open") }
    }
