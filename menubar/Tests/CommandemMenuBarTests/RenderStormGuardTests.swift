import XCTest

// Render-storm regression guards.
//
// Three real main-thread storms (~100% CPU freezes) shipped in this app, all
// from two source patterns that LOOK reasonable and were each written more
// than once. Comments at the fixed sites don't stop a future author (human or
// AI, in a session with no memory of the pain) from writing the pattern in a
// NEW file -- so the ban is enforced here, the same way the CLI's verb index
// is enforced by TestEveryVerbDocumented. If one of these fails, read the
// incident notes in ChatComposerViews.swift (slash menu) / ProjectTabBar.swift
// (tab overflow menu) / ComposerField.sizeThatFits before "fixing" the test.
//
//   Storm class 1 (two incidents): `.menuStyle(.button)` -- with any
//   ButtonStyle applied, SwiftUI rebuilds the Menu's ENTIRE item list every
//   layout pass, re-resolving every SF-Symbol's localized accessibility
//   description. Use `.menuStyle(.borderlessButton)`.
//
//   Storm class 2 (one incident + one near-miss): a floor-only or banded flex
//   frame (`.frame(minHeight:)` without a greedy max) on a view whose fitting
//   size depends on its current bounds (CodeEditSourceEditor's NSScrollView).
//   The flex band consults the child's ideal, the answer moves the width, the
//   width moves the answer: layout never converges. Use a fixed height or
//   `maxHeight: .infinity` (greedy takes the definite proposal and never
//   consults the child).
final class RenderStormGuardTests: XCTestCase {

    private func sourceFiles() throws -> [(name: String, lines: [String])] {
        let dir = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent()  // CommandemMenuBarTests
            .deletingLastPathComponent()  // Tests
            .deletingLastPathComponent()  // menubar
            .appendingPathComponent("Sources/CommandemMenuBar")
        let files = try FileManager.default.contentsOfDirectory(
            at: dir, includingPropertiesForKeys: nil)
            .filter { $0.pathExtension == "swift" }
        XCTAssertGreaterThan(files.count, 50, "source scan found too few files -- path broken?")
        return try files.map {
            ($0.lastPathComponent,
             try String(contentsOf: $0, encoding: .utf8)
                .components(separatedBy: "\n"))
        }
    }

    /// A code line: comment-only lines don't count (the incident notes at the
    /// fixed sites deliberately name the banned pattern).
    private func isCode(_ line: String) -> Bool {
        !line.trimmingCharacters(in: .whitespaces).hasPrefix("//")
    }

    func testNoButtonStyledMenus() throws {
        var offenders: [String] = []
        for (name, lines) in try sourceFiles() {
            for (i, line) in lines.enumerated()
            where isCode(line) && line.contains(".menuStyle(.button)") {
                offenders.append("\(name):\(i + 1)")
            }
        }
        XCTAssertTrue(offenders.isEmpty, """
            .menuStyle(.button) is banned: with a ButtonStyle it rebuilds the \
            Menu's item list every layout pass (two ~100%-CPU freezes shipped \
            from exactly this). Use .menuStyle(.borderlessButton). Offenders: \
            \(offenders.joined(separator: ", "))
            """)
    }

    // Storm class 3 (one incident): `.firstTextBaseline` over a
    // `.fixedSize(horizontal: false)` WRAPPING Text in a width-flexible
    // container is a StackLayout resize loop -- resolving the baseline lays the
    // text out at a proposed width, whose height shifts the width, which
    // re-proposes. It pinned the main thread at ~100% (readers idle: a true
    // loop) and rendered in every markdown bullet list, so a chat full of lists
    // tripped it. Ban it in the transcript renderers, where content wraps and
    // width is flexible; use `.top` (no baseline metrics). Fixed-width label/
    // value rows elsewhere may still use it -- hence the scoped file list.
    func testNoBaselineAlignmentInTranscriptRenderers() throws {
        let hazardFiles: Set<String> = ["MarkdownText.swift", "ChatTranscriptViews.swift"]
        var offenders: [String] = []
        for (name, lines) in try sourceFiles() where hazardFiles.contains(name) {
            for (i, line) in lines.enumerated()
            where isCode(line) && line.contains(".firstTextBaseline") {
                offenders.append("\(name):\(i + 1)")
            }
        }
        XCTAssertTrue(offenders.isEmpty, """
            .firstTextBaseline over wrapping Text in a transcript renderer is a             StackLayout resize loop (a ~100%-CPU freeze shipped from it). Use             .top. Offenders: \(offenders.joined(separator: ", "))
            """)
    }

