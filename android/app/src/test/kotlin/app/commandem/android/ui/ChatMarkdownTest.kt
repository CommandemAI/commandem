package app.commandem.android.ui

import app.commandem.android.data.parseOptionsBlock
import java.io.File
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.int
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * Android chat markdown against the shared fixture every client renders
 * (contract/chat-format-fixture.md and .json): each element must appear in
 * the rendered output without its markup, so Android matches web and iOS.
 */
class ChatMarkdownTest {
    private fun contract(name: String): File =
        listOf("../../contract/$name", "../contract/$name").map(::File).first { it.exists() }

    private val source = contract("chat-format-fixture.md").readText()
    private val fixture: JsonObject = Json.parseToJsonElement(contract("chat-format-fixture.json").readText()).jsonObject
    private val elements: JsonArray = fixture.getValue("elements").jsonArray
    private val blocks = parseChatMarkdown(source)

    private fun element(kind: String): JsonObject =
        elements.map { it.jsonObject }.single { it.getValue("kind").jsonPrimitive.content == kind }

    private fun str(o: JsonObject, key: String) = o.getValue(key).jsonPrimitive.content
    private fun strs(o: JsonObject, key: String) = o.getValue(key).jsonArray.map { it.jsonPrimitive.content }

    private fun runs(): List<MdRun> = blocks.flatMap {
        when (it) {
            is MdBlock.Paragraph -> it.runs
            is MdBlock.Heading -> it.runs
            is MdBlock.Items -> it.items.flatten()
            is MdBlock.Table -> (it.header + it.rows.flatten()).flatten()
            is MdBlock.Code -> emptyList()
        }
    }

    @Test
    fun headingKeepsItsLevelAndText() {
        val e = element("heading")
        val h = blocks.filterIsInstance<MdBlock.Heading>().single()
        assertEquals(e.getValue("level").jsonPrimitive.int, h.level)
        assertEquals(str(e, "text"), h.runs.joinToString("") { it.text })
    }

    @Test
    fun boldItalicAndInlineCodeAreStyledRunsWithoutMarkers() {
        assertTrue(runs().any { it.bold && it.text == str(element("bold"), "text") })
        assertTrue(runs().any { it.italic && it.text == str(element("italic"), "text") })
        assertTrue(runs().any { it.code && it.text == str(element("inline_code"), "text") })
    }

    @Test
    fun codeBlockIsVerbatimWithItsLanguage() {
        val e = element("code_block")
        val c = blocks.filterIsInstance<MdBlock.Code>().single()
        assertEquals(str(e, "language"), c.language)
        assertEquals(str(e, "text"), c.text)
    }

    @Test
    fun orderedAndUnorderedListsKeepTheirItems() {
        val lists = blocks.filterIsInstance<MdBlock.Items>()
        val ordered = lists.single { it.ordered }
        val unordered = lists.single { !it.ordered }
        assertEquals(strs(element("ordered_list"), "items"), ordered.items.map { r -> r.joinToString("") { it.text } })
        assertEquals(strs(element("unordered_list"), "items"), unordered.items.map { r -> r.joinToString("") { it.text } })
    }

    @Test
    fun tableHasHeaderAndRowsAsCells() {
        val e = element("table")
        val t = blocks.filterIsInstance<MdBlock.Table>().single()
        assertEquals(strs(e, "header"), t.header.map { c -> c.joinToString("") { it.text } })
        val rows = e.getValue("rows").jsonArray.map { r -> r.jsonArray.map { it.jsonPrimitive.content } }
        assertEquals(rows, t.rows.map { r -> r.map { c -> c.joinToString("") { it.text } } })
    }

    @Test
    fun linkShowsItsLabelAndKeepsTheUrl() {
        val e = element("link")
        val link = runs().single { it.link != null }
        assertEquals(str(e, "text"), link.text)
        assertEquals(str(e, "url"), link.link)
    }

    @Test
    fun optionsFenceIsLeftToTheChipsAndNotRenderedAsText() {
        val e = element("options")
        val parsed = parseOptionsBlock(source)!!
        assertEquals(e.getValue("multi").jsonPrimitive.boolean, parsed.multi)
        assertEquals(strs(e, "items"), parsed.options)
        assertFalse(renderedPlainText(blocks).contains("Rerun the tests first"))
    }

    @Test
    fun noMarkupLeaksIntoRenderedText() {
        val rendered = renderedPlainText(blocks)
        for (bad in strs(fixture, "forbidden_in_rendered_text")) {
            assertFalse("rendered text contains $bad:\n$rendered", rendered.contains(bad))
        }
    }

    @Test
    fun unclosedMarkersStayLiteral() {
        val runs = (parseChatMarkdown("2 * 3 and **open").single() as MdBlock.Paragraph).runs
        assertEquals("2 * 3 and **open", runs.joinToString("") { it.text })
    }
}
