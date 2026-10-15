package app.commandem.android.ui

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * [isKillablePhase] mirrors `isTerminalRunPhase` (cmd/commandem/web.go)
 * inverted: QueueScreen only shows a Kill button for a run that isn't
 * already finished.
 */
class IsKillablePhaseTest {
    @Test
    fun terminalPhasesAreNotKillable() {
        assertFalse(isKillablePhase("done"))
        assertFalse(isKillablePhase("failed"))
        assertFalse(isKillablePhase("killed"))
        assertFalse(isKillablePhase("executed"))
    }

    @Test
    fun inFlightPhasesAreKillable() {
        assertTrue(isKillablePhase("queued"))
        assertTrue(isKillablePhase("planning"))
        assertTrue(isKillablePhase("executing"))
        assertTrue(isKillablePhase("waiting_quota"))
        assertTrue(isKillablePhase("awaiting-approval"))
        assertTrue(isKillablePhase("awaiting_context_review"))
        assertTrue(isKillablePhase("running"))
        assertTrue(isKillablePhase("planned"))
    }

    @Test
    fun anUnrecognizedFuturePhaseDefaultsToKillable() {
        // Forward-compatible by design: a future in-flight phase this
        // client doesn't know yet should still offer the brake, not hide it.
        assertTrue(isKillablePhase("retrying_soon"))
    }
}