    // Storm class 4 (the freeze family's ROOT amplifier, fixed by the
    // @Observable migration): the pane/transcript bodies reading token-rate
    // properties. Under @Observable a body read IS a subscription, so one
    // `chat.streaming` read in ChatPaneView re-creates the whole-transcript-
    // per-token freeze. Hot reads belong ONLY in the leaves (StreamingTail.swift:
    // StreamingTail / StreamScrollDriver / ReplyingIndicatorBar /
    // TranscriptEmptyOverlay).
    // Storm class 6: the pane body reading `chat.pendingConfirm`. That is the
    // fastest-changing thing the pane displays -- every gated tool call sets
    // and clears it -- so the pane re-rendered the transcript, the composer,
    // and ~10 AppKit-backed Pickers/Menus on each one. It lives in
    // ChatGateLeaf now; keep it there.
    func testApprovalGateStaysInItsLeaf() throws {
        var offenders: [String] = []
        for (name, lines) in try sourceFiles()
        where name == "CommandemChatPane.swift" {
            for (i, line) in lines.enumerated()
            where isCode(line) && line.contains("chat.pendingConfirm") {
                offenders.append("\(name):\(i + 1)")
            }
        }
        XCTAssertTrue(offenders.isEmpty, """
            The approval gate was read back into the pane body. Under \
            @Observable that subscribes the WHOLE pane to the most volatile \
            property it shows, so every tool approval re-renders the \
            transcript + composer. Use ChatGateLeaf. Offenders: \
            \(offenders.joined(separator: ", "))
            """)
    }

    // Storm class 7: O(n) derivations recomputed in the transcript BODY. Four
    // full passes over up to 500 messages (one allocating a dictionary) ran on
    // every render to produce values that only change when `messages` does.
    // They are maintained on mutation in syncMessageDerived instead.
    func testTranscriptDoesNotRecomputeDerivationsPerRender() throws {
        let banned = ["Self.userIndexByID(chat.messages)",
                      "chat.messages.contains(where:"]
        var offenders: [String] = []
        for (name, lines) in try sourceFiles()
        where name == "ChatTranscriptViews.swift" {
            for (i, line) in lines.enumerated()
            where isCode(line) && banned.contains(where: { line.contains($0) }) {
                offenders.append("\(name):\(i + 1)")
            }
        }
        XCTAssertTrue(offenders.isEmpty, """
            An O(n) pass over `messages` is back in the transcript body; it \
            runs per FRAME to produce a per-CHANGE answer. Use the cached \
            chat.userIndexByID. Offenders: \
            \(offenders.joined(separator: ", "))
            """)
    }

    // Storm class 8: a Picker inside an eagerly-built Menu. Every Picker is an
    // AppKitPopUpAdaptor whose updateNSView does uncached CFBundle
    // localized/AX-label lookups, and a Menu builds its content EAGERLY -- so
    // the pop-ups are re-synced on every evaluation, wedged layout passes
    // included (121 samples deep in a freeze capture, 2026-08-07). The
    // .equatable() boundary does NOT save it: fresh capturing closures defeat
    // SwiftUI's skip, so == is not reliably consulted. Buttons with a
    // checkmark render as plain menu items with no AppKit pop-up behind them.
    func testComposerMenuUsesButtonsNotPickers() throws {
        var offenders: [String] = []
        for (name, lines) in try sourceFiles()
        where name == "ChatComposerClusters.swift" {
            for (i, line) in lines.enumerated()
            where isCode(line) && line.contains("Picker(") {
                offenders.append("\(name):\(i + 1)")
            }
        }
        XCTAssertTrue(offenders.isEmpty, """
            A Picker is back inside an eagerly-built Menu. Each one is an \
            AppKit pop-up re-synced on every menu evaluation. Use a Button \
            row with a checkmark (see menuItemLabel). Offenders: \
            \(offenders.joined(separator: ", "))
            """)
    }

