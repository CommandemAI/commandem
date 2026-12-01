package app.commandem.android.ui

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import app.commandem.android.model.DiffFile
import app.commandem.android.model.RunDiff
import app.commandem.android.model.RunReceipt

/** Distinct, non-empty branches of one project's finished runs, in receipt order (iOS `diffTargets`). */
internal object DiffTargets {
    fun forProject(receipts: List<RunReceipt>, project: String): List<String> =
        receipts.asSequence()
            .filter { it.project == project }
            .mapNotNull { it.branch?.takeIf { b -> b.isNotEmpty() } }
            .distinct()
            .toList()
}

/**
 * Splits a unified diff into per-file patches for display. The server owns the
 * diff (redaction, cap); this only slices its text at `diff --git` headers.
 */
internal fun splitDiffFiles(diff: String): List<DiffFile> {
    if (diff.isBlank()) return emptyList()
    val chunks = mutableListOf<MutableList<String>>()
    for (line in diff.split("\n")) {
        if (line.startsWith("diff --git ")) chunks.add(mutableListOf())
        chunks.lastOrNull()?.add(line)
    }
    return chunks.map { lines ->
        val header = lines.first()
        val path = lines.firstOrNull { it.startsWith("+++ ") && !it.startsWith("+++ /dev/null") }
            ?.removePrefix("+++ ")?.removePrefix("b/")
            ?: header.substringAfterLast(" b/", header.removePrefix("diff --git "))
        val body = lines.dropWhile { !it.startsWith("@@") }
        DiffFile(
            path = path,
            patch = lines.joinToString("\n").trimEnd('\n') + "\n",
            additions = body.count { it.startsWith("+") && !it.startsWith("+++") },
            deletions = body.count { it.startsWith("-") && !it.startsWith("---") },
            hunks = body.count { it.startsWith("@@") },
        )
    }
}

/** One text document per file (never a row per line), colored by line kind. */
private fun colorizedPatch(patch: String, add: Color, del: Color, meta: Color): AnnotatedString =
    buildAnnotatedString {
        for (line in patch.trimEnd('\n').split("\n")) {
            val color = when {
                line.startsWith("+++") || line.startsWith("---") || line.startsWith("diff ") -> meta
                line.startsWith("@@") -> meta
                line.startsWith("+") -> add
                line.startsWith("-") -> del
                else -> Color.Unspecified
            }
            withStyle(SpanStyle(color = color)) { append(line) }
            append("\n")
        }
    }

/**
 * A project's Diff screen, three levels like iOS: finished-run branches (from
 * queue receipts), one branch's changed files, one file's patch. Read-only; the
 * data comes from GET /api/run/diff, same as iOS RunDiffView.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun DiffScreen(
    project: String,
    targets: LoadState<List<String>>,
    openBranch: String?,
    diff: LoadState<RunDiff>?,
    openFile: Int?,
    modifier: Modifier = Modifier,
    onBack: () -> Unit = {},
    onOpenBranch: (String) -> Unit = {},
    onOpenFile: (Int) -> Unit = {},
    onRetry: () -> Unit = {},
) {
    val loaded = (diff as? LoadState.Loaded)?.value
    val files = remember(loaded) { loaded?.let { splitDiffFiles(it.diff) } ?: emptyList() }
    Scaffold(
        modifier = modifier,
        topBar = {
            TopAppBar(
                title = {
                    Text(
                        text = when {
                            openFile != null && openFile in files.indices -> files[openFile].path
                            openBranch != null -> openBranch
                            else -> "$project diffs"
                        },
                        maxLines = 1,
                    )
                },
                navigationIcon = {
                    IconButton(onClick = onBack, modifier = Modifier.testTag("diff.back")) {
                        Icon(Icons.AutoMirrored.Filled.ArrowBack, contentDescription = "Back")
                    }
                },
            )
        },
    ) { padding ->
        val body = Modifier.padding(padding).fillMaxSize()
        when {
            openBranch == null -> when (targets) {
                is LoadState.Loading -> LoadingBox(body)
                is LoadState.Error -> ErrorBox(targets.message, body)
                is LoadState.Loaded ->
                    if (targets.value.isEmpty()) {
                        Text(
                            "No diffs yet. Finished runs with a branch show up here.",
                            modifier = body.padding(16.dp).testTag("diff.empty"),
                        )
                    } else {
                        LazyColumn(body.testTag("diff.branches")) {
                            items(targets.value) { branch ->
                                TextButton(
                                    onClick = { onOpenBranch(branch) },
                                    modifier = Modifier.fillMaxWidth().testTag("diff.branch.$branch"),
                                ) { Text(branch, maxLines = 1, modifier = Modifier.fillMaxWidth()) }
                            }
                        }
                    }
            }
            diff == null || diff is LoadState.Loading -> LoadingBox(body)
            diff is LoadState.Error -> Column(body) {
                ErrorBox(diff.message, Modifier.fillMaxWidth())
                TextButton(onClick = onRetry, modifier = Modifier.testTag("diff.retry")) { Text("Retry") }
            }
            openFile != null && openFile in files.indices -> {
                val colors = MaterialTheme.colorScheme
                val text = remember(files[openFile], colors) {
                    colorizedPatch(files[openFile].patch, Color(0xFF2E7D32), colors.error, colors.onSurfaceVariant)
                }
                Column(body.verticalScroll(rememberScrollState()).horizontalScroll(rememberScrollState()).padding(12.dp)) {
                    Text(
                        text,
                        fontFamily = FontFamily.Monospace,
                        fontSize = 12.sp,
                        softWrap = false,
                        modifier = Modifier.testTag("diff.patch"),
                    )
                }
            }
            else -> Column(body.padding(12.dp)) {
                Text(
                    loaded?.stat?.ifEmpty { null } ?: "No changes",
                    style = MaterialTheme.typography.bodySmall,
                    modifier = Modifier.testTag("diff.stat"),
                )
                if (loaded?.truncated == true) {
                    Text(
                        "Diff capped at 512 KB. Review the remainder on the Mac.",
                        style = MaterialTheme.typography.bodySmall,
                        color = statusColor(StatusTone.WARN, false, MaterialTheme.colorScheme.onSurfaceVariant),
                        modifier = Modifier.testTag("diff.truncated"),
                    )
                }
                if (files.isEmpty()) {
                    Text("No branch changes.", modifier = Modifier.testTag("diff.noChanges"))
                } else {
                    LazyColumn(Modifier.testTag("diff.files")) {
                        items(files.indices.toList()) { i ->
                            val f = files[i]
                            TextButton(
                                onClick = { onOpenFile(i) },
                                modifier = Modifier.fillMaxWidth().testTag("diff.file.$i"),
                            ) {
                                Text(
                                    "${f.path}   +${f.additions} -${f.deletions}",
                                    maxLines = 1,
                                    modifier = Modifier.fillMaxWidth(),
                                )
                            }
                        }
                    }
                }
            }
        }
    }
}
