package app.commandem.android.ui

import app.commandem.android.data.ApiException
import java.io.File
import java.io.IOException
import java.net.ConnectException
import java.net.SocketTimeoutException
import java.net.UnknownHostException
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Test

/**
 * One read-failure block on web, iOS and Android: title, reason, Try again.
 * Kinds, words and labels are contract/vocab.json read_failure_*; rewording
 * either side fails here. Mapping matches web/src/api/readFailure.ts.
 */
class ReadFailureTest {
    private val vocab = Json.parseToJsonElement(
        generateSequence(File("").absoluteFile) { it.parentFile }
            .map { File(it, "contract/vocab.json") }
            .first { it.isFile }
            .readText(),
    ).jsonObject

    @Test
    fun kindsWordsAndLabelsAreTheVocab() {
        assertEquals(
            vocab.getValue("read_failure_kinds").jsonArray.map { it.jsonPrimitive.content },
            ReadFailure.Kind.entries.map { it.id },
        )
        val words = vocab.getValue("read_failure_words").jsonObject.mapValues { it.value.jsonPrimitive.content }
        assertEquals(words, ReadFailure.Kind.entries.associate { it.id to ReadFailure.words(it) })
        val labels = vocab.getValue("read_failure_labels").jsonObject
        assertEquals(labels.getValue("title").jsonPrimitive.content, ReadFailure.TITLE)
        assertEquals(labels.getValue("retry").jsonPrimitive.content, ReadFailure.RETRY)
    }

    @Test
    fun exceptionsMapToKinds() {
        assertEquals(ReadFailure.Kind.OFFLINE, ReadFailure.kind(UnknownHostException("x")))
        assertEquals(ReadFailure.Kind.REFUSED, ReadFailure.kind(ConnectException("x")))
        assertEquals(ReadFailure.Kind.TIMEOUT, ReadFailure.kind(SocketTimeoutException("x")))
        assertEquals(ReadFailure.Kind.UNKNOWN, ReadFailure.kind(IOException("x")))
    }

    @Test
    fun httpStatusesMapToKinds() {
        assertEquals(ReadFailure.Kind.UNAUTHORIZED, ReadFailure.kind(ApiException("bad", 401)))
        assertEquals(ReadFailure.Kind.SERVER, ReadFailure.kind(ApiException("bad", 500)))
        assertEquals(ReadFailure.Kind.SERVER, ReadFailure.kind(ApiException("bad", 503)))
        assertEquals(ReadFailure.Kind.TIMEOUT, ReadFailure.kind(ApiException("bad", 504)))
        assertEquals(ReadFailure.Kind.TIMEOUT, ReadFailure.kind(ApiException("bad", 408)))
        assertEquals(ReadFailure.Kind.UNKNOWN, ReadFailure.kind(ApiException("bad", 404)))
    }

    @Test
    fun reasonUsesPlainWordsAndKeepsASpecificMessage() {
        assertEquals(ReadFailure.words(ReadFailure.Kind.OFFLINE), ReadFailure.reason(UnknownHostException("Unable to resolve host x"), "Could not load."))
        assertEquals(ReadFailure.words(ReadFailure.Kind.UNAUTHORIZED), ReadFailure.reason(ApiException("Invalid token", 401), "f"))
        assertEquals("no such project", ReadFailure.reason(ApiException("no such project", 404), "f"))
        assertEquals("The server did not answer.", ReadFailure.reason(ApiException("The server did not answer."), "f"))
        assertEquals("fallback", ReadFailure.reason(IOException(""), "fallback"))
    }

    @Test
    fun noWordHasADash() {
        for (kind in ReadFailure.Kind.entries) {
            val w = ReadFailure.words(kind)
            assertFalse(w, w.contains('—') || w.contains('–'))
        }
    }
}
