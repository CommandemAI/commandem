import Foundation

// Dev-only data loader for the Overview prototype's snapshot case. It reads
// read-only `--json` captures from a directory named by COMMANDEM_OVERVIEWVIZ_DATA
// (kept OUTSIDE the repo: they hold private commit text) and never shells the
// CLI. Synthetic states (failed source, empty project, busy-and-failing) are
// built here from the same shapes and are labelled synthetic in their file names.
// Nothing here is reachable from the live app.

enum ProjectOverviewSnapshotData {
    static var dataDir: String? {
        ProcessInfo.processInfo.commandemEnv("OVERVIEWVIZ_DATA").flatMap { $0.isEmpty ? nil : $0 }
    }

    // MARK: Real captures

    static func load(project: String, dir: String, now: Date) -> ProjectOverviewInputs {
        let base = URL(fileURLWithPath: dir)
        func data(_ rel: String) -> Data? { try? Data(contentsOf: base.appendingPathComponent(rel)) }

        let dashboard: OverviewSource<ProjectDashboardSnapshot> = {
            guard let d = data("\(project)/dashboard.json") else { return .unavailable("dashboard capture is missing") }
            do { return .ok(try ProjectDashboardSnapshot.decode(d, expectedProject: project)) }
            catch { return .unavailable("dashboard could not be decoded") }
        }()

        struct ReceiptFile: Decodable { let receipts: [OverviewReceipt] }
        let receipts: OverviewSource<[OverviewReceipt]> = {
            guard let d = data("receipts30d.json"),
                  let f = try? JSONDecoder().decode(ReceiptFile.self, from: d)
            else { return .unavailable("run receipts could not be read") }
            return .ok(f.receipts.filter { $0.project == project })
        }()

        struct RoadmapFile: Decodable {
            struct M: Decodable { let status: String }
            let missions: [M]
        }
        let missionCounts: OverviewSource<OverviewMissionCounts> = {
            guard let d = data("\(project)/roadmap.json"),
                  let f = try? JSONDecoder().decode(RoadmapFile.self, from: d)
            else { return .unavailable("the roadmap could not be read") }
            func n(_ s: String) -> Int { f.missions.filter { $0.status == s }.count }
            return .ok(OverviewMissionCounts(done: n("done"), now: n("now"), next: n("next"), later: n("later")))
        }()

        struct TokensFile: Decodable {
            struct Total: Decodable { let est_cost_usd: Double }
            let total: Total
        }
        let cost: OverviewSource<Double> = {
            guard let d = data("\(project)/tokens30d.json"),
                  let f = try? JSONDecoder().decode(TokensFile.self, from: d)
            else { return .unavailable("usage could not be read") }
            return .ok(f.total.est_cost_usd)
        }()

        let commits: OverviewSource<[Date]> = {
            guard let d = data("\(project)/gitlog30d.txt"), let text = String(data: d, encoding: .utf8)
            else { return .unavailable("git history could not be read") }
            let dates = text.split(separator: "\n").compactMap { line -> Date? in
                let parts = line.split(separator: "|")
                return parts.count == 2 ? OverviewDates.parse(String(parts[1])) : nil
            }
            return .ok(dates)
        }()

        // These projects register no check command, so no check results are saved.
        // Empty is "none saved", which the tile words as such, never "0 passing".
        return ProjectOverviewInputs(project: project, dashboard: dashboard, receipts: receipts,
                                     missionCounts: missionCounts, estCost30d: cost,
                                     commitDates: commits, checks: .ok([]))
    }

    // MARK: Synthetic states

    /// Some sources failed and some did not. Rows from healthy sources stay; each
    /// failed source collapses to a header with its reason.
    static func failedSources(from base: ProjectOverviewInputs) -> ProjectOverviewInputs {
        var i = base
        i.project = base.project
        if let snap = base.dashboard.value, let mutated = mutate(snap, { root in
            for (key, status, reason) in [
                ("tracker", "unavailable", "The lane ledger could not be read."),
                ("news", "invalid", "Saved activity is unreadable."),
            ] {
                if var s = root[key] as? [String: Any] {
                    s["status"] = status; s["reason"] = reason; s["rows"] = []
                    root[key] = s
                }
            }
        }) { i.dashboard = .ok(mutated) }
        i.receipts = .unavailable("queue --receipts exited with an error")
        i.estCost30d = .unavailable("usage could not be read")
        i.checks = .unavailable("check results were not saved")
        return i
    }

