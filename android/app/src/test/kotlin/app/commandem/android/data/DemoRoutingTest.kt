package app.commandem.android.data

import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Test

class DemoRoutingTest {
    @Test
    fun demoNeverConstructsLiveClientEvenWithSavedCredentials() {
        val demo = DemoCommandemApi { StatusDecoder.decode("""{"attention":[],"active":[],"idle":[]}""") }
        val saved = Connection(baseUrl = "https://example.invalid", token = "fixture")
        val api = commandemApiFor(demo, saved) { error("Demo constructed the live client") }
        assertSame(demo, api)
    }

    @Test
    fun normalUnpairedSessionHasNoClient() {
        assertNull(commandemApiFor(null, null) { error("Unpaired session constructed a client") })
    }
}
