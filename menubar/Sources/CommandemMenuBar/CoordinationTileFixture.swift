#if DEBUG
import SwiftUI

enum CoordinationTileFixture {
    static let states = WorkbenchLeaseStateVocab.allCases.map(\.rawValue) + ["unknown"]

    private static func slot(_ number: Int, state: String, known: Bool) -> WorkbenchLane {
        WorkbenchLane(agent: "codex-\(number)", branch: "agent/codex-\(number)", dir: "/tmp/coordination-fixture",
                      trunk: "main", dirty: state == "active", ahead: 0, behind: 0, summary: "",
                      owner: known ? .init(agent: "codex", account: "work") : nil,
                      task: known ? "Check release notes" : nil, state: state,
                      age_seconds: known ? 420 : nil)
    }

    static func row(state: String) -> CoordinationTileData {
        CoordinationTileData(project: "Cedar Fixture",
                             slots: [slot(1, state: state, known: state != "unknown")],
                             squadron: detail.map(CoordinationTileData.Squadron.observed) ?? .detailUnavailable)
    }

    static var live: CoordinationTileData {
        CoordinationTileData(project: "Cedar Fixture",
                             slots: [slot(1, state: "ready", known: true),
                                     slot(2, state: "unknown", known: false),
                                     slot(3, state: "landed", known: true)],
                             squadron: detail.map(CoordinationTileData.Squadron.observed) ?? .detailUnavailable)
    }

    private static var detail: SquadronJSON? {
        SquadronStore.decodeDetail(#"""
        {"squadron":{"id":"sq-1234abcd","project":"Cedar Fixture","title":"Release checks","open":true,
          "auto_close_blockers":[{"member":"builder","reason":"workbench head is not on main or a keep branch"}],
          "members":[{"id":"builder","status":"done","last_commit":{"sha":"a12c4ef"},"workspace":{"state":"ready"}},
                     {"id":"reviewer","status":"done","last_commit":{"sha":"568b3ab"},"workspace":{"state":"landed"}}]}}
        """#, project: "Cedar Fixture", id: "sq-1234abcd")
    }

    @MainActor
    static func render(into dir: String) {
        for state in states {
            Snapshot.shot("coordination-\(state)", into: dir, size: CGSize(width: 660, height: 215)) {
                OverviewAppearanceBoundary(appearanceOverride: nil) {
                    CoordinationTileDocument(data: row(state: state)).padding(Space.md)
                }
            }
        }
    }
}
#endif
