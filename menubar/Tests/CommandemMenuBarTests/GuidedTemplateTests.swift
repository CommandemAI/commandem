import XCTest
@testable import CommandemMenuBar

// The guided wizard's blueprint -> scaffold mapping. This exists because the
// mapping silently degraded the flow: every web blueprint resolved to "node"
// or "bare", so "Landing page" scaffolded an EMPTY folder while real starters
// (astro, next) shipped unused in `commandem new`. Nothing failed loudly --
// the wizard just felt thin.
final class GuidedTemplateTests: XCTestCase {
    func testWorkspaceBlueprintsUseExactCreateOnlyTemplates() {
        for (blueprint, template) in [("workspace-documents", "documents"),
                                      ("workspace-simple", "simple"),
                                      ("workspace-blank", "blank")] {
            XCTAssertEqual(GuidedBlueprint.template(for: blueprint), template)
            let plan = GuidedCreationPlan(blueprint: blueprint, name: "writing",
                                          projectDir: "/tmp/writing", brief: "",
                                          designRef: nil)
            XCTAssertTrue(plan.creationOnly)
            XCTAssertEqual(plan.actions, [.create(["new", "/tmp/writing", "--template", template])])
        }
    }

    func testWorkspaceNeverStagesEvenWithOldCodingFieldValues() {
        for blueprint in GuidedBlueprint.workspaceNames {
            let plan = GuidedCreationPlan(blueprint: blueprint, name: "writing",
                                          projectDir: "/tmp/writing", brief: "Build an app",
                                          designRef: "/tmp/mockup.html")
            XCTAssertEqual(plan.actions.count, 1, "\(blueprint) must not health-fix, import a design, render a recipe, or enqueue")
            XCTAssertEqual(plan.actions.first,
                           .create(["new", "/tmp/writing", "--template", GuidedBlueprint.template(for: blueprint)]))
        }
    }

    func testOnlyWorkspaceChoicesMakeBriefOptional() {
        for blueprint in GuidedBlueprint.workspaceNames {
            XCTAssertTrue(GuidedCreationPlan.isDescriptionReady(blueprint: blueprint, brief: ""))
            XCTAssertTrue(GuidedCreationPlan.isDescriptionReady(blueprint: blueprint, brief: " \n "))
        }
        for blueprint in ["site-landing", "app-cli", "workspace-future"] {
            XCTAssertFalse(GuidedCreationPlan.isDescriptionReady(blueprint: blueprint, brief: " \n "))
            XCTAssertTrue(GuidedCreationPlan.isDescriptionReady(blueprint: blueprint, brief: "A useful tool"))
        }
        XCTAssertFalse(GuidedCreationPlan.isDescriptionReady(blueprint: nil, brief: "A useful tool"))
    }

    func testCodingPlanStillSetsUpQualityAndStagesOneRenderedTask() {
        let plan = GuidedCreationPlan(blueprint: "app-cli", name: "tool",
                                      projectDir: "/tmp/tool", brief: "  A useful tool\n", designRef: nil)
        XCTAssertFalse(plan.creationOnly)
        XCTAssertEqual(plan.actions, [
            .create(["new", "/tmp/tool", "--template", "go"]),
            .quality(["health", "tool", "--apply"]),
            .render(["recipe", "run", "app-cli", "tool", "A useful tool"]),
            .enqueue("tool"),
        ])
    }

    func testCodingDesignPlanStillStagesExactlyOneDesignTask() {
        let plan = GuidedCreationPlan(blueprint: "site-landing", name: "site",
                                      projectDir: "/tmp/site", brief: "  A page  ", designRef: "/tmp/mockup.html")
        XCTAssertEqual(plan.actions, [
            .create(["new", "/tmp/site", "--template", "astro"]),
            .quality(["health", "site", "--apply"]),
            .design(["design", "site", "/tmp/mockup.html", "--goal",
                     "A page\n\nFollow the site-landing starter blueprint conventions: run `commandem recipe show site-landing` for the full quality bar.\n\nDuring planning, propose concrete Missions and tasks with acceptance criteria and a commandem.toml roadmap diff; do not edit project files.\nAfter explicit approval, persist the reviewed roadmap before feature implementation.\nDo not automatically start or approve agent work."]),
        ])
    }

