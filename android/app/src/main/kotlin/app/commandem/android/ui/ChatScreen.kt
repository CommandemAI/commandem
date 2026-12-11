package app.commandem.android.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.automirrored.filled.Send
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SuggestionChip
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.unit.dp
import app.commandem.android.data.AccessModes
import app.commandem.android.data.ApprovalChoice
import app.commandem.android.data.PendingApproval
import app.commandem.android.data.approvalChoices
import app.commandem.android.data.MutationAccess
import app.commandem.android.data.OptionsBlock
import app.commandem.android.data.parseOptionsBlock
import app.commandem.android.data.stripOptionsBlock
import app.commandem.android.model.ChatMessage

/**
 * One chat session's live transcript + composer: POST /api/chat
 * read+converse. Renders user/assistant bubbles oldest-first, a
 * still-streaming assistant reply (while [sending]), and -- the root
 * CLAUDE.md "Ask with options, never prose questions" directive's client
 * half -- a fenced ` ```options `/` ```options-multi ` block in an
 * assistant message as TAPPABLE CHIPS ([OptionsChips]) instead of raw
 * markdown text, so a choice never requires typing.
 *
 * Above the composer sits the Access menu ([AccessBar]): the permission
 * mode this chat sends with every turn.
 *
 * Pure UI (no I/O): [ChatScreenHost] owns the network call, the streaming
 * accumulation ([app.commandem.android.data.ChatTurnState]), and the
 * idempotency key.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ChatScreen(
    title: String,
    messages: List<ChatMessage>,
    loadState: LoadState<Unit>,
    draft: String,
    onDraftChange: (String) -> Unit,
    onSend: () -> Unit,
    onOptionSelected: (String) -> Unit,
    streamingAssistantText: String? = null,
    sending: Boolean = false,
    sendError: String? = null,
    pendingApproval: PendingApproval? = null,
    onApprovalChoice: (ApprovalChoice) -> Unit = {},
    approvalError: String? = null,
    approvalBusy: Boolean = false,
    approvalNote: String? = null,
    canSteer: Boolean = false,
    steerError: String? = null,
    modifier: Modifier = Modifier,
    onBack: () -> Unit = {},
    mutationAccess: MutationAccess = MutationAccess.Unknown,
    accessAgent: String = "claude",
    accessMode: String = AccessModes.ASK,
    onAccessModeSelected: (String) -> Unit = {},
    accessError: String? = null,
    sessionUnlocked: Boolean = false,
    onLockNow: () -> Unit = {},
    onOpenSettings: (() -> Unit)? = null,
) {
    Scaffold(
        modifier = modifier,
        topBar = {
            TopAppBar(
                title = { Text(title, maxLines = 1) },
                navigationIcon = {
                    IconButton(onClick = onBack) {
                        Icon(Icons.AutoMirrored.Filled.ArrowBack, contentDescription = "Back")
                    }
                },
            )
        },
        bottomBar = {
            Column {
                if (pendingApproval != null) {
                    ApprovalCard(pendingApproval, approvalError, onApprovalChoice, enabled = mutationAccess.canMutate && !approvalBusy)
                } else if (approvalNote != null) {
                    Text(
                        text = approvalNote,
                        style = MaterialTheme.typography.bodySmall,
                        modifier = Modifier.padding(horizontal = 16.dp, vertical = 4.dp).testTag("chat.approvalNote"),
                    )
                }
                if (!mutationAccess.canMutate && mutationAccess.reason != null) {
                    Text(
                        text = mutationAccess.reason,
                        style = MaterialTheme.typography.bodySmall,
                        modifier = Modifier.padding(horizontal = 16.dp, vertical = 4.dp).testTag("chat.accessReason"),
                    )
                }
                if (steerError != null) {
                    Text(
                        text = steerError,
                        color = MaterialTheme.colorScheme.error,
                        style = MaterialTheme.typography.bodySmall,
                        modifier = Modifier.padding(horizontal = 16.dp, vertical = 4.dp).testTag("chat.steerError"),
                    )
                }
                if (sendError != null) {
                    Text(
                        text = sendError,
                        color = MaterialTheme.colorScheme.error,
                        style = MaterialTheme.typography.bodySmall,
                        modifier = Modifier.padding(horizontal = 16.dp, vertical = 4.dp).testTag("chat.error"),
                    )
                }
                AccessBar(
                    agent = accessAgent,
                    mode = accessMode,
                    onSelect = onAccessModeSelected,
                    enabled = mutationAccess.canMutate,
                    error = accessError,
                    sessionUnlocked = sessionUnlocked,
                    onLockNow = onLockNow,
                    onOpenSettings = onOpenSettings,
                )
                Row(
                    modifier = Modifier.fillMaxWidth().padding(8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    OutlinedTextField(
                        value = draft,
                        onValueChange = onDraftChange,
                        modifier = Modifier.weight(1f).testTag("chat.composer"),
                        placeholder = { Text(if (sending && canSteer) "Steer this turn" else "Message") },
                        enabled = mutationAccess.canMutate && (!sending || canSteer),
                    )
                    if (sending && !canSteer) {
                        CircularProgressIndicator(modifier = Modifier.testTag("chat.sending"))
                    } else {
                        IconButton(
                            onClick = onSend,
                            enabled = mutationAccess.canMutate && draft.isNotBlank(),
                            modifier = Modifier.testTag(if (sending) "chat.steer" else "chat.send"),
                        ) {
                            Icon(Icons.AutoMirrored.Filled.Send, contentDescription = "Send")
                        }
                    }
                }
            }
        },
    ) { padding ->
        when (loadState) {
            is LoadState.Loading -> LoadingBox(Modifier.padding(padding).fillMaxSize())
            is LoadState.Error -> ErrorBox(loadState.message, Modifier.padding(padding).fillMaxSize())
            is LoadState.Loaded -> {
                if (messages.isEmpty() && streamingAssistantText == null) {
                    EmptyBox("Say something to get started.", Modifier.padding(padding).fillMaxSize())
                    return@Scaffold
                }
                LazyColumn(
                    modifier = Modifier.padding(padding).fillMaxSize().testTag("chat.transcript"),
                    contentPadding = PaddingValues(vertical = 8.dp),
                ) {
                    itemsIndexed(messages, key = { index, _ -> index }) { _, message ->
                        MessageBubble(message, onOptionSelected, canSendOptions = mutationAccess.canMutate && !sending)
                    }
                    if (streamingAssistantText != null) {
                        item(key = "streaming") {
                            MessageBubble(
                                ChatMessage(role = "assistant", text = streamingAssistantText, ts = null, details = emptyList()),
                                onOptionSelected = {},
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun MessageBubble(message: ChatMessage, onOptionSelected: (String) -> Unit, canSendOptions: Boolean = false) {
    val isUser = message.role == "user"
    val displayText = stripOptionsBlock(message.text)
    val optionsBlock = parseOptionsBlock(message.text)
    Column(
        horizontalAlignment = if (isUser) Alignment.End else Alignment.Start,
        modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 4.dp),
    ) {
        Surface(
            color = if (isUser) MaterialTheme.colorScheme.primaryContainer else MaterialTheme.colorScheme.surfaceVariant,
            shape = MaterialTheme.shapes.medium,
            modifier = Modifier.widthIn(max = 320.dp).testTag("chat.bubble.${message.role}"),
        ) {
            if (displayText.isNotBlank()) {
                if (isUser) {
                    Text(text = displayText, modifier = Modifier.padding(10.dp))
                } else {
                    ChatMarkdownText(parseChatMarkdown(displayText), Modifier.padding(10.dp))
                }
            }
        }
        if (optionsBlock != null) {
            OptionsChips(optionsBlock, onSend = onOptionSelected, enabled = canSendOptions)
        }
    }
}

/**
 * Renders a parsed [OptionsBlock] as tappable chips: a single-choice block
 * sends the tapped option immediately (one tap = the decision, per the
 * directive); a multi-select block shows checkboxes plus a "Use N
 * selected" button that joins the ticked options into one message.
 */
