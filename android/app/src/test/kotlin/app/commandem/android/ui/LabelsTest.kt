package app.commandem.android.ui

import org.junit.Assert.assertEquals
import org.junit.Test

/**
 * Pure formatting tests -- no Compose runtime, no Android framework,
 * just the raw-wire-string -> display-string mapping both the queue and
 * inbox screens render.
 */
class LabelsTest {
    @Test
    fun phaseLabelCoversEveryWireValueInAgentsPhase() {
        // Mirrors internal/agents' Phase consts (agents.go) field-for-field.
        assertEquals("Queued", Labels.phaseLabel("queued"))
        assertEquals("Planning", Labels.phaseLabel("planning"))
        assertEquals("Awaiting approval", Labels.phaseLabel("awaiting-approval"))
        assertEquals("Needs a context decision", Labels.phaseLabel("awaiting_context_review"))
        assertEquals("Executing", Labels.phaseLabel("executing"))
        assertEquals("Waiting on quota", Labels.phaseLabel("waiting_quota"))
        assertEquals("Done", Labels.phaseLabel("done"))
        assertEquals("Failed", Labels.phaseLabel("failed"))
        assertEquals("Killed", Labels.phaseLabel("killed"))
        assertEquals("Running", Labels.phaseLabel("running"))
        assertEquals("Planned", Labels.phaseLabel("planned"))
        assertEquals("Executed", Labels.phaseLabel("executed"))
    }

    @Test
    fun phaseLabelFallsBackToATitleCasedRenderForAnUnrecognizedPhase() {
        // Forward-compatible: a phase this client doesn't know about yet
        // (a future agents.Phase) must still read as something sensible,
        // never "Unknown" or a raw snake_case dump.
        assertEquals("Retrying Soon", Labels.phaseLabel("retrying_soon"))
    }

    @Test
    fun phaseLabelOfABlankStringIsUnknown() {
        assertEquals("Unknown", Labels.phaseLabel(""))
    }

    @Test
    fun inboxKindLabelCoversEveryWireValueInGatherInbox() {
        // Mirrors cmd/commandem/inbox.go's inboxItem.Kind assignments.
        assertEquals("Approval", Labels.inboxKindLabel("approval"))
        assertEquals("Plan", Labels.inboxKindLabel("plan"))
        assertEquals("Killed run", Labels.inboxKindLabel("killed"))
        assertEquals("Run", Labels.inboxKindLabel("run"))
        assertEquals("Blocked", Labels.inboxKindLabel("blocked"))
        assertEquals("Conflict", Labels.inboxKindLabel("conflict"))
        assertEquals("Review", Labels.inboxKindLabel("review"))
    }

    @Test
    fun inboxKindLabelFallsBackToATitleCasedRenderForAnUnrecognizedKind() {
        assertEquals("Future Kind", Labels.inboxKindLabel("future_kind"))
    }

    @Test
    fun roadmapStatusLabelCoversEveryWireValue() {
        // Mirrors internal/roadmap's Mission status strings (roadmap.go).
        assertEquals("Now", Labels.roadmapStatusLabel("now"))
        assertEquals("Next", Labels.roadmapStatusLabel("next"))
        assertEquals("Later", Labels.roadmapStatusLabel("later"))
        assertEquals("Done", Labels.roadmapStatusLabel("done"))
    }

    @Test
    fun roadmapStatusLabelFallsBackToATitleCasedRenderForAnUnrecognizedStatus() {
        assertEquals("Future Status", Labels.roadmapStatusLabel("future_status"))
    }
}
