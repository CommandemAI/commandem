package app.commandem.android.ui

import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.LinkAnnotation
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextLinkStyles
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.withLink
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp

private fun annotated(runs: List<MdRun>, forceBold: Boolean = false): AnnotatedString = buildAnnotatedString {
    for (run in runs) {
        val style = SpanStyle(
            fontWeight = if (run.bold || forceBold) FontWeight.Bold else null,
            fontStyle = if (run.italic) FontStyle.Italic else null,
            fontFamily = if (run.code) FontFamily.Monospace else null,
        )
        if (run.link != null) {
            withLink(
                LinkAnnotation.Url(
                    run.link,
                    TextLinkStyles(SpanStyle(textDecoration = TextDecoration.Underline)),
                ),
            ) { withStyle(style) { append(run.text) } }
        } else {
            withStyle(style) { append(run.text) }
        }
    }
}

/** Renders parsed chat Markdown as one column of Text, code and table blocks. */
@Composable
fun ChatMarkdownText(blocks: List<MdBlock>, modifier: Modifier = Modifier) {
    Column(modifier = modifier, verticalArrangement = Arrangement.spacedBy(6.dp)) {
        blocks.forEach { block ->
            when (block) {
                is MdBlock.Paragraph -> Text(annotated(block.runs))
                is MdBlock.Heading -> Text(
                    annotated(block.runs, forceBold = true),
                    style = if (block.level <= 1) MaterialTheme.typography.titleMedium else MaterialTheme.typography.titleSmall,
                )
                is MdBlock.Code -> Surface(
                    color = MaterialTheme.colorScheme.surface,
                    shape = MaterialTheme.shapes.small,
                    modifier = Modifier.fillMaxWidth().testTag("chat.codeBlock"),
                ) {
                    Text(
                        block.text,
                        fontFamily = FontFamily.Monospace,
                        style = MaterialTheme.typography.bodySmall,
                        modifier = Modifier.horizontalScroll(rememberScrollState()).padding(8.dp),
                    )
                }
                is MdBlock.Items -> Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    block.items.forEachIndexed { n, item ->
                        Row {
                            Text(if (block.ordered) "${n + 1}. " else "• ")
                            Text(annotated(item))
                        }
                    }
                }
                is MdBlock.Table -> Column(
                    modifier = Modifier.horizontalScroll(rememberScrollState()).testTag("chat.table"),
                ) {
                    TableRow(block.header, bold = true)
                    HorizontalDivider()
                    block.rows.forEach { TableRow(it, bold = false) }
                }
            }
        }
    }
}

@Composable
private fun TableRow(cells: List<List<MdRun>>, bold: Boolean) {
    Row {
        cells.forEach { cell ->
            Text(
                annotated(cell, forceBold = bold),
                style = MaterialTheme.typography.bodySmall,
                modifier = Modifier.padding(end = 16.dp, top = 2.dp, bottom = 2.dp),
            )
        }
    }
}
