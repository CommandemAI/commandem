package app.commandem.android.copy

import java.io.File
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * No em-dash in text a user can read: string resources and Kotlin string
 * literals in the app's main sources. Comments are not checked.
 */
class CopyLintTest {
    private val main = File("src/main")

    @Test
    fun stringResourcesHaveNoEmDash() {
        val files = File(main, "res").walkTopDown()
            .filter { it.isFile && it.parentFile.name.startsWith("values") && it.name == "strings.xml" }
            .toList()
        assertTrue("strings.xml not found from ${File("").absolutePath}", files.isNotEmpty())
        val offenders = files.flatMap { file ->
            val text = file.readText().replace(Regex("<!--.*?-->", RegexOption.DOT_MATCHES_ALL), "")
            text.lines().filter(::hasEmDash).map { "${file.name}: ${it.trim()}" }
        }
        assertEquals(emptyList<String>(), offenders)
    }

    @Test
    fun kotlinStringLiteralsHaveNoEmDash() {
        val files = File(main, "kotlin").walkTopDown().filter { it.isFile && it.extension == "kt" }.toList()
        assertTrue("main sources not found from ${File("").absolutePath}", files.size > 10)
        val offenders = files.flatMap { file ->
            stringLiterals(file.readText()).filter(::hasEmDash).map { "${file.name}: $it" }
        }
        assertEquals(emptyList<String>(), offenders)
    }

    @Test
    fun theScannerSeesLiteralsAndSkipsComments() {
        val dash = "—"
        val source = listOf(
            "// comment $dash one",
            "/* block $dash two */",
            "val a = \"shown $dash three\" // trailing $dash four",
            "val b = \"\"\"raw $dash five\"\"\"",
            "val c = \"url http://x/y\" + '\"' + \"after $dash six\"",
        ).joinToString("\n")
        val found = stringLiterals(source).filter(::hasEmDash)
        assertEquals(listOf("shown $dash three", "raw $dash five", "after $dash six"), found)
        assertTrue(hasEmDash("a\\u2014b"))
    }

    private fun hasEmDash(text: String): Boolean =
        text.contains('—') || text.contains("\\u2014") || text.contains("&#8212;") ||
            text.contains("&#x2014;", ignoreCase = true) || text.contains("&mdash;")

    /** A small Kotlin lexer: returns the contents of string literals, skipping comments. */
    private fun stringLiterals(source: String): List<String> {
        val out = mutableListOf<String>()
        var i = 0
        val n = source.length
        while (i < n) {
            when {
                source.startsWith("//", i) -> {
                    i = source.indexOf('\n', i).let { if (it < 0) n else it }
                }
                source.startsWith("/*", i) -> {
                    i = source.indexOf("*/", i + 2).let { if (it < 0) n else it + 2 }
                }
                source.startsWith("\"\"\"", i) -> {
                    val end = source.indexOf("\"\"\"", i + 3).let { if (it < 0) n else it }
                    out.add(source.substring(i + 3, end))
                    i = end + 3
                }
                source[i] == '"' -> {
                    var j = i + 1
                    while (j < n && source[j] != '"' && source[j] != '\n') {
                        if (source[j] == '\\') j++
                        j++
                    }
                    out.add(source.substring(i + 1, minOf(j, n)))
                    i = j + 1
                }
                source[i] == '\'' -> {
                    var j = i + 1
                    while (j < n && source[j] != '\'' && source[j] != '\n') {
                        if (source[j] == '\\') j++
                        j++
                    }
                    i = j + 1
                }
                else -> i++
            }
        }
        return out
    }
}
