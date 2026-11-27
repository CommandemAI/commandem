package app.commandem.android.data

import app.commandem.android.model.Approval
import app.commandem.android.model.ChatMessage
import app.commandem.android.model.ChatMessageDetail
import app.commandem.android.model.InboxItem
import app.commandem.android.model.RoadmapMission
import app.commandem.android.model.RoadmapProjectRollup
import app.commandem.android.model.Run

/**
 * Generic, invented sample content for demo mode. Project names match the
 * bundled status fixture. Nothing here refers to a real person, repository or
 * secret.
 */
internal object DemoData {
    const val SESSION = "sample-session"

    private fun inboxItem(
        kind: String, urgency: Int, project: String, title: String, detail: String, ref: String, age: String,
        risk: Int? = null, riskWhy: String? = null,
    ) = InboxItem(
        kind = kind, urgency = urgency, project = project, title = title, detail = detail,
        ref = ref, action = "", url = null, age = age, created = null, node = null,
        risk = risk, riskWhy = riskWhy,
    )

    val inbox: List<InboxItem> = listOf(
        inboxItem("approval", 1, "aurora-api", "Allow the integration suite to run",
            "The agent wants to run go test ./... against the staging fixtures.", "demo-approval-1", "2m ago",
            risk = 2, riskWhy = "Runs project tests; no network writes."),
        inboxItem("plan", 1, "catalyst-ui", "Plan ready: split the settings panel",
            "5 steps, touches 4 files. Review before the agent starts.", "demo-plan-1", "9m ago"),
        inboxItem("blocked", 2, "aurora-api", "Lint and integration checks are failing",
            "2 failing checks on main: lint, integration.", "demo-check-1", "24m ago"),
        inboxItem("review", 2, "beacon-sync", "PR #58 is waiting for review",
            "Retry backoff for the sync loop, 3 files changed.", "demo-pr-58", "1h ago"),
        inboxItem("run", 3, "harbor-mobile", "Run finished: update the onboarding copy",
            "Done in 6 minutes. 2 files changed, checks passed.", "demo-run-done", "2h ago"),
        inboxItem("approval", 2, "embergate", "Allow editing the deploy config",
            "The agent wants to change deploy/staging.yaml.", "demo-approval-2", "3h ago",
            risk = 3, riskWhy = "Edits a deployment file."),
    )

    private fun run(id: String, project: String, task: String, phase: String, live: String? = null, err: String? = null, tokens: Long = 0) =
        Run(
            runId = id, project = project, task = task, phase = phase, kind = null, account = null,
            err = err, outTokens = tokens, startedAt = null, live = live, node = null,
            swarmId = null, swarmWorker = null,
        )

    val runs: List<Run> = listOf(
        run("demo-run-1", "driftwood-cli", "Add a --json flag to the list command", "executing",
            live = "Editing cmd/list.go", tokens = 18_400),
        run("demo-run-2", "aurora-api", "Verify the status endpoint", "awaiting-approval",
            live = "Waiting to run the integration suite"),
        run("demo-run-3", "catalyst-ui", "Split the settings panel into sections", "queued"),
        run("demo-run-4", "harbor-mobile", "Update the onboarding copy", "done", tokens = 9_100),
        run("demo-run-5", "beacon-sync", "Add retry backoff to the sync loop", "failed",
            err = "2 tests failed: TestRetryBackoffCap, TestRetryJitter", tokens = 22_700),
        run("demo-run-6", "fjord-docs", "Refresh the install guide screenshots", "done", tokens = 5_300),
    )

    val approvals: List<Approval> = listOf(
        Approval("demo-approval-1", "aurora-api", "Run tests",
            "go test ./... -run Integration against the staging fixtures", null, null, "bash",
            "demo-run-2", null),
        Approval("demo-approval-2", "embergate", "Edit file",
            "Change deploy/staging.yaml: raise replicas from 2 to 3", null, null, "edit",
            "demo-run-7", null),
        Approval("demo-approval-3", "glacier-notes", "Run command",
            "npm install --save-dev prettier@3 to format the notes exporter", null, null, "bash",
            "demo-run-8", null),
        Approval("demo-approval-4", "catalyst-ui", "Write file",
            "Create src/settings/SectionNav.tsx (new component, about 60 lines)", null, null, "write",
            "demo-run-3", null),
    )

    val rollups: List<RoadmapProjectRollup> = listOf(
        RoadmapProjectRollup("aurora-api", "Stabilize the integration suite", 3, 5),
        RoadmapProjectRollup("beacon-sync", "Retry backoff and jitter", 2, 4),
        RoadmapProjectRollup("catalyst-ui", "Settings panel redesign", 1, 5),
        RoadmapProjectRollup("harbor-mobile", "Onboarding refresh", 4, 6),
    )

    val missions: List<RoadmapMission> = listOf(
        RoadmapMission("aurora-api", "demo-m1", 1, "Stabilize the integration suite", "now",
            "Fix the flaky status check, then gate merges on it.", null, 3, 5),
        RoadmapMission("beacon-sync", "demo-m2", 1, "Retry backoff and jitter", "now",
            "Cap the backoff and add jitter to the sync loop.", null, 2, 4),
        RoadmapMission("harbor-mobile", "demo-m3", 1, "Onboarding refresh", "now",
            "New copy and a shorter first-run flow.", null, 4, 6),
        RoadmapMission("catalyst-ui", "demo-m4", 1, "Settings panel redesign", "next",
            "Split the panel into sections with a side nav.", null, 1, 5),
        RoadmapMission("fjord-docs", "demo-m5", 1, "Install guide v2", "next",
            "Fresh screenshots and a troubleshooting section.", null, 0, 3),
    )

    private fun msg(role: String, text: String, vararg details: ChatMessageDetail) =
        ChatMessage(role, text, null, details.toList())

    private fun tool(title: String, text: String, output: String? = null, failed: Boolean = false) =
        ChatMessageDetail("tool", title, text, output, null, failed)

    val chat: List<ChatMessage> = listOf(
        msg("user", "The integration check on aurora-api keeps failing on main. Can you find out why?"),
        msg("assistant", "I'll start by running the integration suite to see the failure.",
            tool("Run tests", "go test ./... -run Integration", "FAIL TestStatusEndpoint (0.42s)", failed = true)),
        msg("assistant", "TestStatusEndpoint fails because it reads the response before the server finishes " +
            "warming its cache. The handler returns an empty uptime on the first call."),
        msg("user", "Is it the test or the handler?"),
        msg("assistant", "The handler. It reports uptime from a value that is set after the first request. " +
            "I'd initialize it at startup and keep the test as it is."),
        msg("user", "Do that, and add a regression test."),
        msg("assistant", "Done. I moved the uptime start into the server constructor and added " +
            "TestStatusUptimeOnFirstCall.",
            tool("Edit file", "internal/server/status.go"),
            tool("Run tests", "go test ./...", "ok  aurora-api/internal/server  0.31s")),
        msg("assistant", "All checks pass locally, and the new test fails on the old code. " +
            "The change is ready for your review as one commit."),
    )
}