    // Storm class 9: SF Symbols inside an eagerly-built Menu. Every
    // systemImage label makes SwiftUI resolve an ACCESSIBILITY DESCRIPTION for
    // the symbol (SystemSymbolTextStorage -> AXSwiftUIDescriptionForSymbolName
    // -> uncached _CFBundleCopyLocalizedString), and a Menu builds content
    // eagerly, so it runs per item per evaluation. Measured at 99% CPU, 301
    // samples in accessibilityEffectiveText (2026-08-07) -- the same cost the
    // Pickers had, reached by a different route, and introduced BY the fix
    // that removed the Pickers. Selection state uses a text checkmark.
    // Scoped to EVERY source file, not one. The first version of this guard
    // checked only ChatComposerClusters.swift, so when the identical pattern
    // sat in ChatPrefs.swift one file over, the suite passed and the user hit
    // the same freeze again -- by changing a project's tool-permission mode
    // (154 samples in SystemSymbolTextStorage). A guard narrower than the bug
    // class is a guard that will be evaded by accident.
    func testComposerMenuSelectionAvoidsSymbolLabels() throws {
        var offenders: [String] = []
        for (name, lines) in try sourceFiles()
        // Scoped to the eagerly-built MENU clusters. A symbol on a toolbar
        // button or an inline row is fine -- the cost is specific to Menu
        // content, which SwiftUI rebuilds on every evaluation.
        where name == "ChatComposerClusters.swift" || name == "ChatPrefs.swift" {
            for (i, line) in lines.enumerated()
            // A checkmark symbol on a BUTTON is fine -- the cost is specific
            // to eagerly-built Menu content. An exempt marker keeps that
            // distinction explicit instead of quietly narrowing the guard.
            // ANY symbol, not just "checkmark". The earlier guard matched the
            // checkmark literal only, so the identical cost sat untouched in
            // every other menu item (paperclip, terminal, play, ...) and the
            // user hit it again -- 167 samples in accessibilityEffectiveText,
            // 90 in SystemSymbolTextStorage. Matching ONE SPELLING of a bug
            // class is how the class recurs.
            where isCode(line) && line.contains("systemImage:")
                && !line.contains("menucheck-exempt") {
                offenders.append("\(name):\(i + 1)")
            }
        }
        XCTAssertTrue(offenders.isEmpty, """
            A checkmark SF Symbol is back in the composer menu. Symbol labels \
            force per-item accessibility-description resolution on every \
            eager menu build. Use the text checkmark (menuItemLabel). \
            Offenders: \(offenders.joined(separator: ", "))
            """)
    }

    // Storm class 9, WIDENED to menu content in every file (2026-08-09). The
    // whole-file scan above stays scoped to the two composer cluster files
    // because those files are all menu content; this sibling covers the rest
    // of the codebase with the same brace-scan testNoPickersInsideMenuContent
    // uses, so a symbol on a toolbar Button or an inline row stays legal while
    // one inside Menu/.contextMenu/MenuBarExtra content is flagged. Widened
    // after the ROADMAP freeze (hang_2026-08-09T12-02-35Z_stall-detail:Roadmap:
    // 100 SystemSymbolTextStorage samples under the per-phase-row menus) --
    // the third file to host this class after ChatComposerClusters and
    // ChatPrefs, proving again that a guard narrower than the bug class gets
    // evaded by accident. Same honest limits as the Picker scan (string
    // literals, helper indirection); escape hatch: `// menucheck-exempt:
    // <reason>` on the line or the line above.
    //
    // RATCHET, not amnesty: the first run of this scan found 39 PRE-EXISTING
    // sites in three window-chrome files (real class members -- submenu
    // labels and items of always-present eager menus). Stripping their icons
    // is a visible UI change outside the Roadmap fix's blast radius, so they
    // get an explicit per-file debt budget instead of a skip: any NEW file
    // fails at one offender, and a budgeted file fails the moment its count
    // GROWS. When you fix some, lower the budget -- never raise it.
    private static let symbolInMenuDebtBudget: [String: Int] = [
        // 33 (was 34): the ellipsis OVERFLOW menu's icons (Stack-split /
        // Guide / Keyboard-shortcuts) -- a cold, click-built menu (not a
        // hot render path), where the icons aid scanning. Lowered 2026-10-28
        // (owner decision, Option C from the menu-redundancy audit): the
        // overflow menu's duplicate "Tool approvals" row (its own
        // systemImage: "checkmark.shield") was removed outright rather than
        // merely re-labeled, so the ratchet's downward half applies.
        // Recorded as fixed debt so it can't silently regrow; the guard
        // fires again at 36.
        "CommandemWindow.swift": 29,
        "CommandemApp.swift": 2,
        "RoadmapBoardView.swift": 2,
    ]

