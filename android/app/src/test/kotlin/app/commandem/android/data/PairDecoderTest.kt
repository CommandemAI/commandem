package app.commandem.android.data

import java.io.File
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Test

class PairResponseDecoderTest {
    @Test
    fun decodesTheRealFixture() {
        val path = File("../../contract/fixtures/pair_response/normal.json")
        check(path.exists()) { "fixture missing at ${path.absolutePath}" }
        val result = PairResponseDecoder.decode(path.readText())
        assertEquals("a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4", result.token)
        assertEquals("Example phone", result.name)
        assertEquals("read", result.scope)
        assertEquals(true, result.allowDispatch)
    }
}

class PairDevicesDecoderTest {
    @Test
    fun decodesTheRealFixture() {
        val path = File("../../contract/fixtures/pair_devices/normal.json")
        check(path.exists()) { "fixture missing at ${path.absolutePath}" }
        val response = PairDevicesDecoder.decode(path.readText())
        assertEquals(1, response.schemaVersion)
        assertEquals(2, response.devices.size)
        val first = response.devices[0]
        assertEquals("Example phone", first.name)
        assertEquals("read", first.scope)
        assertNotNull(first.created)
        assertNotNull(first.lastSeen)

        val second = response.devices[1]
        assertEquals("dispatch", second.scope)
        assertNull("no last_seen in the fixture's second entry", second.lastSeen)
    }
}
