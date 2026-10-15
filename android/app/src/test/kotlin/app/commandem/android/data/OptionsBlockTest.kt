package app.commandem.android.data

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class OptionsBlockTest {
    @Test
    fun parsesASingleChoiceBlock() {
        val text = """
            Which approach do you want?

            ```options
            Add tests now
            Refactor the tokenizer first
            Refactor, then tests
            ```
        """.trimIndent()
        val block = parseOptionsBlock(text)
        assertTrue(block != null)
        assertFalse(block!!.multi)
        assertEquals(listOf("Add tests now", "Refactor the tokenizer first", "Refactor, then tests"), block.options)
    }

    @Test
    fun parsesAMultiSelectBlock() {
        val text = """
            Pick any that apply:

            ```options-multi
            Run the tests
            Update the docs
            Bump the version
            ```
        """.trimIndent()
        val block = parseOptionsBlock(text)
        assertTrue(block != null)
        assertTrue(block!!.multi)
        assertEquals(3, block.options.size)
    }

    @Test
    fun blankLinesInsideTheBlockAreDropped() {
        val text = "```options\nOption A\n\nOption B\n```"
        val block = parseOptionsBlock(text)
        assertEquals(listOf("Option A", "Option B"), block!!.options)
    }

    @Test
    fun aBlockWithNoOptionsIsTreatedAsAbsent() {
        val text = "```options\n\n```"
        assertNull(parseOptionsBlock(text))
    }

    @Test
    fun ordinaryTextHasNoBlock() {
        assertNull(parseOptionsBlock("Just a normal reply, no choices here."))
    }

    @Test
    fun stripOptionsBlockRemovesOnlyTheFencedPortion() {
        val text = "Here are your options:\n\n```options\nA\nB\n```"
        val stripped = stripOptionsBlock(text)
        assertEquals("Here are your options:", stripped)
        assertFalse(stripped.contains("```"))
    }

    @Test
    fun stripOptionsBlockIsANoOpWhenThereIsNoBlock() {
        assertEquals("plain text", stripOptionsBlock("plain text"))
    }
}