    /// A project with nothing recorded anywhere: every source answered, all empty.
    static func emptyProject(now: Date) -> ProjectOverviewInputs {
        let json = """
        {"schema_version":1,"project":{"name":"Quiet-fixture","working_dir":"/tmp/quiet-fixture"},
         "observed_at":"\(ISO8601DateFormatter().string(from: now.addingTimeInterval(-90)))",
         "tracker":{"status":"available","reason":"Stored.","rows":[],"has_more":false},
         "account_slots":{"status":"unavailable","reason":"Not delivered.","used":null,"limit":null},
         "missions":{"status":"available","reason":"Saved.","rows":[],"has_more":false},
         "news":{"status":"available","reason":"Bounded.","rows":[],"has_more":false},
         "needs_you":{"status":"available","reason":"Nothing waiting.","rows":[],"has_more":false},
         "health":{"status":"available","reason":"Saved.","project":{"git":{"branch":"main","dirty":false,"ahead":0,"behind":0,"fetched_at":"\(ISO8601DateFormatter().string(from: now.addingTimeInterval(-600)))","dirty_file_count":0},"monitor":null,"last_action":"","last_action_time":null,"workbench_count":0}},
         "usage":{"status":"unavailable","reason":"None.","rows":[],"has_more":false},
         "limits":[],"sources":{}}
        """
        let snap = try! ProjectDashboardSnapshot.decode(Data(json.utf8), expectedProject: "Quiet-fixture")
        return ProjectOverviewInputs(
            project: "Quiet-fixture", dashboard: .ok(snap), receipts: .ok([]),
            missionCounts: .ok(OverviewMissionCounts(done: 0, now: 0, next: 0, later: 0)),
            estCost30d: .ok(0), commitDates: .ok([]), checks: .ok([]))
    }

    /// The real Commandem capture with the populated shapes the real captures
    /// lack: needs-you rows, failing checks, a working lane and many identical
    /// idle lanes. Needs-you row keys (title, detail) are an assumption, since
    /// the dashboard has not yet published a row shape.
    static func busyFailing(from base: ProjectOverviewInputs) -> ProjectOverviewInputs {
        var i = base
        if let snap = base.dashboard.value, let mutated = mutate(snap, { root in
            if var s = root["needs_you"] as? [String: Any] {
                s["rows"] = [
                    ["title": "Approve the plan for Mission 850 stage 2", "detail": "Plan waiting 3h"],
                    ["title": "Review failed run on Commandem", "detail": "Blocked: sandbox denied loopback listeners"],
                ]
                root["needs_you"] = s
            }
            if var t = root["tracker"] as? [String: Any], var rows = t["rows"] as? [[String: Any]] {
                let lane = rows.first { ($0["kind"] as? String) == "lane" } ?? [:]
                var extra: [[String: Any]] = []
                for n in 0..<6 {
                    var l = lane; l["id"] = "lane@synthetic-\(n)"; l["state"] = "idle"; extra.append(l)
                }
                var working = lane
                working["id"] = "codex@synthetic-working"; working["agent"] = "codex"; working["state"] = "working"
                working["current_task"] = "Rebase the Overview prototype onto main and re-run focused tests"
                working["live_verified"] = true
                var waiting = lane
                waiting["id"] = "lane@synthetic-waiting"; waiting["state"] = "waiting"
                waiting["current_task"] = "Waiting on a tool approval"
                rows = [working, waiting] + extra + rows
                t["rows"] = rows
                root["tracker"] = t
            }
        }) { i.dashboard = .ok(mutated) }
        i.checks = .ok([OverviewCheck(name: "go_test", ok: false), OverviewCheck(name: "go_vet", ok: true),
                        OverviewCheck(name: "lint", ok: nil)])
        return i
    }

    /// Re-encode the dashboard JSON, let `edit` change it, and decode again, so the
    /// synthetic states go through the same decoder as the real capture.
    private static func mutate(_ snap: ProjectDashboardSnapshot, _ edit: (inout [String: Any]) -> Void) -> ProjectDashboardSnapshot? {
        guard let dir = dataDir,
              let d = try? Data(contentsOf: URL(fileURLWithPath: dir).appendingPathComponent("\(snap.project.name)/dashboard.json")),
              var root = (try? JSONSerialization.jsonObject(with: d)) as? [String: Any] else { return nil }
        edit(&root)
        guard let out = try? JSONSerialization.data(withJSONObject: root) else { return nil }
        return try? ProjectDashboardSnapshot.decode(out, expectedProject: snap.project.name)
    }
}
