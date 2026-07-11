import Foundation

// CommandemStreamTestShim exposes attentionReason resolution for tests.
// The production CommandemStream.attentionReason reads model.projects;
// tests need to pass a synthetic snapshot directly. Both now delegate
// to attentionReasonFromSnapshot (CommandemStream.swift), eliminating
// the duplicated decision tree that previously lived here.
enum CommandemStreamTestShim {
    static func attentionReason(projects: [CommandemProject],
                                project: String) -> String {
        attentionReasonFromSnapshot(projects: projects, project: project)
    }
}
