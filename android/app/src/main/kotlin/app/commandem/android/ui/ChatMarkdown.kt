package app.commandem.android.ui

/**
 * A small, pure Markdown reader for chat bubbles. It follows the shared
 * fixture every client renders (contract/chat-format-fixture.md): headings,
 * bold, italic, inline code, fenced code, ordered and unordered lists,
 * tables and links. Markers never reach the rendered text; an unclosed
 * marker stays literal. An options fence is skipped here because the chips
 * row renders it. No Compose types, so it is unit-testable on the JVM.
 */
data class MdRun(
    val text: String,
    val bold: Boolean = false,
    val italic: Boolean = false,
    val code: Boolean = false,
    val link: String? = null,
)

sealed class MdBlock {
    data class Paragraph(val runs: List<MdRun>) : MdBlock()
    data class Heading(val level: Int, val runs: List<MdRun>) : MdBlock()
    data class Code(val language: String, val text: String) : MdBlock()
    data class Items(val ordered: Boolean, val items: List<List<MdRun>>) : MdBlock()
    data class Table(val header: List<List<MdRun>>, val rows: List<List<List<MdRun>>>) : MdBlock()
}

private val headingRe = Regex("^(#{1,6})\\s+(.*?)\\s*#*\\s*$")
private val orderedRe = Regex("^\\s*\\d+[.)]\\s+(.*)$")
private val bulletRe = Regex("^\\s*[-*+]\\s+(.*)$")
private val tableSepRe = Regex("^\\s*\\|?\\s*:?-{1,}:?\\s*(\\|\\s*:?-{1,}:?\\s*)*\\|?\\s*$")

fun parseChatMarkdown(text: String): List<MdBlock> {
    val lines = text.replace("\r\n", "\n").split("\n")
    val out = mutableListOf<MdBlock>()
    val para = mutableListOf<String>()
    fun flush() {
        if (para.isNotEmpty()) {
            out += MdBlock.Paragraph(parseInline(para.joinToString("\n")))
            para.clear()
        }
    }
    var i = 0
    while (i < lines.size) {
        val line = lines[i]
        val trimmed = line.trim()
        if (trimmed.startsWith("```")) {
            flush()
            val lang = trimmed.removePrefix("```").trim()
            val body = mutableListOf<String>()
            i++
            while (i < lines.size && !lines[i].trim().startsWith("```")) {
                body += lines[i]
                i++
            }
            i++ // closing fence (or end of text when unterminated)
            if (!lang.startsWith("options")) out += MdBlock.Code(lang, body.joinToString("\n"))
            continue
        }
        if (trimmed.isEmpty()) {
            flush()
            i++
            continue
        }
        val heading = headingRe.matchEntire(trimmed)
        if (heading != null) {
            flush()
            out += MdBlock.Heading(heading.groupValues[1].length, parseInline(heading.groupValues[2]))
            i++
            continue
        }
        if (trimmed.contains('|') && i + 1 < lines.size && tableSepRe.matches(lines[i + 1]) && lines[i + 1].contains('-')) {
            flush()
            val header = cells(trimmed).map(::parseInline)
            val rows = mutableListOf<List<List<MdRun>>>()
            i += 2
            while (i < lines.size && lines[i].contains('|') && lines[i].isNotBlank()) {
                rows += cells(lines[i].trim()).map(::parseInline)
                i++
            }
            out += MdBlock.Table(header, rows)
            continue
        }
        val ordered = orderedRe.matchEntire(line)
        val bullet = bulletRe.matchEntire(line)
        if (ordered != null || bullet != null) {
            flush()
            val isOrdered = ordered != null
            val re = if (isOrdered) orderedRe else bulletRe
            val items = mutableListOf<List<MdRun>>()
            while (i < lines.size) {
                val m = re.matchEntire(lines[i]) ?: break
                items += parseInline(m.groupValues[1])
                i++
            }
            out += MdBlock.Items(isOrdered, items)
            continue
        }
        para += line
        i++
    }
    flush()
    return out
}

private fun cells(row: String): List<String> =
    row.trim().removePrefix("|").removeSuffix("|").split("|").map { it.trim() }

fun parseInline(text: String): List<MdRun> {
    val runs = mutableListOf<MdRun>()
    fun add(run: MdRun) {
        if (run.text.isEmpty()) return
        val last = runs.lastOrNull()
        if (last != null && last.copy(text = "") == run.copy(text = "") && !run.code && run.link == null) {
            runs[runs.lastIndex] = last.copy(text = last.text + run.text)
        } else {
            runs += run
        }
    }
    fun walk(s: String, bold: Boolean, italic: Boolean) {
        var i = 0
        val plain = StringBuilder()
        fun flushPlain() {
            if (plain.isNotEmpty()) add(MdRun(plain.toString(), bold = bold, italic = italic))
            plain.clear()
        }
        while (i < s.length) {
            val c = s[i]
            if (c == '`') {
                val end = s.indexOf('`', i + 1)
                if (end > i + 1) {
                    flushPlain()
                    add(MdRun(s.substring(i + 1, end), bold = bold, italic = italic, code = true))
                    i = end + 1
                    continue
                }
            } else if (c == '*' && s.startsWith("**", i)) {
                val end = s.indexOf("**", i + 2)
                if (end > i + 2 && !s[i + 2].isWhitespace()) {
                    flushPlain()
                    walk(s.substring(i + 2, end), true, italic)
                    i = end + 2
                    continue
                }
            } else if (c == '*' && i + 1 < s.length && !s[i + 1].isWhitespace() && s[i + 1] != '*') {
                val end = s.indexOf('*', i + 1)
                if (end > i + 1 && !s[end - 1].isWhitespace()) {
                    flushPlain()
                    walk(s.substring(i + 1, end), bold, true)
                    i = end + 1
                    continue
                }
            } else if (c == '[') {
                val close = s.indexOf("](", i + 1)
                val paren = if (close > i) s.indexOf(')', close + 2) else -1
                if (close > i + 1 && paren > close + 2) {
                    flushPlain()
                    add(MdRun(s.substring(i + 1, close), bold = bold, italic = italic, link = s.substring(close + 2, paren)))
                    i = paren + 1
                    continue
                }
            }
            plain.append(c)
            i++
        }
        flushPlain()
    }
    walk(text, false, false)
    return runs
}

/** The text a reader sees, with no markup: used by tests and accessibility labels. */
fun renderedPlainText(blocks: List<MdBlock>): String = blocks.joinToString("\n\n") { block ->
    fun r(runs: List<MdRun>) = runs.joinToString("") { it.text }
    when (block) {
        is MdBlock.Paragraph -> r(block.runs)
        is MdBlock.Heading -> r(block.runs)
        is MdBlock.Code -> block.text
        is MdBlock.Items -> block.items.mapIndexed { n, item ->
            (if (block.ordered) "${n + 1}. " else "• ") + r(item)
        }.joinToString("\n")
        is MdBlock.Table -> (listOf(block.header) + block.rows).joinToString("\n") { row ->
            row.joinToString("   ") { r(it) }
        }
    }
}
