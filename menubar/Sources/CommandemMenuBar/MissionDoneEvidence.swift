import AppKit
import Foundation

/// App-only disclosure. Evidence reads happen on demand, never during rendering.
enum MissionDoneEvidence {
    enum Verdict: Equatable {
        case passed, noGate, failed, unverified, unknown
        var needsPrompt: Bool { self != .passed }
        var reason: String {
            switch self {
            case .passed: return "The latest run passed its outcome gate."
            case .noGate: return "No gate checked this Mission."
            case .failed: return "The last check failed."
            case .unverified: return "The latest run is unverified."
            case .unknown: return "The evidence could not be read."
            }
        }
    }

    static func verdict(_ data: DebriefData?, missionRef: String) -> Verdict {
        guard !missionRef.isEmpty, let data, data.mission_ref == missionRef,
              data.schema_version == nil || data.schema_version == 1,
              data.evidence?.state != "unknown" else { return .unknown }
        // Reuse Debrief's classification: only a passed outcome gate is green.
        let reading = DebriefDoc.gateReading(data.gate)
        if reading.tone == .good { return .passed }
        switch data.gate?.state {
        case "none": return .noGate
        case "failed": return .failed
        case "passed", "vacuous": return .unverified
        default: return .unknown
        }
    }

    struct Run: Decodable {
        var run_id: String?
        var mission_ref: String?
        var enqueued_at: String?
        var started_at: String?
        var ended_at: String?
        var finished_at: String?
    }
    private struct Store: Decodable { var schema_version: Int?; var runs: [Run]? }

    /// Strict reads: one corrupt index makes the evidence unknown, never passed.
    /// The full run archive also includes killed/pruned runs with no receipt.
    static func newestRun(in directory: URL, missionRef: String) throws -> String? {
        let decoder = JSONDecoder()
        func read(_ name: String) throws -> Data? {
            do { return try Data(contentsOf: directory.appendingPathComponent(name)) }
            catch let error as CocoaError where error.code == .fileReadNoSuchFile { return nil }
        }
        var runs: [Run] = []
        if let data = try read("agents.json") {
            let store = try decoder.decode(Store.self, from: data)
            guard (store.schema_version ?? 2) <= 2 else { throw CocoaError(.fileReadCorruptFile) }
            runs += store.runs ?? []
        }
        for name in ["runs_archive.jsonl", "receipts.jsonl"] {
            if let data = try read(name) {
                for line in data.split(separator: 10) where !line.isEmpty {
                    runs.append(try decoder.decode(Run.self, from: Data(line)))
                }
            }
        }
        // Older receipts roll into receipts.jsonl.archive-<stamp>-<n> segments.
        // They are read-only history: a segment that cannot be read or decoded
        // is skipped (read as empty, never rewritten); the live files stay strict.
        let names = (try? FileManager.default.contentsOfDirectory(atPath: directory.path)) ?? []
        for name in names.filter({ $0.hasPrefix("receipts.jsonl.archive-") }).sorted(by: >).prefix(8) {
            guard let attrs = try? FileManager.default.attributesOfItem(atPath: directory.appendingPathComponent(name).path),
                  (attrs[.size] as? Int ?? Int.max) <= 8 << 20,
                  let data = try? read(name) else { continue }
            var segment: [Run] = []
            var ok = true
            for line in data.split(separator: 10) where !line.isEmpty {
                guard let run = try? decoder.decode(Run.self, from: Data(line)) else { ok = false; break }
                segment.append(run)
            }
            if ok { runs += segment }
        }
        return try newestRun(runs, missionRef: missionRef)
    }

