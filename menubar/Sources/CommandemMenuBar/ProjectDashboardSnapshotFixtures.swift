import AppKit
import Foundation
import SwiftUI

/// No CommandemModel, registry, filesystem manifest lookup, provider, input,
/// preferences or CLI transport. This captures Region, not Roadmap routing.
@MainActor
enum ProjectDashboardSnapshotFixtures {
    typealias Controller = ProjectDashboardLoading.Controller
    enum State: String {
        case knownNoManifest, unknown, stale
        var disclosure: String {
            switch self {
            case .knownNoManifest: return "Synthetic project · declared no-manifest context"
            case .unknown: return "Synthetic project · unknown saved sources"
            case .stale: return "Synthetic project · stale saved observations"
            }
        }
    }
    enum Failure: Error { case fixtureShape, prewarmDidNotSettle, cooperativeCleanupUnresolved }
    @MainActor
    struct Sample {
        let name: String
        let size: CGSize
        let dark: Bool
        let state: State
        let project: String
        let controller: Controller

        var view: some View {
            VStack(spacing: 0) {
                Text(state.disclosure + " · no live reads or dispatch")
                    .font(.caption2).foregroundStyle(.secondary)
                    .frame(maxWidth: .infinity, alignment: .leading).padding(8)
                Divider()
                ProjectDashboardRegion(project: project, controller: controller, findPaneKey: nil,
                    onOpenMissions: {}, onOpenNews: {})
            }
            .preferredColorScheme(dark ? .dark : .light)
        }
        func retire() { controller.deactivate() }
    }
    @MainActor
    private final class Delivery {
        let expected: Controller.Context
        let value: ProjectDashboardSnapshot
        private(set) var calls = 0
        init(expected: Controller.Context, value: ProjectDashboardSnapshot) {
            self.expected = expected; self.value = value
        }
        func respond(_ request: Controller.Request) -> Controller.Completion {
            calls += 1
            guard calls == 1, request.context == expected else { return .closed(.failure(.loadFailed)) }
            return .closed(.value(value)) // Synthetic loader claim, never physical child proof.
        }
    }

