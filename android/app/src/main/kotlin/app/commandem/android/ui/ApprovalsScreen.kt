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
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.foundation.layout.Box
import androidx.compose.material.icons.filled.Settings
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.TextButton
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import app.commandem.android.data.ApprovalScopes
import app.commandem.android.data.MutationAccess
import app.commandem.android.model.Approval
import app.commandem.android.model.ApprovalsResponse

/**
 * GET /api/approvals: every pending interactive tool approval across the
 * fleet (a live chat/agent session gated a consequential tool and is
 * waiting on Allow/Deny), with Approve/Deny buttons POSTing
 * /api/approvals/decision -- mirrors ios/Sources/ApprovalsView.swift's
 * surface. Decisions stay visible but disabled until the authenticated
 * capability probe confirms dispatch scope and the server switch. The
 * API rechecks on submit; any actual server 403 reaches [decidingError].
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ApprovalsScreen(
    state: LoadState<ApprovalsResponse>,
    modifier: Modifier = Modifier,
    onBack: () -> Unit = {},
    onDecide: (id: String, decision: String) -> Unit = { _, _ -> },
    onAlwaysAllow: (id: String, scope: String) -> Unit = { _, _ -> },
    sessionUnlocked: Boolean = false,
    onLockNow: () -> Unit = {},
    onOpenSettings: (() -> Unit)? = null,
    decidingId: String? = null,
    decidingError: String? = null,
    mutationAccess: MutationAccess = MutationAccess.Unknown,
) {
    Scaffold(
        modifier = modifier,
        topBar = {
            TopAppBar(
                title = { Text("Approvals") },
                navigationIcon = {
                    IconButton(onClick = onBack) {
                        Icon(Icons.AutoMirrored.Filled.ArrowBack, contentDescription = "Back")
                    }
                },
                actions = {
                    if (onOpenSettings != null) {
                        IconButton(onClick = onOpenSettings, modifier = Modifier.testTag("approvals.settings")) {
                            Icon(Icons.Filled.Settings, contentDescription = "Open settings")
                        }
                    }
                },
            )
        },
    ) { padding ->
        when (state) {
            is LoadState.Loading -> LoadingBox(Modifier.padding(padding).fillMaxSize())
            is LoadState.Error -> ErrorBox(state.message, Modifier.padding(padding).fillMaxSize())
            is LoadState.Loaded -> {
                val items = state.value.approvals
                if (items.isEmpty()) {
                    EmptyBox("Nothing pending.", Modifier.padding(padding).fillMaxSize())
                    return@Scaffold
                }
                Column(modifier = Modifier.padding(padding).fillMaxSize()) {
                    if (!mutationAccess.canMutate && mutationAccess.reason != null) {
                        Text(
                            text = mutationAccess.reason,
                            style = MaterialTheme.typography.bodySmall,
                            modifier = Modifier.padding(16.dp).testTag("approvals.accessReason"),
                        )
                    }
                    if (decidingError != null) {
                        Text(
                            text = decidingError,
                            color = MaterialTheme.colorScheme.error,
                            style = MaterialTheme.typography.bodySmall,
                            modifier = Modifier.padding(16.dp).testTag("approvals.error"),
                        )
                    }
                    if (sessionUnlocked) UnlockedRow(onLockNow = onLockNow, modifier = Modifier.padding(horizontal = 8.dp))
                    LazyColumn(
                        modifier = Modifier.fillMaxSize().testTag("approvals.list"),
                        contentPadding = PaddingValues(vertical = 8.dp),
                    ) {
                        items(items, key = { it.id }) { approval ->
                            ApprovalRow(
                                approval = approval,
                                deciding = decidingId == approval.id,
                                canDecide = mutationAccess.canMutate,
                                onAllow = { onDecide(approval.id, "allow") },
                                onDeny = { onDecide(approval.id, "deny") },
                                onAlwaysAllow = { scope -> onAlwaysAllow(approval.id, scope) },
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun ApprovalRow(
    approval: Approval,
    deciding: Boolean,
    canDecide: Boolean,
    onAllow: () -> Unit,
    onDeny: () -> Unit,
    onAlwaysAllow: (String) -> Unit,
) {
    Card(
        modifier = Modifier
            .fillMaxWidth()
            .padding(horizontal = 16.dp, vertical = 6.dp)
            .testTag("approvals.item.${approval.id}"),
    ) {
        Column(
            modifier = Modifier.padding(12.dp),
            verticalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Text(
                text = "${approval.tool} · ${approval.project}",
                style = MaterialTheme.typography.labelMedium,
                color = MaterialTheme.colorScheme.primary,
            )
            Text(
                text = approval.preview,
                style = MaterialTheme.typography.bodyMedium,
                fontWeight = FontWeight.Medium,
            )
            if (!approval.pattern.isNullOrBlank()) {
                Text(
                    text = "Pattern: ${approval.pattern}",
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Button(
                    onClick = onAllow,
                    enabled = canDecide && !deciding,
                    modifier = Modifier.testTag("approvals.allow.${approval.id}"),
                ) { Text("Allow") }
                OutlinedButton(
                    onClick = onDeny,
                    enabled = canDecide && !deciding,
                    modifier = Modifier.testTag("approvals.deny.${approval.id}"),
                ) { Text("Deny") }
                if (deciding) {
                    CircularProgressIndicator(modifier = Modifier.testTag("approvals.deciding.${approval.id}"))
                }
            }
            // A standing grant needs a pattern to remember (the server refuses
            // a scope without one), so the menu only shows when there is one.
            if (!approval.pattern.isNullOrBlank()) {
                var scopeMenuOpen by remember(approval.id) { mutableStateOf(false) }
                Box {
                    TextButton(
                        onClick = { scopeMenuOpen = true },
                        enabled = canDecide && !deciding,
                        modifier = Modifier.testTag("approvals.always.${approval.id}"),
                    ) { Text("Always allow") }
                    DropdownMenu(expanded = scopeMenuOpen, onDismissRequest = { scopeMenuOpen = false }) {
                        ApprovalScopes.remembered.forEach { scope ->
                            DropdownMenuItem(
                                text = { Text(ApprovalScopes.label(scope)) },
                                onClick = {
                                    scopeMenuOpen = false
                                    onAlwaysAllow(scope)
                                },
                                modifier = Modifier.testTag("approvals.scope.${approval.id}.$scope"),
                            )
                        }
                    }
                }
            }
        }
    }
}
