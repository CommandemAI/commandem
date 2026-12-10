import Foundation

/// How a done task is known, by grade order from CLAUDE.md "Current direction":
/// a passing check outranks the owner's acceptance, which outranks a judge.
/// Pure and synchronous: the render path never reads a file or runs a command.
enum TaskDoneGrade: Equatable {
    case check, owner, judge, unrecorded

    var label: String {
        switch self {
        case .check: return "Check passed"
        case .owner: return "Owner accepted"
        case .judge: return "Judge"
        case .unrecorded: return "Done, how not recorded"
        }
    }
}

struct TaskDoneEvidence: Equatable {
    var grade: TaskDoneGrade
    /// A receipt (run) id or a short commit, when one is recorded.
    var ref: String?

    /// Strongest recorded grade wins; nothing recorded is "unrecorded".
    static func pick(checkPassed: Bool, ownerAccepted: Bool, judged: Bool) -> TaskDoneGrade {
        if checkPassed { return .check }
        if ownerAccepted { return .owner }
        if judged { return .judge }
        return .unrecorded
    }

    /// Reads only fields the CLI already emits per task (`closed_by`, `note`),
    /// plus the optional `grade` token a future CLI may add. Nothing is invented:
    /// a task with none of them reads "Done, how not recorded". Returns nil for a
    /// task that is not done.
    static func evidence(for task: RoadmapTask, missionCheckPassed: Bool = false) -> TaskDoneEvidence? {
        guard task.effectiveState == "done" else { return nil }
        let grade = pick(checkPassed: missionCheckPassed || task.grade == "check",
                         ownerAccepted: task.closed_by == "answer" || task.grade == "owner",
                         judged: task.grade == "judge")
        return TaskDoneEvidence(grade: grade, ref: reference(inNote: task.note))
    }

    /// First receipt id (`r-...`/`run-...` token containing a digit) or commit
    /// (7 to 40 lowercase hex characters with a digit and a letter) in a note,
    /// shortened to 12 characters for display.
    static func reference(inNote note: String?) -> String? {
        guard let note, !note.isEmpty else { return nil }
        let separators = CharacterSet(charactersIn: " \t\n,;()[]`\"'")
        for raw in note.components(separatedBy: separators) {
            let word = raw.trimmingCharacters(in: CharacterSet(charactersIn: ".:"))
            if word.hasPrefix("r-") || word.hasPrefix("run-") {
                if word.count >= 6, word.count <= 48, word.contains(where: \.isNumber),
                   DebriefDoc.isValidRunID(word) { return word }
                continue
            }
            if (7...40).contains(word.count),
               word.allSatisfy({ $0.isASCII && ($0.isNumber || ("a"..."f").contains($0)) }),
               word.contains(where: \.isNumber), word.contains(where: \.isLetter) {
                return String(word.prefix(12))
            }
        }
        return nil
    }
}
