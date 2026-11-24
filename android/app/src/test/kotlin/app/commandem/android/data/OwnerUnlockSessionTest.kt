package app.commandem.android.data

import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** One screen-lock check opens a window; background time, lock and restart close it. */
class OwnerUnlockSessionTest {
    private val clock = FakeClock()
    private val auth = FakeOwnerAuthenticator()
    private fun session(a: OwnerAuthenticator = auth) = OwnerUnlockSession(a, now = { clock.nowMs })

    @Test
    fun aSecondCheckInsideTheWindowDoesNotPrompt() = runBlocking {
        val s = session()
        assertFalse(s.unlocked.value)
        assertEquals(OwnerAuthResult.Success, s.ensureUnlocked("r"))
        assertTrue(s.unlocked.value)
        clock.advanceMinutes(45) // foreground time does not close the window
        assertEquals(OwnerAuthResult.Success, s.ensureUnlocked("r"))
        assertEquals(1, auth.prompts)
    }

    @Test
    fun aShortBackgroundStayKeepsTheWindowOpen() = runBlocking {
        val s = session()
        s.ensureUnlocked("r")
        s.onBackgrounded()
        clock.advanceMinutes(10) // exactly ten minutes is not "more than"
        s.onForegrounded()
        assertTrue(s.unlocked.value)
        s.ensureUnlocked("r")
        assertEquals(1, auth.prompts)
    }

    @Test
    fun moreThanTenMinutesInTheBackgroundPromptsAgain() = runBlocking {
        val s = session()
        s.ensureUnlocked("r")
        s.onBackgrounded()
        clock.advanceMinutes(11)
        s.onForegrounded()
        assertFalse(s.unlocked.value)
        s.ensureUnlocked("r")
        assertEquals(2, auth.prompts)
    }

    @Test
    fun theBackgroundTimeoutAppliesEvenWithoutAForegroundEvent() = runBlocking {
        val s = session()
        s.ensureUnlocked("r")
        s.onBackgrounded()
        clock.advanceMinutes(11)
        s.ensureUnlocked("r")
        assertEquals(2, auth.prompts)
    }

    @Test
    fun aRestartPromptsAgain() = runBlocking {
        session().ensureUnlocked("r")
        val afterRestart = session() // a new process holds a new session
        assertFalse(afterRestart.unlocked.value)
        afterRestart.ensureUnlocked("r")
        assertEquals(2, auth.prompts)
    }

    @Test
    fun aDeviceLockClosesTheWindow() = runBlocking {
        val s = session()
        s.ensureUnlocked("r")
        s.onDeviceLocked()
        assertFalse(s.unlocked.value)
        s.ensureUnlocked("r")
        assertEquals(2, auth.prompts)
    }

    @Test
    fun lockNowClosesTheWindow() = runBlocking {
        val s = session()
        s.ensureUnlocked("r")
        s.lockNow()
        assertFalse(s.unlocked.value)
        s.ensureUnlocked("r")
        assertEquals(2, auth.prompts)
    }

    @Test
    fun aFailedOrCanceledCheckDoesNotOpenTheWindow() = runBlocking {
        val s = session()
        auth.next = OwnerAuthResult.Failed("no match")
        assertEquals(OwnerAuthResult.Failed("no match"), s.ensureUnlocked("r"))
        assertFalse(s.unlocked.value)
        auth.next = OwnerAuthResult.Canceled
        assertEquals(OwnerAuthResult.Canceled, s.ensureUnlocked("r"))
        assertFalse(s.unlocked.value)
        auth.next = OwnerAuthResult.Success
        s.ensureUnlocked("r")
        assertTrue(s.unlocked.value)
        assertEquals(3, auth.prompts)
    }
}