    func testAvailableWorkspaceChoicesSortBeforeSitesAndApps() {
        let recipes = ["app-cli", "workspace-blank", "site-landing", "workspace-documents",
                       "review", "workspace-simple", "workspace-unsupported"].map {
            GuidedBlueprint(name: $0, description: "Starter: something useful")
        }
        let offered = GuidedBlueprint.offered(from: recipes, supportedTemplates: ["documents", "simple", "blank"])
        XCTAssertEqual(offered.map(\.name), ["workspace-documents", "workspace-simple", "workspace-blank",
                                              "site-landing", "app-cli"])
        XCTAssertEqual(offered.map(\.category), [.workspace, .workspace, .workspace, .site, .app])
        XCTAssertEqual(GuidedBlueprint.prettyTitle(for: "workspace-documents"), "Documents")
        XCTAssertEqual(GuidedBlueprint.prettyTitle(for: "workspace-simple"), "Simple workspace")
        XCTAssertEqual(GuidedBlueprint.prettyTitle(for: "workspace-blank"), "Blank")
    }

    func testOlderOrEmptyCLIListsNeverInventWorkspaceSupport() {
        XCTAssertEqual(GuidedBlueprint.offered(from: []), [])
        let oldRecipes = [GuidedBlueprint(name: "site-blog", description: "A blog"),
                          GuidedBlueprint(name: "app-api", description: "An API")]
        XCTAssertEqual(GuidedBlueprint.offered(from: oldRecipes), oldRecipes)
        let partial = [GuidedBlueprint(name: "workspace-blank", description: "Empty")]
        XCTAssertEqual(GuidedBlueprint.offered(from: partial), [])
        XCTAssertEqual(GuidedBlueprint.offered(from: partial, supportedTemplates: ["blank"]), partial)
    }

    func testWorkspaceCapabilitiesComeOnlyFromSuccessfulExactBuiltinRows() {
        let output = """
        Built-in templates (scaffold a minimal project):
          bare             empty repo
          documents        documents workspace
          simple           simple workspace
          blank            empty workspace

        GitHub starters (clone an open-source template):
          astro            static website
        """
        XCTAssertEqual(GuidedBlueprint.workspaceTemplates(in: output, succeeded: true), ["documents", "simple", "blank"])
        XCTAssertEqual(GuidedBlueprint.workspaceTemplates(in: output, succeeded: false), [])
        let oldOutput = """
        Built-in templates (scaffold a minimal project):
          bare             for documents and simple projects
          documents-next   similar alias, not exact builtin
          simple-docs      another alias

        GitHub starters (clone an open-source template):
          blank            external alias must not prove builtin support
        """
        XCTAssertEqual(GuidedBlueprint.workspaceTemplates(in: oldOutput, succeeded: true), [])
        XCTAssertEqual(GuidedBlueprint.workspaceTemplates(in: "documents simple blank", succeeded: true), [])
    }

    func testCreatedWorkspaceNavigationRefusesSimilarNamesAndWrongDirectories() {
        XCTAssertFalse(GuidedCreationPlan.matchesCreatedProject(name: "my-notes", directory: "/tmp/notes",
                                                                expectedName: "notes", expectedDirectory: "/tmp/notes"))
        XCTAssertFalse(GuidedCreationPlan.matchesCreatedProject(name: "notes", directory: "/tmp/other-notes",
                                                                expectedName: "notes", expectedDirectory: "/tmp/notes"))
        XCTAssertTrue(GuidedCreationPlan.matchesCreatedProject(name: "notes", directory: "/tmp/work/../notes/",
                                                               expectedName: "notes", expectedDirectory: "/tmp/notes"))
    }