@Composable
private fun OptionsChips(block: OptionsBlock, onSend: (String) -> Unit, enabled: Boolean) {
    if (!block.multi) {
        Column(
            modifier = Modifier.padding(top = 6.dp).testTag("chat.options"),
            verticalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            block.options.forEach { option ->
                SuggestionChip(
                    onClick = { onSend(option) },
                    enabled = enabled,
                    label = { Text(option) },
                    modifier = Modifier.testTag("chat.option.$option"),
                )
            }
        }
        return
    }
    var selected by remember(block) { mutableStateOf(emptySet<String>()) }
    Column(
        modifier = Modifier.padding(top = 6.dp).testTag("chat.optionsMulti"),
        verticalArrangement = Arrangement.spacedBy(2.dp),
    ) {
        block.options.forEach { option ->
            Row(verticalAlignment = Alignment.CenterVertically) {
                Checkbox(
                    checked = option in selected,
                    enabled = enabled,
                    onCheckedChange = { checked ->
                        selected = if (checked) selected + option else selected - option
                    },
                    modifier = Modifier.testTag("chat.optionMulti.$option"),
                )
                Text(option)
            }
        }
        OutlinedButton(
            onClick = { onSend(selected.joinToString(", ")) },
            enabled = enabled && selected.isNotEmpty(),
            modifier = Modifier.testTag("chat.optionsMulti.use"),
        ) {
            Text("Use ${selected.size} selected")
        }
    }
}

/**
 * The in-chat approval card: the tool the running turn is waiting on and one
 * tap per answer (once, remember for this project, remember for all
 * projects, deny). The server binds a remembered pattern to the pending
 * request itself, so nothing here builds a rule.
 */
@Composable
private fun ApprovalCard(
    approval: PendingApproval,
    error: String?,
    onChoice: (ApprovalChoice) -> Unit,
    enabled: Boolean,
) {
    Surface(
        color = MaterialTheme.colorScheme.secondaryContainer,
        shape = MaterialTheme.shapes.medium,
        modifier = Modifier.fillMaxWidth().padding(8.dp).testTag("chat.approval"),
    ) {
        Column(modifier = Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Text("Approve ${approval.tool.ifBlank { "this action" }}?", style = MaterialTheme.typography.titleSmall)
            if (approval.detail.isNotBlank()) {
                Text(approval.detail.take(400), style = MaterialTheme.typography.bodySmall, maxLines = 6)
            }
            if (error != null) {
                Text(
                    error,
                    color = MaterialTheme.colorScheme.error,
                    style = MaterialTheme.typography.bodySmall,
                    modifier = Modifier.testTag("chat.approvalError"),
                )
            }
            approvalChoices().forEach { choice ->
                OutlinedButton(
                    onClick = { onChoice(choice) },
                    enabled = enabled,
                    modifier = Modifier.fillMaxWidth().testTag("chat.approval.${choice.label}"),
                ) { Text(choice.label) }
            }
            Text(
                "Allow for this project or all projects remembers this kind of request (${approval.tool.ifBlank { "this tool" }}) " +
                    "in that scope, so it is not asked again. The server picks the exact pattern.",
                style = MaterialTheme.typography.bodySmall,
                modifier = Modifier.testTag("chat.approvalScopeHelp"),
            )
        }
    }
}
