package app.commandem.android.data

import java.net.InetAddress
import java.net.UnknownHostException
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test

/** Plain http may only reach a Tailscale address or this device. */
class HostPolicyTest {
    private val noDns: (String) -> List<InetAddress> = { fail("unexpected DNS lookup for $it"); emptyList() }

    private fun refused(address: String, resolver: (String) -> List<InetAddress> = noDns): String {
        try {
            resolveRoute(address, resolver)
        } catch (error: ApiException) {
            return error.message.orEmpty()
        }
        fail("$address was allowed")
        return ""
    }

    @Test
    fun cleartextRangeBoundaries() {
        val allowed = listOf(
            "127.0.0.1", "127.255.255.254", "100.64.0.0", "100.100.1.2", "100.127.255.255",
            "::1", "fd7a:115c:a1e0::1", "fd7a:115c:a1e0:ffff:ffff:ffff:ffff:ffff",
        )
        val blocked = listOf(
            "100.63.255.255", "100.128.0.0", "192.168.1.20", "10.0.2.2", "172.16.0.1", "8.8.8.8",
            "126.255.255.255", "128.0.0.1", "0.0.0.0", "169.254.1.1",
            "fd7a:115c:a1e1::1", "fd7a:115c:a1df:ffff::1", "fe80::1", "2001:db8::1", "::",
        )
        for (host in allowed) {
            assertTrue(host, HostPolicy.isCleartextAllowed(HostPolicy.parseLiteral(host)!!))
        }
        for (host in blocked) {
            assertFalse(host, HostPolicy.isCleartextAllowed(HostPolicy.parseLiteral(host)!!))
        }
    }

    @Test
    fun onlyStrictLiteralsParseWithoutDns() {
        for (notLiteral in listOf("2130706433", "0x7f.0.0.1", "127.1", "256.0.0.1", "mac.tail1234.ts.net", "localhost", "")) {
            assertNull(notLiteral, HostPolicy.parseLiteral(notLiteral))
        }
        assertEquals("127.0.0.1", HostPolicy.parseLiteral("127.0.0.1")!!.hostAddress)
        assertTrue(HostPolicy.isCleartextAllowed(HostPolicy.parseLiteral("[::1]")!!))
    }

    @Test
    fun plainHttpToLiteralTailscaleOrLoopbackIsAllowedWithoutDns() {
        assertEquals("http://100.101.102.103:7375/api/pair", resolveRoute("http://100.101.102.103:7375/api/pair", noDns).toString())
        assertEquals("http://127.0.0.1:7375/api/status", resolveRoute("http://127.0.0.1:7375/api/status", noDns).toString())
        assertEquals("http://[fd7a:115c:a1e0::5]:7375/api/status", resolveRoute("http://[fd7a:115c:a1e0::5]:7375/api/status", noDns).toString())
    }

    @Test
    fun plainHttpToOtherAddressesIsRefusedWithAClearMessage() {
        for (address in listOf("http://192.168.1.20:7375/api/pair", "http://10.0.2.2:7375/api/pair", "http://203.0.113.9/api/pair", "http://[2001:db8::1]:7375/api/pair")) {
            assertEquals(address, HostPolicy.CLEARTEXT_REFUSED, refused(address))
        }
    }

    @Test
    fun aNameIsAllowedOnlyWhenEveryResolvedAddressIsAllowedAndTheAddressIsDialed() {
        val tailscale = InetAddress.getByAddress(byteArrayOf(100, 100, 7, 9))
        val lan = InetAddress.getByAddress(byteArrayOf(192.toByte(), 168.toByte(), 1, 20))
        val route = resolveRoute("http://mac.tail1234.ts.net:7375/api/queue?limit=50") { listOf(tailscale) }
        assertEquals("the checked address must be the one dialed", "http://100.100.7.9:7375/api/queue?limit=50", route.toString())
        assertEquals(HostPolicy.CLEARTEXT_REFUSED, refused("http://mac.local:7375/api/pair") { listOf(lan) })
        assertEquals(HostPolicy.CLEARTEXT_REFUSED, refused("http://mixed.example:7375/api/pair") { listOf(tailscale, lan) })
        assertEquals(HostPolicy.CLEARTEXT_REFUSED, refused("http://empty.example:7375/api/pair") { emptyList() })
        assertTrue(refused("http://gone.example:7375/api/pair") { throw UnknownHostException(it) }.contains("gone.example"))
    }

    @Test
    fun httpsIsAllowedToAnyHostAndNeverResolvedByThePolicy() {
        assertEquals("https://192.168.1.20:7375/api/pair", resolveRoute("https://192.168.1.20:7375/api/pair", noDns).toString())
        assertEquals("https://mac.example:7375/api/pair", resolveRoute("https://mac.example:7375/api/pair", noDns).toString())
    }

    @Test
    fun addressesWithoutAnHttpSchemeAreRefused() {
        for (address in listOf("100.101.102.103:7375", "ftp://100.101.102.103/x", "not a url", "http:///api/pair", "")) {
            assertEquals(address, HostPolicy.INVALID_ADDRESS, refused(address))
        }
    }

    @Test
    fun theRealPairingCallRefusesAPublicHttpAddressBeforeConnecting() = runBlocking {
        val started = System.nanoTime()
        val failure = try {
            pairDevice("http://192.0.2.1:7375", "123456", "Example phone")
            null
        } catch (error: ApiException) {
            error
        }
        assertEquals(HostPolicy.CLEARTEXT_REFUSED, failure?.message)
        assertTrue("refused by policy, not by a network timeout", (System.nanoTime() - started) < 2_000_000_000L)
    }
}