    func testWorkspaceFailureKeepsCreatedPathAndQuotedRecoveryCommand() {
        let output = """
        Initialized empty Git repository in /tmp/writing space/project-notes/.git/
        Could not register the workspace.
        Created files are kept at /tmp/writing space/project-notes.
        To recover: commandem add '/tmp/writing space/project-notes'
        """
        XCTAssertEqual(GuidedCreationPlan.failureNote(output: output, exitCode: 1, preserveRecovery: true), output)
        XCTAssertEqual(GuidedCreationPlan.failureNote(output: output, exitCode: 1, preserveRecovery: false),
                       "Initialized empty Git repository in /tmp/writing space/project-notes/.git/")
        XCTAssertEqual(GuidedCreationPlan.failureNote(output: "", exitCode: 2, preserveRecovery: true), "exited 2")
        XCTAssertEqual(GuidedCreationPlan.failureNote(output: String(repeating: "x", count: 8000),
                                                      exitCode: 1, preserveRecovery: true).count, 3000)
    }

    func testNoBlueprintScaffoldsAnEmptyFolder() {
        let blueprints = ["site-landing", "site-portfolio", "site-blog",
                          "site-docs", "site-dashboard", "site-store",
                          "app-api", "app-cli",
                          "app-macos", "app-mobile", "app-python",
                          "app-rust", "app-desktop", "app-data"]
        for b in blueprints {
            let t = GuidedBlueprint.template(for: b)
            XCTAssertNotEqual(t, "bare", "\(b) scaffolds an empty folder")
            XCTAssertFalse(t.isEmpty, "\(b) has no template")
        }
    }

    // Static-web blueprints get Astro (static-first + a11y + Lighthouse);
    // dashboard/store are honestly framework apps.
    func testWebBlueprintsMatchTheirQualityBar() {
        XCTAssertTrue(GuidedBlueprint.template(for: "site-landing").hasPrefix("astro"))
        XCTAssertTrue(GuidedBlueprint.template(for: "site-blog").hasPrefix("astro"))
        XCTAssertTrue(GuidedBlueprint.template(for: "site-portfolio").hasPrefix("astro"))
        XCTAssertEqual(GuidedBlueprint.template(for: "site-dashboard"), "next")
        XCTAssertEqual(GuidedBlueprint.template(for: "site-store"), "next")
    }

    // Native app blueprints scaffold Swift, not an empty folder.
    func testNativeAppBlueprintsScaffoldSwift() {
        XCTAssertEqual(GuidedBlueprint.template(for: "app-macos"), "swift")
        XCTAssertEqual(GuidedBlueprint.template(for: "app-mobile"), "swift")
    }

    // Breadth: each new family scaffolds its own real toolchain.
    func testBreadthBlueprintsMapToTheirToolchain() {
        XCTAssertEqual(GuidedBlueprint.template(for: "app-python"), "python")
        XCTAssertEqual(GuidedBlueprint.template(for: "app-data"), "python")
        XCTAssertEqual(GuidedBlueprint.template(for: "app-rust"), "rust")
        XCTAssertEqual(GuidedBlueprint.template(for: "app-desktop"), "node")
    }

    func testServiceBlueprintsStayGo() {
        XCTAssertEqual(GuidedBlueprint.template(for: "app-api"), "go")
        XCTAssertEqual(GuidedBlueprint.template(for: "app-cli"), "go")
    }

    func testUnknownBlueprintFallsBackToARealScaffold() {
        XCTAssertNotEqual(GuidedBlueprint.template(for: "site-future"), "bare")
        XCTAssertEqual(GuidedBlueprint.template(for: "app-future"), "go")
    }
}

// PDFs are binary, but they are the one binary format the app can display.
// The Files pane has rendered them since dd32eed while the sidebar browser
// dead-ended at "Binary file (not editable)" -- the same file, two viewers,
// one feature. This pins the classifier both viewers now share.
final class PDFDetectionTests: XCTestCase {
    func testPDFsAreDetectedCaseInsensitively() {
        XCTAssertTrue(fileIsPDF("report.pdf"))
        XCTAssertTrue(fileIsPDF("REPORT.PDF"))
        XCTAssertTrue(fileIsPDF("a/b/paper.Pdf"))
    }

    func testNonPDFsAreNot() {
        for n in ["notes.md", "main.swift", "archive.pdf.zip", "pdf", "x.pdfx"] {
            XCTAssertFalse(fileIsPDF(n), "\(n) misdetected as a PDF")
        }
    }

    // A PDF must not be classed as an image; they take different viewers.
    func testPDFIsNotAnImage() {
        XCTAssertFalse(fileIsImage("report.pdf"))
    }
}