    // Copied private synthetic R3 fixture data, not actual Go process output.
    private static let seed = Data((#"""
{
  "schema_version": 1,
  "project": {
    "name": "Fixture",
    "working_dir": "/fixture/project"
  },
  "observed_at": "2026-11-03T00:00:00Z",
  "tracker": {
    "status": "available",
    "as_of": null,
    "reason": "Stored lane/run observations; liveness and delivery are not verified.",
    "rows": [
      {
        "kind": "lane",
        "id": "codex@fixture",
        "agent": "codex",
        "model": null,
        "account": null,
        "state": "busy",
        "live_verified": false,
        "current_task": null,
        "run_id": null,
        "session_id": "fixture-session",
        "last_completed": null,
        "actions": {
          "open": {
            "available": false,
            "reason": "Exact native route must be resolved by the client."
          },
          "steer": {
            "available": false,
            "reason": "Delivery authority not established."
          },
          "stop": {
            "available": false,
            "reason": "Exact live target not verified."
          }
        }
      }
    ],
    "has_more": false
  },
  "account_slots": {
    "status": "unavailable",
    "reason": "Account-bound lane capacity is not delivered.",
    "used": null,
    "limit": null
  },
  "missions": {
    "status": "available",
    "as_of": null,
    "reason": "Saved project manifest, not executing task evidence.",
    "rows": [
      {
        "id": "m-fixture",
        "title": "Example work",
        "status": "now",
        "done": 1,
        "total": 3
      }
    ],
    "has_more": false
  },
  "news": {
    "status": "unavailable",
    "as_of": null,
    "reason": "No saved exact-project activity observation available.",
    "rows": [],
    "has_more": false
  },
  "needs_you": {
    "status": "unavailable",
    "as_of": null,
    "reason": "No safely bounded canonical project Inbox reader; open Inbox for authoritative review.",
    "rows": [],
    "has_more": false
  },
  "health": {
    "status": "unavailable",
    "as_of": null,
    "reason": "No saved project snapshot available.",
    "project": null
  },
  "usage": {
    "status": "unavailable",
    "as_of": null,
    "reason": "No account-bound saved usage evidence; no provider probe was made.",
    "rows": [],
    "has_more": false
  },
  "limits": [
    "Saved observations do not verify process liveness, delivery, or account capacity."
  ],
  "sources": {
    "lanes": {
      "status": "available",
      "as_of": null,
      "reason": "Synthetic saved source observation"
    },
    "runs": {
      "status": "available",
      "as_of": null,
      "reason": "Synthetic saved source observation"
    },
    "receipts": {
      "status": "missing",
      "as_of": null,
      "reason": "Synthetic saved source observation"
    },
    "snapshot": {
      "status": "unavailable",
      "as_of": null,
      "reason": "Synthetic saved source observation"
    }
  }
}
"""# + "\n").utf8)

    private static let cases: [(String, State, CGFloat, Bool)] = [
        ("21-dashboard-region-no-manifest-wide-light", .knownNoManifest, 900, false),
        ("21-dashboard-region-no-manifest-narrow-dark", .knownNoManifest, 420, true),
        ("21-dashboard-region-unknown-wide-dark", .unknown, 900, true),
        ("21-dashboard-region-unknown-narrow-light", .unknown, 420, false),
        ("21-dashboard-region-stale-wide-light", .stale, 900, false),
        ("21-dashboard-region-stale-narrow-dark", .stale, 420, true),
    ]
    @MainActor
    private struct Prepared {
        let sample: Sample
        let delivery: Delivery
        let context: Controller.Context
        let value: ProjectDashboardSnapshot
        var controller: Controller { sample.controller }
    }
    private static func prepare(_ item: (String, State, CGFloat, Bool)) throws -> Prepared {
        let (name, state, width, dark) = item
        let project = "Dashboard Synthetic"
        let value = try ProjectDashboardSnapshot.decode(payload(state, project: project),
            expectedProject: project, expectedWorkingDirectory: "/synthetic/dashboard/no-manifest")
        let context = Controller.Context(project: project,
            executable: "/synthetic/not-an-executable", mountID: UUID())
        let delivery = Delivery(expected: context, value: value)
        let controller = Controller(loader: { request in await delivery.respond(request) })
        controller.configure(context); controller.setVisible(true)
        let sample = Sample(name: name, size: CGSize(width: width, height: 760), dark: dark,
                            state: state, project: project, controller: controller)
        return Prepared(sample: sample, delivery: delivery, context: context, value: value)
    }
    private static func settled(_ prepared: Prepared) -> Bool {
        let controller = prepared.controller
        return controller.currentTask == nil && controller.inFlightRequest == nil
            && controller.context == prepared.context && controller.isVisible
            && controller.phase == .idle && controller.failure == nil && controller.value == prepared.value
            && prepared.delivery.calls == 1 && controller.counts.loaderCalls == 1
            && controller.counts.returnedLoads == 1 && controller.counts.valuePublications == 1
    }

    // MARK: Healthy, realistic-shape samples (Overview polish)
    // Synthetic data in the shape the Go projection emits for a busy project:
    // fresh sources (so the document says only "Updated Nm ago"), a Needs-you
    // item or a clear inbox, real task titles. Not part of `cases`: the six
    // logical prewarms the hidden-capture controls count are unchanged.
    enum HealthyKind { case needsItem, clear }
    static func healthyPayload(_ kind: HealthyKind, project: String) throws -> Data {
        func iso(_ minutesAgo: Double) -> String {
            ISO8601DateFormatter().string(from: Date().addingTimeInterval(-minutesAgo * 60))
        }
        let none = NSNull()
        let hints: [String: Any] = [
            "open": ["available": false, "reason": "Exact native route must be resolved by the client."],
            "steer": ["available": false, "reason": "Delivery authority not established."],
            "stop": ["available": false, "reason": "Exact live target not verified."]]
        func lane(_ agent: String, _ state: String, _ n: Int = 0) -> [String: Any] {
            ["kind": "lane", "id": "\(agent)@fixture-\(state)\(n == 0 ? "" : "-\(n)")", "agent": agent, "model": none, "account": none,
             "state": state, "live_verified": false, "current_task": none, "recorded_task": none, "run_id": none,
             "session_id": "fixture-session-\(agent)", "last_completed": none, "actions": hints]
        }
        func run(_ id: String, task: String, agent: String, model: String) -> [String: Any] {
            ["kind": "run", "id": id, "agent": agent, "model": model, "account": "work", "state": "done",
             "live_verified": false, "current_task": none, "recorded_task": task, "run_id": id,
             "session_id": "fixture-session-\(id)",
             "last_completed": ["run_id": id, "task": task, "reason": "verified", "finished_at": iso(190)],
             "actions": hints]
        }
        // Four identical task-less claude lanes, the shape the Overview collapses.
        var trackerRows: [[String: Any]] = [lane("codex", "busy")]
        for n in 1...4 { trackerRows.append(lane("claude", "unknown", n)) }
        trackerRows.append(run("run-1", task: "TASK: Mission 772 audit fixes for the swarm template store (internal/swarmtemplate)", agent: "codex", model: "gpt-6-astra"))
        trackerRows.append(run("run-2", task: "TASK WIN-1: make internal/store and internal/policy compile for Windows behind a portable file-lock package", agent: "codex", model: "gpt-6-astra"))
        let tracker: [String: Any] = ["status": "available", "as_of": iso(2),
            "reason": "Stored lane/run observations; liveness and delivery are not verified.",
            "rows": trackerRows, "has_more": false]
        let needs: [String: Any]
        switch kind {
        case .needsItem:
            needs = ["status": "available", "as_of": iso(2),
                "reason": "Approvals, plans and runs. PR reviews, reminders and sync conflicts are in Inbox.",
                "rows": [["kind": "plan", "title": "Add a per-project Overview polish pass", "detail": "plan awaiting your approval", "ref": "run-9"],
                         ["kind": "run", "title": "Fix flaky registry test", "detail": "failed: exit status 1", "ref": "run-7"]],
                "has_more": false]
        case .clear:
            needs = ["status": "available", "as_of": iso(2),
                "reason": "Nothing is waiting on you from approvals, plans or runs. PR reviews, reminders and sync conflicts are in Inbox.",
                "rows": [], "has_more": false]
        }
        let root: [String: Any] = [
            "schema_version": 1,
            "project": ["name": project, "working_dir": "/synthetic/dashboard/no-manifest"],
            "observed_at": iso(0), "tracker": tracker,
            "account_slots": ["status": "unavailable", "reason": "Account-bound lane capacity is not delivered.", "used": none, "limit": none],
            "missions": ["status": "available", "as_of": iso(30), "reason": "Saved local observation; no live probe performed.",
                "rows": [["id": "m-1", "title": "Build a per-project dashboard with agent tracking and honest source state", "status": "now", "done": 2, "total": 4],
                         ["id": "m-2", "title": "Group transcript activity consistently across agents", "status": "now", "done": 4, "total": 10],
                         ["id": "m-3", "title": "Design relevant contextual menus across macOS surfaces", "status": "next", "done": 3, "total": 7]],
                "has_more": false],
            "news": ["status": "available", "as_of": iso(12), "reason": "Exact-project bounded retained activity.",
                "rows": [["id": "n-1", "kind": "commit", "project": project, "ts": iso(12), "title": "fix(cli): read Needs-you from stored evidence", "detail": "2 files changed"],
                         ["id": "n-2", "kind": "commit", "project": project, "ts": iso(95), "title": "feat(ui): group tool activity per message", "detail": ""]],
                "has_more": false],
            "needs_you": needs,
            "health": ["status": "available", "as_of": iso(3), "reason": "Saved snapshot Git/monitor facts.",
                "project": ["git": ["branch": "main", "dirty": false, "ahead": 2, "behind": 0, "dirty_file_count": 0,
                                    "fetched_at": none, "last_commit_time": iso(12), "last_commit_subject": "fix(cli): read Needs-you"],
                            "monitor": none, "last_action": "check passed", "last_action_time": iso(40), "workbench_count": 6]],
            "usage": ["status": "unavailable", "as_of": none, "reason": "No account-bound saved usage evidence; no provider probe was made.", "rows": [], "has_more": false],
            "limits": ["Saved observations do not verify process liveness, delivery, or account capacity."],
            "sources": ["lanes": ["status": "available", "as_of": iso(2), "reason": "Stored lane ledger only"],
                        "runs": ["status": "available", "as_of": iso(2), "reason": "Saved local observation"],
                        "snapshot": ["status": "available", "as_of": iso(3), "reason": "Saved snapshot"]]]
        return try JSONSerialization.data(withJSONObject: root, options: [.sortedKeys])
    }
    static func makeHealthySample(_ kind: HealthyKind, name: String, width: CGFloat, dark: Bool) throws -> Sample {
        let project = "Dashboard Synthetic"
        let value = try ProjectDashboardSnapshot.decode(healthyPayload(kind, project: project),
            expectedProject: project, expectedWorkingDirectory: "/synthetic/dashboard/no-manifest")
        let context = Controller.Context(project: project, executable: "/synthetic/not-an-executable", mountID: UUID())
        let delivery = Delivery(expected: context, value: value)
        let controller = Controller(loader: { request in await delivery.respond(request) })
        controller.configure(context); controller.setVisible(true)
        let deadline = ProcessInfo.processInfo.systemUptime + 3
        while controller.currentTask != nil && ProcessInfo.processInfo.systemUptime < deadline {
            RunLoop.main.run(until: Date().addingTimeInterval(0.01))
        }
        guard controller.value == value else { controller.deactivate(); throw Failure.prewarmDidNotSettle }
        return Sample(name: name, size: CGSize(width: width, height: 1150), dark: dark,
                      state: .knownNoManifest, project: project, controller: controller)
    }

    /// Existing synchronous app snapshot route. Its scheduling primitive and deadline stay unchanged.
    static func makeSamples() throws -> [Sample] {
        var samples: [Sample] = []
        do {
            for item in cases {
                let prepared = try prepare(item), controller = prepared.controller
                let deadline = ProcessInfo.processInfo.systemUptime + 3
                while controller.currentTask != nil && ProcessInfo.processInfo.systemUptime < deadline {
                    RunLoop.main.run(until: Date().addingTimeInterval(0.01))
                }
                guard settled(prepared) else {
                    controller.deactivate()
                    throw Failure.prewarmDidNotSettle
                }
                samples.append(prepared.sample)
            }
        } catch {
            samples.forEach { $0.retire() }
            throw error
        }
        return samples
    }

    /// Opt-in async controls yield the MainActor; this does not alter the app's synchronous entrypoint.
    static func makeSamplesCooperatively() async throws -> [Sample] {
        var samples: [Sample] = []
        var current: Prepared?
        do {
            for item in cases {
                try Task.checkCancellation()
                let prepared = try prepare(item), controller = prepared.controller
                current = prepared
                let deadline = ProcessInfo.processInfo.systemUptime + 3
                while controller.currentTask != nil && ProcessInfo.processInfo.systemUptime < deadline {
                    try Task.checkCancellation()
                    await Task.yield()
                    try await Task.sleep(nanoseconds: 5_000_000)
                }
                guard settled(prepared) else { throw Failure.prewarmDidNotSettle }
                samples.append(prepared.sample)
                current = nil
            }
            return samples
        } catch {
            let failed = current?.controller
            failed?.deactivate()
            samples.forEach { $0.retire() }
            let controllers = samples.map { $0.controller } + (failed.map { [$0] } ?? [])
            let deadline = ProcessInfo.processInfo.systemUptime + 2
            while controllers.contains(where: { $0.currentTask != nil || $0.inFlightRequest != nil })
                    && ProcessInfo.processInfo.systemUptime < deadline {
                await Task.yield()
                // Cancellation must not prevent the bounded cleanup join from yielding.
                try? await Task.sleep(nanoseconds: 5_000_000)
            }
            guard controllers.allSatisfy({ $0.currentTask == nil && $0.inFlightRequest == nil }) else {
                throw Failure.cooperativeCleanupUnresolved
            }
            throw error
        }
    }

    private static func payload(_ state: State, project: String) throws -> Data {
        guard var root = try JSONSerialization.jsonObject(with: seed) as? [String: Any] else { throw Failure.fixtureShape }
        let none = NSNull()
        root["project"] = ["name": project, "working_dir": "/synthetic/dashboard/no-manifest"]
        root["observed_at"] = "2026-11-03T00:00:00Z"
        root["limits"] = ["Synthetic fixture only; no live process, account, provider or manifest was inspected."]
        if state == .unknown {
            for key in ["tracker", "missions", "news", "needs_you", "usage"] {
                root[key] = ["status": "unavailable", "as_of": none,
                             "reason": "Synthetic unknown source; empty rows are not an all-clear.",
                             "rows": [], "has_more": false] as [String: Any]
            }
            root["account_slots"] = ["status": "unavailable", "reason": "Synthetic account capacity unknown.",
                                       "used": none, "limit": none]
            root["health"] = ["status": "unavailable", "as_of": none,
                              "reason": "Synthetic saved health unknown.", "project": none]
            root["sources"] = ["snapshot": ["status": "missing", "as_of": none,
                                             "reason": "Synthetic source not supplied."]]
        } else {
            guard var tracker = root["tracker"] as? [String: Any],
                  var rows = tracker["rows"] as? [[String: Any]], !rows.isEmpty,
                  var missions = root["missions"] as? [String: Any] else { throw Failure.fixtureShape }
            rows[0]["state"] = "queued"
            rows[0]["current_task"] = none
            rows[0]["recorded_task"] = "Queued synthetic review; not current execution"
            rows[0]["live_verified"] = false
            tracker["rows"] = rows
            let stale = state == .stale
            let sourceStatus = stale ? "stale" : "available"
            let asOf = stale ? "2026-11-01T12:00:00Z" : "2026-11-02T12:00:00Z"
            tracker["status"] = sourceStatus; tracker["as_of"] = asOf
            tracker["reason"] = "Synthetic saved lane observation; no live target or action authority."
            missions["status"] = sourceStatus; missions["as_of"] = asOf
            missions["reason"] = "Synthetic saved roadmap intent; not execution evidence."
            root["tracker"] = tracker; root["missions"] = missions
            root["health"] = ["status": sourceStatus, "as_of": asOf,
                "reason": "Synthetic saved Git facts; declared no-manifest fixture context, not a manifest probe.",
                "project": ["git": ["branch": "fixture/dashboard", "dirty": true, "ahead": 1, "behind": 0,
                    "dirty_file_count": 3, "fetched_at": none, "last_commit_time": "2026-11-01T12:00:00Z",
                    "last_commit_subject": "Synthetic saved change"], "monitor": none,
                    "last_action": "synthetic-stored-observation", "last_action_time": none,
                    "workbench_count": 0]] as [String: Any]
            root["sources"] = ["snapshot": ["status": sourceStatus, "as_of": asOf,
                                             "reason": "Synthetic saved snapshot only."]]
        }
        return try JSONSerialization.data(withJSONObject: root, options: [.sortedKeys])
    }
}