    static func newestRun(_ runs: [Run], missionRef: String) throws -> String? {
        let formatter = ISO8601DateFormatter()
        func date(_ raw: String?) -> Date? {
            guard let raw, !raw.hasPrefix("0001-") else { return nil }
            formatter.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
            if let d = formatter.date(from: raw) { return d }
            formatter.formatOptions = [.withInternetDateTime]
            return formatter.date(from: raw)
        }
        var indexed: [String: Date] = [:]
        var fullRunIDs = Set<String>()
        // Store/archive precede summaries; preserve their precise enqueue time.
        for run in runs where run.mission_ref == missionRef {
            guard let id = run.run_id, DebriefDoc.isValidRunID(id) else { throw CocoaError(.fileReadCorruptFile) }
            if indexed[id] != nil { continue }
            let start = date(run.enqueued_at) ?? date(run.started_at)
            guard let stamp = start ?? date(run.finished_at) ?? date(run.ended_at) else { throw CocoaError(.fileReadCorruptFile) }
            indexed[id] = stamp
            if start != nil { fullRunIDs.insert(id) }
        }
        // A receipt has no start time: a long older run can finish after a
        // newer run started. Mixing those clocks cannot establish run order.
        if let latestFull = indexed.filter({ fullRunIDs.contains($0.key) }).max(by: { $0.value < $1.value }) {
            if indexed.contains(where: { !fullRunIDs.contains($0.key) && $0.value >= latestFull.value }) {
                throw CocoaError(.fileReadCorruptFile)
            }
        } else if indexed.count > 1 {
            throw CocoaError(.fileReadCorruptFile)
        }
        let sorted = indexed.sorted { $0.value > $1.value }
        if sorted.count > 1, sorted[0].value == sorted[1].value { throw CocoaError(.fileReadCorruptFile) }
        return sorted.first?.key
    }

    static func read(commandemPath: String?, project: String, missionID: String?) async -> Verdict {
        guard let missionID, !missionID.isEmpty else { return .unknown }
        let ref = "\(project)@\(missionID)"
        let directory = CommandemSupportDir.resolved
        let lookup = await Task.detached(priority: .utility) { () -> Result<String?, Error> in
            Result { try newestRun(in: directory, missionRef: ref) }
        }.value
        guard case .success(let id) = lookup else { return .unknown }
        guard let id else {
            let r = await CommandemExec.capture(commandemPath: commandemPath,
                MissionLaunchArgs.preview(project: project, mission: missionID, inputs: MissionLaunchInputs()), timeout: 10)
            guard r.ok, let p = MissionLaunchPreview.decode(r.output), p.missionRef == ref else { return .unknown }
            switch p.doneMeans.state {
            case .noGate: return .noGate
            case .gate: return .unverified
            case .unknown: return .unknown
            }
        }
        let r = await CommandemExec.capture(commandemPath: commandemPath, ["debrief", id, "--json"], timeout: 10)
        guard r.ok else { return .unknown }
        return await Task.detached(priority: .utility) {
            let d = DebriefDoc.decode(Data(r.output.utf8))
            guard d?.run_id == id else { return Verdict.unknown }
            return verdict(d, missionRef: ref)
        }.value
    }

    /// Pin the eventual positional write to the same durable Mission checked.
    static func guarded(_ args: [String], missionID: String?) -> [String] {
        guard let missionID, let status = args.firstIndex(of: "--status"),
              args.indices.contains(status + 1), args[status + 1] == "done" else { return args }
        return args + ["--expect-id", missionID]
    }

    @MainActor
    static func allow(commandemPath: String?, project: String, missionID: String?) async -> Bool {
        await allow(readEvidence: {
            await read(commandemPath: commandemPath, project: project, missionID: missionID)
        }, confirm: { evidence in
            let alert = makeAlert(evidence)
            if let window = NSApp.keyWindow {
                return await withCheckedContinuation { continuation in
                    alert.beginSheetModal(for: window) { response in
                        continuation.resume(returning: response == .alertFirstButtonReturn)
                    }
                }
            }
            return alert.runModal() == .alertFirstButtonReturn
        })
    }

    @MainActor
    static func allow(readEvidence: () async -> Verdict, confirm: (Verdict) async -> Bool) async -> Bool {
        let evidence = await readEvidence()
        return evidence.needsPrompt ? await confirm(evidence) : true
    }

    @MainActor
    static func makeAlert(_ evidence: Verdict) -> NSAlert {
        let alert = NSAlert()
        alert.messageText = "No passed check is recorded for this Mission."
        alert.informativeText = evidence.reason
        alert.addButton(withTitle: "Mark done anyway")
        alert.addButton(withTitle: "Cancel")
        return alert
    }
}
