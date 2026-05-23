import Foundation

// PolarisStreamTestShim exposes attentionReason resolution for tests.
// The production PolarisStream.attentionReason reads model.projects;
// tests need to pass a synthetic snapshot directly. Both now delegate
// to attentionReasonFromSnapshot (PolarisStream.swift), eliminating
// the duplicated decision tree that previously lived here.
enum PolarisStreamTestShim {
    static func attentionReason(projects: [PolarisProject],
                                project: String) -> String {
        attentionReasonFromSnapshot(projects: projects, project: project)
    }
}