    func testMenuContentAvoidsSymbolLabelsEverywhere() throws {
        let menuOpen = try NSRegularExpression(
            pattern: #"\bMenu\b|\bMenuBarExtra\b|\.contextMenu\b"#)
        func opensMenu(_ segment: String) -> Bool {
            menuOpen.firstMatch(
                in: segment, range: NSRange(segment.startIndex..., in: segment)) != nil
        }
        var offenders: [String] = []
        var perFile: [String: Int] = [:]
        for (name, lines) in try sourceFiles() {
            var stack: [Bool] = []  // one entry per open brace: menu content?
            for (i, raw) in lines.enumerated() {
                // Strip a trailing line comment, but not the "//" of a URL.
                var line = raw
                var search = line.startIndex
                while let r = line.range(of: "//", range: search..<line.endIndex) {
                    if r.lowerBound == line.startIndex
                        || line[line.index(before: r.lowerBound)] != ":" {
                        line = String(line[..<r.lowerBound])
                        break
                    }
                    search = r.upperBound
                }
                let exempt = raw.contains("menucheck-exempt:")
                    || (i > 0 && lines[i - 1].contains("menucheck-exempt:"))
                let chars = Array(line)
                var segStart = 0
                var flagged = false
                for idx in chars.indices {
                    switch chars[idx] {
                    case "{":
                        stack.append(opensMenu(String(chars[segStart..<idx])))
                        segStart = idx + 1
                    case "}":
                        if !stack.isEmpty { stack.removeLast() }
                        segStart = idx + 1
                    case "s" where !flagged && stack.contains(true):
                        // Positional, like the Picker scan: the brace state AT
                        // the token decides, so a line that also closes menu
                        // braces can't mis-classify.
                        if chars[idx...].starts(with: "systemImage:"), !exempt {
                            perFile[name, default: 0] += 1
                            if perFile[name]! > Self.symbolInMenuDebtBudget[name] ?? 0 {
                                offenders.append("\(name):\(i + 1)")
                            }
                            flagged = true
                        }
                    default:
                        break
                    }
                }
            }
        }
        XCTAssertTrue(offenders.isEmpty, """
            An SF Symbol inside eagerly-built menu content (beyond the file's \
            recorded debt budget). Menu (and .contextMenu -- measured eager \
            too, see MenuLazinessProbeTests) builds items per evaluation, and \
            each symbol label resolves an uncached accessibility description \
            (SystemSymbolTextStorage). Use text rows (menuCheck), or mark a \
            true false positive with `// menucheck-exempt: <reason>`. \
            Offenders past budget: \(offenders.joined(separator: ", "))
            """)
        // The downward half of the ratchet: if a budgeted file was cleaned
        // up, the budget must come down with it so the debt can't regrow.
        for (file, budget) in Self.symbolInMenuDebtBudget {
            let actual = perFile[file] ?? 0
            XCTAssertEqual(actual, budget, """
                \(file) now has \(actual) symbol-in-menu sites but a budget of \
                \(budget). Lower symbolInMenuDebtBudget to \(actual) so the \
                fixed debt can't silently regrow.
                """)
        }
    }

    // Storm class 10: a DEFAULT-styled Picker inside a Menu. It becomes an
    // NSPopUpButton, and Menus build content eagerly, so every evaluation
    // re-syncs the AppKit pop-up and re-resolves its items' accessibility
    // labels. This froze a pane that owns none of these controls (detail:Diff)
    // because the window chrome holding them is always present.
    // .pickerStyle(.inline) renders plain menu items instead.
    // Storm class 8 (the tray-menu freeze; hang capture 2026-08-08): a Picker
    // ANYWHERE inside menu content. A Menu (and the MenuBarExtra tray, and
    // .contextMenu) builds its items EAGERLY, and a Picker in that content is
    // an AppKitPopUpAdaptor (NSPopUpButton) re-synced on every build, with an
    // uncached AX label resolution per item: the capture put 204 samples in
    // AppKitPopUpAdaptor.PlatformView.updateNSView and 136 in
    // PlatformItemList.Item.accessibilityEffectiveText -- under EVERY pane
    // label, because the tray menu is always present. The guard this replaces
    // accepted .pickerStyle(.inline) as a fix, which was WRONG: .inline
    // changes the rendering, not the adaptor (measured, recorded in c05a8c6).
    // The accepted fix is Button rows + menuCheck (MenuCheck.swift), the
    // pattern the composer and mode menus already use.
    //
    // Detection is a line-based brace scan: a `{` opens "menu content" when
    // the text since the previous brace on that line mentions Menu /
    // MenuBarExtra / .contextMenu (a `} label: {` segment resets, so a Menu's
    // LABEL block is not treated as menu content). Honest limits: it does not
    // see braces inside string literals, and it cannot follow a Picker hidden
    // in a helper @ViewBuilder that a Menu then embeds -- it guards the
    // direct spelling every shipped incident actually had. Escape hatch:
    // `// picker-exempt: <reason>` on the Picker line or the line above.
    func testNoPickersInsideMenuContent() throws {
        let menuOpen = try NSRegularExpression(
            pattern: #"\bMenu\b|\bMenuBarExtra\b|\.contextMenu\b"#)
        func opensMenu(_ segment: String) -> Bool {
            menuOpen.firstMatch(
                in: segment, range: NSRange(segment.startIndex..., in: segment)) != nil
        }
        var offenders: [String] = []
        for (name, lines) in try sourceFiles() {
            var stack: [Bool] = []  // one entry per open brace: menu content?
            for (i, raw) in lines.enumerated() {
                // Strip a trailing line comment, but not the "//" of a URL
                // ("https://...").
                var line = raw
                var search = line.startIndex
                while let r = line.range(of: "//", range: search..<line.endIndex) {
                    if r.lowerBound == line.startIndex
                        || line[line.index(before: r.lowerBound)] != ":" {
                        line = String(line[..<r.lowerBound])
                        break
                    }
                    search = r.upperBound
                }
                let exempt = raw.contains("picker-exempt:")
                    || (i > 0 && lines[i - 1].contains("picker-exempt:"))
                let chars = Array(line)
                var segStart = 0
                var flagged = false
                for idx in chars.indices {
                    switch chars[idx] {
                    case "{":
                        stack.append(opensMenu(String(chars[segStart..<idx])))
                        segStart = idx + 1
                    case "}":
                        if !stack.isEmpty { stack.removeLast() }
                        segStart = idx + 1
                    case "P" where !flagged && stack.contains(true):
                        // Word-boundary "Picker(" so helper names like
                        // groupPicker( / ProjectTypeaheadPicker( don't match.
                        let bounded = idx == 0 || !chars[idx - 1].isLetter
                        if bounded, chars[idx...].starts(with: "Picker("), !exempt {
                            offenders.append("\(name):\(i + 1)")
                            flagged = true
                        }
                    default:
                        break
                    }
                }
            }
        }
        XCTAssertTrue(offenders.isEmpty, """
            A Picker inside menu content is an AppKit pop-up re-synced (with \
            per-item AX label resolution) on every eager menu build -- the \
            2026-08-08 tray freeze (204 adaptor samples). .pickerStyle(.inline) \
            does NOT remove the adaptor; use Button rows + menuCheck \
            (MenuCheck.swift), or mark a true non-menu false positive with \
            `// picker-exempt: <reason>`. Offenders: \
            \(offenders.joined(separator: ", "))
            """)
    }

    func testNoHotPropertyReadsInPaneOrTranscript() throws {
        let banned = ["chat.streaming", "chat.thinking"]
        // ProjectTabBarAppKit.swift (Phase 2, docs/design-tab-strip-appkit-drag.md)
        // ported the StreamingTail discipline to the AppKit toolbar: the busy
        // dot stays an isolated ChatTabLiveDot leaf hosted via NSHostingView,
        // never a property ProjectGroupChipView itself reads. Guarded here so
        // a future edit can't quietly fold the dot's logic back into the
        // chip's own body/init and re-create the 2026-08-09 popup-resync
        // storm this file's own history already paid to fix once.
        let files: Set<String> = ["CommandemChatPane.swift", "ChatTranscriptViews.swift",
                                  "ProjectTabBarAppKit.swift"]
        var offenders: [String] = []
        for (name, lines) in try sourceFiles() where files.contains(name) {
            for (i, line) in lines.enumerated()
            where isCode(line) && banned.contains(where: { line.contains($0) }) {
                offenders.append("\(name):\(i + 1)")
            }
        }
        XCTAssertTrue(offenders.isEmpty, """
            Token-rate property read in a pane/transcript body file: under \
            @Observable this re-subscribes the whole surface to per-token \
            invalidation (the freeze). Move the read into a leaf in \
            StreamingTail.swift. Offenders: \(offenders.joined(separator: ", "))
            """)
    }

    // Storm class 5 (measured at 98% CPU with several live chats): the COMPOSER
    // body reading `chat.messages`. Under @Observable that subscribes the whole
    // composer to every streamed flush -- and the composer's `commandMenu` holds
    // four Pickers, whose content SwiftUI builds EAGERLY, each doing uncached
    // CFBundle localized/AX-label lookups (AppKitPopUpAdaptor.updateNSView). So
    // one array read rebuilt 4 AppKit pop-ups at flush rate, per open chat.
    // Views that only need a FACT about the transcript read the cheap derived
    // flags (chat.hasMessages / chat.lastVisibleRole), which flip at turn
    // boundaries. Reads inside a tap-time func are fine -- they don't subscribe --
    // so this bans only the body-shaped uses.
    func testComposerBodyDoesNotSubscribeToMessages() throws {
        let bannedPatterns = [
            ".disabled(chat.messages",   // body modifier
            "guard chat.messages.isEmpty",
            "chat.messages.last(where: { !$0.historical",
        ]
        var offenders: [String] = []
        for (name, lines) in try sourceFiles() where name == "ChatComposerViews.swift" {
            for (i, line) in lines.enumerated()
            where isCode(line) && bannedPatterns.contains(where: { line.contains($0) }) {
                offenders.append("\(name):\(i + 1)")
            }
        }
        XCTAssertTrue(offenders.isEmpty, """
            The composer body read `chat.messages`: under @Observable that \
            subscribes it to every streamed flush, rebuilding the command \
            Menu's Pickers (expensive AppKit pop-up AX resolution) at flush \
            rate. Use chat.hasMessages / chat.lastVisibleRole. \
            Offenders: \(offenders.joined(separator: ", "))
            """)
    }

    // Storm class 11 (the 2026-08-11 stall captures): STREAM-TICK state read in
    // the window body. `model.lastUpdated` is restamped by the snapshot handler
    // on every tick that changed anything, which while agents run is most
    // ticks. Read inline in CommandemWindowView.body -- it was, for one caption
    // in the sidebar's bottom inset -- it subscribed the WHOLE window to that
    // timestamp: sidebar List, both IsolatedHost key computations, every menu
    // and sheet modifier, several times a second.
    //
    // The captures are the shape this produces and the reason it went unnoticed
    // for so long: 1065 samples inside ONE NSHostingView transaction, 253 of
    // them in AG::Graph::propagate_dirty beneath
    // LazyLayoutViewCache.updateItemPhases -- but only 66 DynamicBody
    // .updateValue. The per-row Equatable guards WERE working, so almost no
    // body ran; the cost that remained was pure graph invalidation, which no
    // row-level fix can reach. Reading it in a leaf (ConnectionStatusBar) is
    // the fix, the same shape as StreamingTail.
    func testWindowBodyDoesNotReadStreamTickState() throws {
        var offenders: [String] = []
        for (name, lines) in try sourceFiles() where name == "CommandemWindow.swift" {
            // The leaf lives at the end of this file and legitimately reads it.
            let leafStart = lines.firstIndex { $0.contains("struct ConnectionStatusBar") }
                ?? lines.count
            for (i, line) in lines.enumerated()
            where i < leafStart && isCode(line) && line.contains("model.lastUpdated") {
                offenders.append("\(name):\(i + 1)")
            }
        }
        XCTAssertTrue(offenders.isEmpty, """
            `model.lastUpdated` is read in the window body again. It is \
            restamped on every snapshot tick, so under @Observable that \
            subscribes the entire window (sidebar List + both pane hosts + \
            every menu) to a per-tick invalidation -- the 2026-08-11 freeze \
            class, which profiles as pure AttributeGraph propagate_dirty with \
            almost no body evals. Read it in ConnectionStatusBar. Offenders: \
            \(offenders.joined(separator: ", "))
            """)
    }

    // The other half of the same class: fields that NOTHING renders must not
    // ride in CommandemProject, because the type is Equatable and the stream
    // reassigns `model.projects` whenever the decoded array differs. The Go
    // snapshot re-emits `running_elapsed` every tick of every run, so decoding
    // it made "did anything change?" permanently true while any agent ran --
    // a whole-window invalidation, several times a second, to display nothing.
    // If a progress display is wanted, carry it in a side channel read by a
    // leaf (see the note on CommandemProject).
    func testProjectDoesNotDecodeUnrenderedTickFields() throws {
        let banned = ["running_elapsed", "progress_done", "progress_total"]
        var offenders: [String] = []
        for (name, lines) in try sourceFiles() where name == "CommandemModel.swift" {
            for (i, line) in lines.enumerated()
            where isCode(line) && banned.contains(where: { line.contains("\"\($0)\"") }) {
                offenders.append("\(name):\(i + 1)")
            }
        }
        XCTAssertTrue(offenders.isEmpty, """
            A per-tick field no view renders is being decoded into \
            CommandemProject again. Because the type is Equatable, that makes \
            every snapshot tick reassign model.projects and re-invalidate the \
            window graph for nothing. Offenders: \(offenders.joined(separator: ", "))
            """)
    }

    func testSourceEditorNeverUnderFloorOnlyFlexFrame() throws {
        // A `.frame(minHeight:` within a few lines after a CommandemSourceEditor
        // call must carry `maxHeight: .infinity` (greedy) or be a fixed
        // `.frame(height:)`. A finite band or bare floor consults the editor's
        // bounds-dependent ideal -- the ComposerField storm recipe.
        var offenders: [String] = []
        for (name, lines) in try sourceFiles() {
            for (i, line) in lines.enumerated()
            where isCode(line) && line.contains("CommandemSourceEditor(") {
                for j in i..<min(i + 8, lines.count) {
                    let l = lines[j]
                    guard isCode(l), l.contains(".frame(minHeight:") else { continue }
                    if !l.contains("maxHeight: .infinity") {
                        offenders.append("\(name):\(j + 1)")
                    }
                    break
                }
            }
        }
        XCTAssertTrue(offenders.isEmpty, """
            CommandemSourceEditor under a floor-only/banded flex frame can \
            storm (bounds-dependent fitting size; see ComposerField's \
            sizeThatFits incident note). Use .frame(minHeight: N, maxHeight: \
            .infinity) or a fixed height. Offenders: \
            \(offenders.joined(separator: ", "))
            """)
    }

    // The "ask"-mode demotion countdown (DemotionCountdownBanner.swift) must
    // tick inside its OWN leaf view's @State via TimelineView, never by
    // CommandemChat (or the hosting pane) mutating pendingDemotion/
    // tierDemotionText/tierDemotionDraft once per second -- the render-storm
    // doctrine's "countdown state lives in a leaf view" rule. A per-tick
    // write to either from CommandemChat would invalidate every @Observable
    // subscriber of that property at tick rate, exactly the class this file
    // guards against elsewhere (ChatMessageRow, MissionStageRow, ...).
    // Asserted structurally rather than by keyword-matching a timer: the
    // ticking primitive must not exist outside the one file whose job is to
    // own it.
    func testDemotionCountdownTicksOnlyInItsOwnLeafFile() throws {
        for (name, lines) in try sourceFiles() where name != "DemotionCountdownBanner.swift" {
            for (i, line) in lines.enumerated()
            where isCode(line) && (line.contains("TimelineView(.periodic")
                                    || line.contains("DemotionCountdown.remaining")) {
                XCTFail("""
                    \(name):\(i + 1) ticks the demotion countdown outside \
                    DemotionCountdownBanner.swift. The countdown number must \
                    live only in that leaf's own @State, never in \
                    CommandemChat or a pane body.
                    """)
            }
        }
        // And CommandemChat itself never schedules a REPEATING per-second
        // write to the pending-demotion state -- every real write there
        // sets or clears the whole decision once (a demotion decided, or
        // confirm/keep-super/cancel ending it), never a counter decrement.
        for (name, lines) in try sourceFiles() where name == "CommandemChat.swift" {
            for (i, line) in lines.enumerated()
            where isCode(line) && (line.contains("Timer.scheduledTimer") || line.contains("repeats: true")) {
                XCTFail("\(name):\(i + 1): CommandemChat must never own a repeating timer for the demotion countdown.")
            }
        }
    }

    // The Open With menu queries LaunchServices (NSWorkspace) for application
    // lists. That is allowed only when a menu OPENS, through LinkOpen's cached
    // lister: never from a view body, a document builder or a render path.
    //
    // The first version of this guard exempted LinkOpen.swift as a whole and
    // did not match `urlForApplication(toOpen`, so it could not see the web
    // link row in that same file building its menu, and querying the default
    // browser, inside a `.contextMenu { }` closure on every body pass (audit
    // 2026-11-13). The exemption is now by NAME: the raw queries live only in
    // the lister class, and the menu model is built only by the listed
    // on-demand functions and menu-content views.
    static let applicationQueryPatterns = [
        "urlsForApplications(toOpen", "urlForApplication(toOpen", "urlsForApplications(withBundleIdentifier",
    ]
    static let menuModelBuilders = ["menuEnvironment(", "LinkOpen.entries(", "entries(for:"]
    /// Declarations in LinkOpen.swift that may build the menu model, with why
    /// each is not a render path.
    static let allowedMenuModelOwners: [String: String] = [
        "func menuEnvironment": "the builder itself",
        "func entries": "the pure builder",
        "func menuItems": "NSTextView menu(for:) and the menu key: runs when a menu opens",
        "struct LinkOpenFileMenu": "context-menu content view: body runs when the menu is built",
        "func visibleEntries": "called only from LinkOpenFileMenu.body",
        "struct LinkOpenWebMenu": "context-menu content view: body runs when the menu is built",
    ]

    /// The nearest enclosing `func` or type declaration above line `i`.
    private func owner(of i: Int, in lines: [String]) -> String {
        var j = i
        while j >= 0 {
            let line = lines[j]
            if isCode(line) {
                for keyword in ["func ", "struct ", "final class ", "class ", "enum "] {
                    guard let r = line.range(of: keyword) else { continue }
                    let name = line[r.upperBound...].prefix { $0.isLetter || $0.isNumber || $0 == "_" }
                    let kind = keyword == "func " ? "func" : (keyword.contains("class") ? "class" : keyword.trimmingCharacters(in: .whitespaces))
                    return "\(kind) \(name)"
                }
            }
            j -= 1
        }
        return "file scope"
    }

    /// The top-level declaration (column 0) that contains line `i`.
    private func topLevelOwner(of i: Int, in lines: [String]) -> String {
        var j = i
        while j >= 0 {
            if let first = lines[j].first, first != " ", first != "}", first != "/" { return owner(of: j, in: lines) }
            j -= 1
        }
        return "file scope"
    }

    func testApplicationListQueriesStayInsideLinkOpen() throws {
        for (name, lines) in try sourceFiles() {
            for (i, line) in lines.enumerated() where isCode(line) {
                let rawQuery = Self.applicationQueryPatterns.contains { line.contains($0) }
                if name != "LinkOpen.swift" {
                    XCTAssertFalse(rawQuery || line.contains("WorkspaceApplicationLister"),
                                   "\(name):\(i + 1): application-list queries belong to LinkOpen's on-demand menu path: \(line)")
                    XCTAssertFalse(line.contains("LinkOpen.menuEnvironment(") || line.contains("LinkOpen.entries("),
                                   "\(name):\(i + 1): build the Open With model through LinkOpen.menuItems or a LinkOpen menu view: \(line)")
                    continue
                }
                if rawQuery {
                    XCTAssertEqual(topLevelOwner(of: i, in: lines), "class WorkspaceApplicationLister",
                                   "LinkOpen.swift:\(i + 1): a raw LaunchServices query outside the caching lister: \(line)")
                }
                if Self.menuModelBuilders.contains(where: { line.contains($0) }) {
                    let who = owner(of: i, in: lines)
                    XCTAssertNotNil(Self.allowedMenuModelOwners[who],
                                    "LinkOpen.swift:\(i + 1): \(who) builds the Open With model; only the named on-demand owners may: \(line)")
                }
            }
        }
        let link = try sourceFiles().first { $0.name == "LinkOpen.swift" }!.lines.joined(separator: "\n")
        XCTAssertTrue(link.contains("private var fileApps"), "the per-extension cache must exist")
        XCTAssertTrue(link.contains("private var webDefault"), "the default-browser cache must exist")
    }

    // A `.contextMenu { }` closure is NOT lazy: SwiftUI's `contextMenu(menuItems:)`
    // takes a non-escaping builder and runs it on every body pass of the view
    // that owns it. So the closure may only construct a menu-content view; it
    // must not build the Open With model (which reads application lists).
    func testContextMenuClosuresDoNotBuildTheOpenWithModel() throws {
        for (name, lines) in try sourceFiles() {
            var i = 0
            while i < lines.count {
                defer { i += 1 }
                guard isCode(lines[i]), let start = lines[i].range(of: ".contextMenu {") else { continue }
                var depth = 0
                var j = i
                var text = String(lines[i][start.lowerBound...])
                scan: while j < lines.count {
                    for ch in text {
                        if ch == "{" { depth += 1 }
                        if ch == "}" { depth -= 1; if depth == 0 { break scan } }
                    }
                    if isCode(text) {
                        // LinkOpen's model only: other menus build pure entry
                        // lists (FileContextMenu.entries) that query nothing.
                        XCTAssertFalse(text.contains("menuEnvironment(") || text.contains("LinkOpen.entries(")
                                       || text.contains("applicationLister")
                                       || Self.applicationQueryPatterns.contains { text.contains($0) },
                                       "\(name):\(j + 1): a .contextMenu closure runs on every body pass; move this into a menu-content View: \(text)")
                    }
                    j += 1
                    if j < lines.count { text = lines[j] }
                }
            }
        }
    }
}
