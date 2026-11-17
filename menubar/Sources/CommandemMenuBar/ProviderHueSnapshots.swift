#if DEBUG
import AppKit
import DesignTokens
import CryptoKit
import SwiftUI

/// Explicit synthetic component sample, never an assembled-window capture.
extension Snapshot {
    static func renderProviderHueSamples(into dir: String) {
        if let request = ProcessInfo.processInfo.environment["COMMANDEM_PROVIDER_HUE_MATRIX"] {
            guard request == "1", ProcessInfo.processInfo.environment["COMMANDEM_PROVIDER_HUE_SAMPLE"] == nil else {
                FileHandle.standardError.write(Data("PROVIDER_HUE_MATRIX_REFUSED: matrix uses unchanged production context; choose sample a/b separately\n".utf8))
                return
            }
            renderProviderHueFinalMatrix(into: dir)
            return
        }
        guard let candidate = ProcessInfo.processInfo.environment["COMMANDEM_PROVIDER_HUE_SAMPLE"],
              candidate == "a" || candidate == "b" else { return }
        let providerSeeds: ProviderSeedContext = .production // Owner chose the gradient; A/B solids are retired.
        let suite = "provider-hue-sample-" + UUID().uuidString
        guard let defaults = ScratchDefaults(suiteName: suite) else { return }
        let priorDefaults = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = priorDefaults
            defaults.removePersistentDomain(forName: suite)
        }
        // Private fixture setup only, before measurement or any View body.
        ChatStylePreset.conversation.apply(to: defaults)
        defaults.set(ChatColourLevel.vivid.rawValue, forKey: TranscriptLookPrefs.colourKey)
        defaults.set(StatusPaletteStyle.standard.rawValue, forKey: StatusPalette.styleKey)
        let seeds = ProviderHueSampleFixture.seeds(context: providerSeeds)
        if let data = try? JSONSerialization.data(withJSONObject: seeds, options: [.sortedKeys]) {
            try? data.write(to: URL(fileURLWithPath: dir).appendingPathComponent("provider-hue-sample-" + candidate + "-compiled-seeds.json"))
        }
        let previous = ThemeStore.verificationOverride
        ThemeStore.verificationOverride = nil
        defer { ThemeStore.verificationOverride = previous }
        for dark in [false, true] {
            let measurementURL = URL(fileURLWithPath: dir).appendingPathComponent("provider-hue-sample-" + candidate + (dark ? "-dark" : "-light") + "-measurements.json")
            do {
                let record = try ProviderHueMeasurement.measure(dark: dark, providerSeeds: providerSeeds)
                let data = try JSONSerialization.data(withJSONObject: record, options: [.sortedKeys])
                try data.write(to: measurementURL, options: .withoutOverwriting)
                try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: measurementURL.path)
            } catch {
                let record: [String: Any] = ["result": "instrument_invalid", "reason": String(describing: error)]
                if let data = try? JSONSerialization.data(withJSONObject: record, options: [.sortedKeys]) { try? data.write(to: measurementURL, options: .withoutOverwriting) }
                FileHandle.standardError.write(Data("PROVIDER_HUE_MEASUREMENT_FAILED candidate=\(candidate) dark=\(dark) reason=\(error)\n".utf8))
                return // Do not let an unadmitted measurement look like a qualified pair of samples.
            }
            shot("provider-hues-\(candidate)-\(dark ? "dark" : "light")", into: dir,
                 size: CGSize(width: 1120, height: 1680)) {
                ProviderHueComponentSheet(candidate: candidate, dark: dark, providerSeeds: providerSeeds)
                    .defaultAppStorage(defaults)
                    .preferredColorScheme(dark ? .dark : .light)
            }
        }
    }
}

private struct ProviderHueComponentSheet: View {
    let candidate: String
    let dark: Bool
    let providerSeeds: ProviderSeedContext
    private var palette: TranscriptPalette {
        .init(.init(dark: dark, accent: .systemPurple, status: .standard, theme: nil, providerSeeds: providerSeeds))
    }
    private let days = ProviderHueSampleFixture.days
    private let messages = ProviderHueSampleFixture.messages
    var body: some View {
        let agents = ProviderHueMeasurement.identities
        let look = ProviderHueSampleFixture.look
        VStack(alignment: .leading, spacing: 14) {
            Text("Provider identity: smooth Gemini gradient · Vivid · \(dark ? "dark" : "light")")
                .font(.title2.bold())
            Text("Synthetic component fixtures. No provider usage or assembled-window claim.")
                .font(.caption).foregroundStyle(.secondary)
            Text("Actual native chips, selected and unselected").font(.headline)
            ForEach(0..<agents.count, id: \.self) { selected in
                ProviderHueNativeStrip(selected: selected, dark: dark, providerSeeds: providerSeeds).frame(height: 36)
            }
            Text("Provider labels and fills beside both neighbours").font(.headline)
            HStack(spacing: 20) {
                ForEach(["gemini", "antigravity", "copilot"], id: \.self) { id in
                    Text(UsageFormat.agent(id)).foregroundStyle(ProviderIdentityPalette.textFill(id, dark: dark,
                        level: .vivid, background: palette.background,
                        normal: Color(nsColor: palette.color(palette.agent(named: id)))).style)
                }
            }.font(.body.bold())
            HStack(spacing: 20) {
                ForEach(["gemini", "antigravity", "copilot"], id: \.self) { id in
                    HStack(spacing: 6) {
                        RoundedRectangle(cornerRadius: 2)
                            .fill(ProviderIdentityPalette.fill(id, dark: dark, level: .vivid,
                                background: palette.background).style).frame(width: 14, height: 14)
                        Text(UsageFormat.agent(id)).foregroundStyle(ProviderIdentityPalette.textFill(id, dark: dark,
                        level: .vivid, background: palette.background,
                        normal: Color(nsColor: palette.color(palette.agent(named: id)))).style)
                    }
                }
            }.font(.caption)
            Text("Gemini uses a continuous blue-red-yellow-green gradient. Document ink and system-menu single ink use fitted Google blue.")
                .font(.caption).foregroundStyle(.secondary)
            HStack(spacing: 20) {
                Text("Codex identity").foregroundStyle(Color(nsColor: palette.color(.agentCodex)))
                Text("Approve").foregroundStyle(Color(nsColor: palette.color(.warn)))
                Text("Failed").foregroundStyle(Color(nsColor: palette.color(.bad)))
                Text("Passed").foregroundStyle(Color(nsColor: palette.color(.good)))
                Text("App accent (purple fixture)").foregroundStyle(Color(nsColor: palette.color(.you)))
            }.font(.body.bold())
            let verified = OverviewAppearance(palette: palette, level: .vivid)
            HStack(spacing: 7) {
                RoundedRectangle(cornerRadius: 2).fill(verified.state(.good)).frame(width: 14, height: 14)
                Text("Verified chart: actual OverviewAppearance.state(.good)").foregroundStyle(verified.state(.good))
            }
            .font(.caption.bold()).padding(8).background(Color(nsColor: verified.card), in: RoundedRectangle(cornerRadius: 6))
            Text("Actual shared SwiftUI glyphs and note avatars").font(.headline)
            HStack(spacing: 24) {
                ForEach(agents, id: \.self) { id in
                    VStack(spacing: 6) {
                        AgentIcon(agentIdentifier: id == "other" ? "acp:fixture" : id, size: 24, background: palette.background)
                        HStack(spacing: 5) {
                            Image(nsImage: OperatorNoteAvatar.dynamicImage(for: OperatorNoteSender(provider: id), px: 30,
                                level: look.colour, providerSeeds: providerSeeds))
                            Image(nsImage: OperatorNoteAvatar.dynamicImage(for: OperatorNoteSender(provider: id, roleID: "developer"), px: 30,
                                level: look.colour, providerSeeds: providerSeeds))
                        }
                        Text(id).font(.caption)
                    }
                }
            }
            Text("Actual document and note projection").font(.headline)
            TranscriptDocView(messages: messages, fontSizeName: "100", fontDesignName: "System", newMarker: nil)
                .environment(\.chatAgentName, ChatAgentPrefs.label("claude"))
                .environment(\.transcriptLook, look)
                .frame(height: 270)
            Text("Actual Usage chart, legend and readout · fictional numbers").font(.headline)
            UsageLegend(agents: agents)
            HStack(alignment: .top, spacing: 24) {
                UsageBarChart(days: days, agents: agents).frame(height: 180)
                UsageReadout(day: days[1], agents: agents)
            }
            Text("Actual Session Graph source badges").font(.headline)
            HStack(spacing: 16) {
                ForEach(agents, id: \.self) { agent in
                    SessionGraphSourceBadge(source: agent, account: agent == "claude" ? "fixture" : "default")
                }
            }
            Text("Rejected control only: identity equal to warning or disabled ink").font(.headline)
            HStack(spacing: 24) {
                Text(ChatAgentPrefs.label("claude") + " = Approve").foregroundStyle(Color(nsColor: palette.color(.warn)))
                Text("Codex = disabled reference").foregroundStyle(Color(nsColor: ProviderHueMeasurement.disabledReference(on: palette.background)))
            }
            Spacer(minLength: 0)
        }
        .padding(24)
        .frame(width: 1120, height: 1680, alignment: .topLeading)
        .background(Color(nsColor: palette.background))
        .environment(\.transcriptPalette, palette)
        .environment(\.transcriptLook, look)
    }
}

private struct ProviderHueNativeStrip: NSViewRepresentable {
    let selected: Int
    let dark: Bool
    let providerSeeds: ProviderSeedContext
    func makeNSView(context: Context) -> ChatTabBarContainerView { ChatTabBarContainerView() }
    func updateNSView(_ view: ChatTabBarContainerView, context: Context) {
        ProviderHueSampleFixture.apply(view, selected: selected, dark: dark, providerSeeds: providerSeeds)
    }
    func sizeThatFits(_ proposal: ProposedViewSize, nsView: ChatTabBarContainerView, context: Context) -> CGSize? {
        CGSize(width: proposal.width ?? 1072, height: 36)
    }
}
/// One immutable fixture per process: identical source IDs/timestamps in every
/// appearance/candidate, and one actual native apply path for sheets/measurement.
@MainActor
private enum ProviderHueSampleFixture {
    static let days: [UsageChartDay] = (1...3).map { day in
        UsageChartDay(key: "2026-11-0\(day)", label: "Nov \(day)",
            perAgent: ["claude": Int64(day * 1400), "codex": Int64((4 - day) * 1200),
                       "gemini": 2100, "antigravity": 900, "copilot": 800, "other": 600], cacheRead: 0)
    }
    static let messages: [CommandemChat.ChatMessage] = {
        var assistant = CommandemChat.ChatMessage(role: "assistant", text:
            "## Fictional colour review\nThe sender label uses the same provider identity as the chart.\n\n```swift\nlet fixture = true\n```")
        assistant.id = UUID(uuidString: "0A60477F-0000-4000-8000-000000000001")!
        assistant.timestamp = Date(timeIntervalSince1970: 1793520000)
        var note = CommandemChat.ChatMessage(role: "user", text:
            ChatAutomaticReason.operatorNote.wirePrefix + "[operator from @hue-build] Fixture: review these identity colours. No provider was run.\n\n(To reply to @hue-build only: commandem announce --to @hue-build --yes -- Commandem \"<your reply>\"; its current lane address is codex@8a60477f-1111-2222-3333-444455556666)")
        note.automaticReason = .operatorNote
        note.id = UUID(uuidString: "0A60477F-0000-4000-8000-000000000002")!
        note.timestamp = assistant.timestamp.addingTimeInterval(60)
        return [assistant, note]
    }()
    static var look: TranscriptLookPrefs.Values {
        let values = ChatStylePreset.conversation.values
        return .init(familyRaw: "", lineSpacingRaw: values.lineSpacing,
            wrapCode: false, densityRaw: values.density, userFillRaw: values.userFill,
            agentFillRaw: values.agentFill, measure: values.measure, columnRaw: values.column,
            colourRaw: ChatColourLevel.vivid.rawValue)
    }
    static func seeds(context: ProviderSeedContext) -> [String: [String: String]] {
        Dictionary(uniqueKeysWithValues: ProviderIdentityPalette.Identity.allCases.map { identity in
            (identity.rawValue, ["light": ProviderIdentityPalette.solidHex(identity, dark: false, context: context) ?? "untinted",
                                 "dark": ProviderIdentityPalette.solidHex(identity, dark: true, context: context) ?? "untinted"])
        })
    }
    static func apply(_ view: ChatTabBarContainerView, selected: Int, dark: Bool,
                      providerSeeds: ProviderSeedContext = .production) {
        let items: [ChatTabStrip.Item] = [
            .init(id: 0, title: ChatAgentPrefs.label("claude"), agent: "claude", busy: true, needsYou: true),
            .init(id: 1, title: "Codex", agent: "codex", busy: true),
            .init(id: 2, title: "Gemini CLI", agent: "gemini", busy: false),
            .init(id: 3, title: "Antigravity", agent: "antigravity", busy: false),
            .init(id: 4, title: "GitHub Copilot", agent: "copilot", busy: false),
            .init(id: 5, title: "Custom", agent: "acp:fixture", busy: false),
        ]
        view.apply(items: items, selected: selected, paneKey: "provider-hue-fixture-\(selected)",
            accent: .systemPurple, style: .glass, dark: dark, canStartDrag: false,
            onSelect: { _ in }, onClose: { _ in }, onAdd: {}, closable: { _ in true },
            onMove: nil, onMoveToOtherPane: nil, moveAction: { _, _ in nil },
            iconsOnly: false, colourLevel: .vivid, statusStyle: .standard, providerSeeds: providerSeeds)
    }
}

/// DEBUG-only bounded receiving instrument. Native measurements read actual
/// owned view/layer state and its own cacheDisplay raster; no screen capture.
@MainActor
enum ProviderHueMeasurement {
    enum Invalid: Error { case inputs, nativeAdmission, image, sample, document }
    static let identities = ["claude", "codex", "gemini", "antigravity", "copilot", "other"]
    private static let references = ["warning", "failure", "success", "disabled"]
    private final class Window: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frame: NSRect, to screen: NSScreen?) -> NSRect { frame }
    }
    private static func channels(_ c: NSColor) -> [Double] {
        let rgb = TranscriptContrast.rgb(c)
        return [Double(rgb.r), Double(rgb.g), Double(rgb.b), Double(c.alphaComponent)]
    }
    private static func bytes(_ c: NSColor) -> [Int] {
        channels(c).prefix(3).map { Int((min(1, max(0, $0)) * 255).rounded()) }
    }
    /// Finite equality assay, not perceptual distance or accessibility certification.
    /// Caller-supplied controls take the same path as the actual candidate inks.
    static func finiteCollisions(inks: [String: NSColor], references: [String: NSColor]) throws -> [String] {
        guard Set(inks.keys) == Set(identities), Set(references.keys) == Set(self.references) else { throw Invalid.inputs }
        var hits: [String] = []
        for id in identities { for reference in self.references {
            if bytes(inks[id]!) == bytes(references[reference]!) { hits.append(id + "=" + reference) }
        } }
        return hits
    }
    static func disabledReference(on ground: NSColor) -> NSColor {
        let disabled = NSColor.disabledControlTextColor.usingColorSpace(.sRGB) ?? .disabledControlTextColor
        return TranscriptContrast.blend(disabled, over: ground, alpha: disabled.alphaComponent)
    }
    private static func sample(_ image: NSBitmapImageRep, point: NSPoint, in root: NSView) throws -> NSColor {
        let sx = CGFloat(image.pixelsWide) / root.bounds.width
        let sy = CGFloat(image.pixelsHigh) / root.bounds.height
        let x = Int(((point.x - root.bounds.minX) * sx).rounded(.down))
        let localY = root.isFlipped ? point.y - root.bounds.minY : root.bounds.maxY - point.y
        let y = Int((localY * sy).rounded(.down))
        guard x > 1, x < image.pixelsWide - 2, y > 1, y < image.pixelsHigh - 2 else { throw Invalid.sample }
        var colours: [NSColor] = []
        for dy in -1...1 { for dx in -1...1 {
            guard let c = image.colorAt(x: x + dx, y: y + dy)?.usingColorSpace(.sRGB), c.alphaComponent > 0.995 else { throw Invalid.sample }
            colours.append(c)
        } }
        let centre = colours[4]
        // A varying glyph/edge is not an admitted blank-ground sample.
        for c in colours {
            let delta = zip(channels(c), channels(centre)).prefix(3).map { abs($0 - $1) }.max() ?? 1
            guard delta < 0.04 else { throw Invalid.sample }
        }
        return centre
    }
    private static func native(dark: Bool, ground: NSColor, providerSeeds: ProviderSeedContext) throws -> [[String: Any]] {
        let root = NSView(frame: NSRect(x: 0, y: 0, width: 1072, height: 72))
        root.wantsLayer = true; root.layer?.backgroundColor = ground.cgColor
        let container = ChatTabBarContainerView()
        root.addSubview(container)
        NSLayoutConstraint.activate([
            container.leadingAnchor.constraint(equalTo: root.leadingAnchor),
            container.trailingAnchor.constraint(equalTo: root.trailingAnchor),
            container.centerYAnchor.constraint(equalTo: root.centerYAnchor),
            container.heightAnchor.constraint(equalToConstant: 36),
        ])
        let window = Window(contentRect: NSRect(x: -30000, y: -30000, width: 1072, height: 72),
            styleMask: .borderless, backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false; window.animationBehavior = .none
        window.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
        window.contentView = root; window.setIsVisible(true)
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        var rows: [[String: Any]] = []
        for selected in 0..<identities.count {
            ProviderHueSampleFixture.apply(container, selected: selected, dark: dark, providerSeeds: providerSeeds)
            let deadline = ContinuousClock.now.advanced(by: .seconds(2))
            var admitted = false
            repeat {
                root.layoutSubtreeIfNeeded(); window.displayIfNeeded()
                if (0..<identities.count).allSatisfy({ container.bar.chipView(for: $0).map { $0.bounds.width > 10 && $0.bounds.height > 10 } ?? false }) {
                    admitted = true; break
                }
                RunLoop.current.run(until: Date(timeIntervalSinceNow: 0.01))
            } while ContinuousClock.now < deadline
            guard admitted, !window.isKeyWindow, !window.isMainWindow,
                  let track = container.bar.subviews.compactMap({ $0 as? ToolbarGlassTrackView }).first,
                  let image = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: 2144, pixelsHigh: 144,
                    bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false,
                    colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0) else { throw Invalid.nativeAdmission }
            image.size = root.bounds.size
            root.cacheDisplay(in: root.bounds, to: image)
            let workspace = NSWorkspace.shared
            let solver = ChromePalette.resolve(theme: ThemeStore.current, dark: dark,
                accessibility: .init(reduceTransparency: workspace.accessibilityDisplayShouldReduceTransparency,
                                     increaseContrast: workspace.accessibilityDisplayShouldIncreaseContrast))
            for id in 0..<identities.count {
                guard let chip = container.bar.chipView(for: id),
                      let identity = chip.subviews.compactMap({ $0 as? NSImageView }).first(where: { $0.image === chip.identityImageForTesting }),
                      !identity.isHidden, let identityImage = identity.image,
                      let fillCG = chip.layer?.backgroundColor, let fill = NSColor(cgColor: fillCG) else { throw Invalid.nativeAdmission }
                let point = chip.convert(NSPoint(x: identity.frame.midX, y: 2.5), to: root)
                let actualGround = try sample(image, point: point, in: root)
                let tint = identity.contentTintColor
                let isGradient = identities[id] == "gemini"
                guard (isGradient ? (!identityImage.isTemplate && tint == nil) : (identityImage.isTemplate && tint != nil))
                else { throw Invalid.nativeAdmission }
                let solverGround = TranscriptContrast.blend(fill, over: solver.ground, alpha: fill.alphaComponent)
                let ownedContrast = tint.map { ink in
                    Double(TranscriptContrast.ratio(TranscriptContrast.blend(ink, over: actualGround,
                        alpha: ink.alphaComponent * identity.alphaValue), actualGround))
                }
                let solverContrast = tint.map { ink in
                    Double(TranscriptContrast.ratio(TranscriptContrast.blend(ink, over: solverGround,
                        alpha: ink.alphaComponent * identity.alphaValue), solverGround))
                }
                let badge = chip.subviews.compactMap { $0 as? NativeIconStatusBadge }.first
                let badgeFill = badge?.fillColorForTesting.flatMap { NSColor(cgColor: $0) }
                let trackLayer = track.layer?.backgroundColor.flatMap { NSColor(cgColor: $0) }
                rows.append([
                    "identity": identities[id], "provider_input": chip.item.agent, "selected_identity": identities[selected], "selected": selected == id,
                    "actual_identity_tint_rgba": tint.map(channels) as Any? ?? NSNull(),
                    "actual_identity_image_is_template": identityImage.isTemplate,
                    "actual_identity_paint": isGradient ? "cached_gradient_image" : "template_tint",
                    "glyph_representation": identities[id] == "copilot" ? "CP text monogram; no official mark claimed" : "existing cached provider outline or fallback",
                    "gradient_pixel_hues_qualified": false,
                    "actual_identity_alpha": Double(identity.alphaValue),
                    "actual_chip_layer_fill_rgba": channels(fill),
                    "actual_track_root_layer_rgba": trackLayer.map(channels) as Any? ?? NSNull(),
                    "solver_track_ground_rgba": channels(solver.ground), "solver_is_opaque": solver.opaque,
                    "solver_chip_ground_rgba": channels(solverGround),
                    "owned_cache_display_ground_rgba": channels(actualGround),
                    "owned_ground_sample_point": [Double(point.x), Double(point.y)],
                    "owned_ground_sample_basis": "3x3 blank chip interior below the actual identity frame; no screen pixels",
                    "glyph_contrast_on_owned_sample": ownedContrast as Any? ?? NSNull(),
                    "glyph_contrast_on_solver_ground": solverContrast as Any? ?? NSNull(),
                    "actual_badge_visible": chip.workingIndicatorVisibleForTesting,
                    "actual_badge_fill_rgba": badgeFill.map(channels) as Any? ?? NSNull(),
                    "badge_policy": "Vivid badges use shared status signal colours under the standard status palette; actual fill recorded",
                    "chip_frame": NSStringFromRect(chip.frame), "identity_frame": NSStringFromRect(identity.frame),
                ])
            }
        }
        guard rows.count == identities.count * identities.count else { throw Invalid.nativeAdmission }
        return rows
    }
    static func measure(dark: Bool, providerSeeds: ProviderSeedContext = .production) throws -> [String: Any] {
        let appearance = NSAppearance(named: dark ? .darkAqua : .aqua)!
        var result: Result<[String: Any], Error>!
        appearance.performAsCurrentDrawingAppearance { result = Result { try measureCurrentAppearance(dark: dark, providerSeeds: providerSeeds) } }
        return try result.get()
    }
    private static func measureCurrentAppearance(dark: Bool, providerSeeds: ProviderSeedContext) throws -> [String: Any] {
        // A nil verification override alone does not disable a loaded theme.
        // Refuse caller contamination instead of measuring an invented ground.
        if case .some = ThemeStore.current { throw Invalid.inputs }
        guard StatusPalette.style == .standard else { throw Invalid.inputs }
        var rows: [[String: Any]] = [], inks: [String: NSColor] = [:], references: [String: NSColor] = [:]
        var commonGround: NSColor?
        for (index, id) in identities.enumerated() {
            let label = id == "other" ? "Custom" : ChatAgentPrefs.label(id)
            var style = TranscriptDoc.Style.chat(fontSizeName: "100", designName: "System", bubbleName: "Blue",
                agentName: label, look: ProviderHueSampleFixture.look, dark: dark, accentName: "system", foldSteps: true, providerSeeds: providerSeeds)
            style.showSender = true; style.showStamp = false
            var message = CommandemChat.ChatMessage(role: "assistant", text: "WARNING FAILED PASSED")
            message.id = UUID(uuidString: "0A60477F-0000-4000-8000-00000000001\(index)")!
            message.timestamp = ProviderHueSampleFixture.messages[0].timestamp
            let document = TranscriptDoc.build([message], style: style, newMarker: nil)
            let text = document.string as NSString
            let header = text.range(of: label)
            guard header.location != NSNotFound,
                  let ink = document.attribute(.foregroundColor, at: header.location, effectiveRange: nil) as? NSColor else { throw Invalid.document }
            let pane = style.palette.background; commonGround = pane; inks[id] = ink
            var statusRows: [[String: Any]] = []
            for (word, name) in [("WARNING", "warning"), ("FAILED", "failure"), ("PASSED", "success")] {
                let range = text.range(of: word)
                guard range.location != NSNotFound,
                      let colour = document.attribute(.foregroundColor, at: range.location, effectiveRange: nil) as? NSColor,
                      let decoration = document.attribute(TranscriptDoc.bubbleAttr, at: range.location, effectiveRange: nil) as? BubbleDecoration else { throw Invalid.document }
                let bodyGround: NSColor
                if decoration.treatment == .soft {
                    bodyGround = decoration.providerGradient?.paintsWash == true
                        ? ProviderIdentityPalette.contrastGround(on: pane, fillOpacity: TranscriptRowLook.softAgentAlpha)
                        : TranscriptContrast.blend(decoration.fill, over: pane, alpha: TranscriptRowLook.softAgentAlpha)
                } else if decoration.fill.alphaComponent == 0 { bodyGround = pane }
                else { throw Invalid.document } // Never guess another decoration's paint model.
                references[name] = colour
                statusRows.append(["word": word, "actual_builder_ink_rgba": channels(colour),
                    "body_ground_from_actual_decoration_rgba": channels(bodyGround),
                    "ground_basis": "actual builder BubbleDecoration + production softAgentAlpha; least favourable gradient composite where present",
                    "contrast_on_body_ground": Double(TranscriptContrast.ratio(colour, bodyGround)),
                    "contrast_on_pane_ground": Double(TranscriptContrast.ratio(colour, pane))])
            }
            rows.append(["identity": id, "actual_header_ink_rgba": channels(ink), "pane_ground_rgba": channels(pane),
                "header_contrast": Double(TranscriptContrast.ratio(ink, pane)), "actual_builder_status_words": statusRows])
        }
        guard let ground = commonGround, rows.count == identities.count else { throw Invalid.document }
        references["disabled"] = disabledReference(on: ground)
        let actual = try finiteCollisions(inks: inks, references: references)
        // Independently supplied equality controls. The production palette and
        // the actual candidate map are never changed by this counterexample.
        var control = inks
        let controlPairs = [("claude", "warning"), ("codex", "disabled")]
        for (identity, reference) in controlPairs { control[identity] = references[reference]! }
        let rejected = try finiteCollisions(inks: control, references: references)
        guard controlPairs.allSatisfy({ rejected.contains($0.0 + "=" + $0.1) }) else { throw Invalid.inputs }
        let comparisonPalette = TranscriptPalette(.init(dark: dark, accent: .systemPurple,
            status: .standard, theme: nil, providerSeeds: providerSeeds))
        let overview = OverviewAppearance(palette: comparisonPalette, level: .vivid)
        let verifiedInk = NSColor(overview.state(.good))
        let solidRows: [[String: Any]] = identities.compactMap { name in
            guard let identity = ProviderIdentityPalette.Identity(rawValue: name),
                  let source = ProviderIdentityPalette.solidSeed(identity, dark: dark, context: providerSeeds) else { return nil }
            let fitted = comparisonPalette.color(comparisonPalette.agent(named: name))
            var row: [String: Any] = ["identity": name, "source_rgba": channels(source), "fitted_text_rgba": channels(fitted),
                    "text_ground_rgba": channels(comparisonPalette.background),
                    "text_contrast": Double(TranscriptContrast.ratio(fitted, comparisonPalette.background)),
                    "ordered_fill_stops_are_separate": name == "gemini"]
            let fill = ProviderIdentityPalette.fill(name, dark: dark, level: .vivid,
                context: providerSeeds, background: comparisonPalette.background)
            switch fill {
            case let .solid(value):
                let color = NSColor(value)
                row["fitted_fill_rgba"] = channels(color)
                row["fill_contrast_on_pane"] = Double(TranscriptContrast.ratio(color, comparisonPalette.background))
            case let .gradient(value):
                row["fitted_fill_stops_rgba"] = value.stops.map { channels(NSColor($0.color)) }
                row["fill_stop_contrasts_on_pane"] = value.stops.map {
                    Double(TranscriptContrast.ratio(NSColor($0.color), comparisonPalette.background))
                }
            case .neutral: break
            }
            return row
        }
        return ["schema_version": 1, "result": "measured", "appearance": dark ? "dark" : "light",
            "claim": "actual owned native tint/layer/raster samples and actual document builder attributes; no assembled window",
            "provider_seed_context": providerSeeds.rawValue,
            "effective_provider_seeds": ProviderHueSampleFixture.seeds(context: providerSeeds),
            "gemini_gradient_stops": DesignTokens.ProviderGradient.Gemini.stopHexes,
            "gemini_production_identity": "smooth left-to-right gradient; Google blue only on single-ink surfaces",
            "actual_native_rows": try native(dark: dark, ground: ground, providerSeeds: providerSeeds), "actual_document_rows": rows,
            "candidate_collisions": actual, "independent_control_collisions": rejected,
            "comparison_policy": "finite provider/reference pairs; equality of rounded8-bit sRGB channels only, not perceptual certification",
            "reference_rgba": references.mapValues(channels),
            "single_ink_fallback_measurements": solidRows,
            "additional_reference_inks": [
                "verified_chart_rgba": channels(verifiedInk),
                "verified_chart_ground_rgba": channels(overview.card),
                "verified_chart_contrast": Double(TranscriptContrast.ratio(verifiedInk, overview.card)),
                "verified_chart_source": "OverviewRunsCard.color(.verified) delegates to OverviewAppearance.state(.good)",
                "app_accent_source_rgba": channels(.systemPurple),
                "app_accent_fitted_text_rgba": channels(comparisonPalette.color(.you)),
                "app_accent_ground_rgba": channels(comparisonPalette.background),
                "app_accent_policy": "explicit purple fixture; no owner preference read or current-owner-accent claim"
            ],
            "native_badge_policy": "shared IconStatusBadgeSignal and NativeIconStatusColours; standard status palette; actual fill recorded",
            "native_badge_status_hues_qualified": false]
    }
}


/// Pure finite output registration. No actor annotation: source/inventory
/// tests can read names without calling the MainActor renderer.
enum ProviderHueFinalMatrixCatalog {
    struct Entry { let name: String; let width: Int; let height: Int }
    static var entries: [Entry] {
        var result: [Entry] = []
        for level in ChatColourLevel.allCases {
            for theme in ["light", "dark"] {
                for look in ["conversation", "page", "console"] {
                    result.append(Entry(name: "provider-final-doc-\(look)-\(level.rawValue)-\(theme).png", width: 980, height: 760))
                }
                result.append(Entry(name: "provider-final-usage-\(level.rawValue)-\(theme).png", width: 1120, height: 520))
            }
        }
        return result
    }
    static var names: [String] { entries.map(\.name) }
}

extension Snapshot {
    /// Opt-in DEBUG components, never a generic live screen/window route.
    static func renderProviderHueFinalMatrix(into dir: String) {
        let priorTheme = ThemeStore.verificationOverride
        let priorDefaults = TestPrefsOverride.active
        ThemeStore.verificationOverride = nil
        defer { ThemeStore.verificationOverride = priorTheme; TestPrefsOverride.active = priorDefaults }
        let seeds = ProviderHueSampleFixture.seeds(context: .production)
        // Independent receiving contract, not another production hue table.
        guard seeds == ["claude": ["light": "9F5034", "dark": "D89573"],
                        "codex": ["light": "10A37F", "dark": "10A37F"],
                        "gemini": ["light": "4285F4", "dark": "4285F4"],
                        "antigravity": ["light": "537FC4", "dark": "537FC4"],
                        "copilot": ["light": "8534F3", "dark": "8534F3"],
                        "other": ["light": "untinted", "dark": "untinted"]] else {
            FileHandle.standardError.write(Data("PROVIDER_HUE_MATRIX_REFUSED: compiled seeds do not match settled provider contract and Google-blue single-ink fallback\n".utf8))
            return
        }
        for level in ChatColourLevel.allCases {
            for preset in [ChatStylePreset.conversation, .page, .console] {
                let suite = "provider-hue-final-doc-" + UUID().uuidString
                guard let defaults = ScratchDefaults(suiteName: suite) else { return }
                defer { defaults.removePersistentDomain(forName: suite) }
                // All writes are outside body/native update, in a private suite.
                preset.apply(to: defaults)
                defaults.set(level.rawValue, forKey: TranscriptLookPrefs.colourKey)
                defaults.set("standard", forKey: StatusPalette.styleKey)
                defaults.set("purple", forKey: ThemePrefs.accentKey)
                TestPrefsOverride.active = defaults
                for dark in [false, true] {
                    shot("provider-final-doc-\(preset.rawValue)-\(level.rawValue)-\(dark ? "dark" : "light")",
                         into: dir, size: CGSize(width: 980, height: 760)) {
                        ProviderHueFinalDocumentSheet(preset: preset, level: level, dark: dark)
                            .defaultAppStorage(defaults)
                            .preferredColorScheme(dark ? .dark : .light)
                    }
                }
                TestPrefsOverride.active = priorDefaults
            }
            let suite = "provider-hue-final-usage-" + UUID().uuidString
            guard let defaults = ScratchDefaults(suiteName: suite) else { return }
            defer { defaults.removePersistentDomain(forName: suite) }
            ChatStylePreset.conversation.apply(to: defaults)
            defaults.set(level.rawValue, forKey: TranscriptLookPrefs.colourKey)
            defaults.set("standard", forKey: StatusPalette.styleKey)
            TestPrefsOverride.active = defaults
            for dark in [false, true] {
                shot("provider-final-usage-\(level.rawValue)-\(dark ? "dark" : "light")",
                     into: dir, size: CGSize(width: 1120, height: 520)) {
                    ProviderHueFinalUsageSheet(level: level, dark: dark)
                        .defaultAppStorage(defaults)
                        .preferredColorScheme(dark ? .dark : .light)
                }
            }
            TestPrefsOverride.active = priorDefaults
        }
        let fixture: [[String: Any]] = ProviderHueSampleFixture.messages.map {
            ["id": $0.id.uuidString, "role": $0.role, "timestamp": $0.timestamp.timeIntervalSince1970,
             "text_sha256": SHA256.hash(data: Data($0.text.utf8)).map { String(format: "%02x", $0) }.joined()]
        }
        let deliveredDocumentLevels: [[String: String]] = ChatColourLevel.allCases.flatMap { level in
            [ChatStylePreset.conversation, .page, .console].map { preset in
                ["preset": preset.rawValue, "requested_level": level.rawValue,
                 "delivered_level": ProviderHueFinalDocumentFixture.look(preset: preset, level: level).colour.rawValue]
            }
        }
        let data: [String: Any] = [
            "schema_version": 1, "result": "registered_inputs_only_not_a_render_verdict", "candidate": "production_gemini_gradient_blue_fallback",
            "compiled_provider_seeds": seeds, "fixture_messages": fixture,
            "document_level_delivery": deliveredDocumentLevels,
            "off_document_policy": "Legacy typed renderer input only; selectable chat levels are Calm, Balanced and Vivid. Stored Off still normalizes to the chat default.",
            "fixture_ids_are_synthetic_not_history_source_proof": true,
            "images": ProviderHueFinalMatrixCatalog.entries.map { ["name": $0.name, "logical_width": $0.width, "logical_height": $0.height] },
            "reuse": "56 badge-sidebar/badge-tabs component images from the SAME source/binary, captured separately",
            "native_status_prerequisite": "shared standard status rule and actual native receiving cohort green; old purple dots are not accepted",
            "usage_graph_policy": "Off is monochrome; Gemini fills and SwiftUI labels use the continuous left-to-right blue-red-yellow-green gradient. Text fits at 4.6:1, marks at 3:1 on their actual known grounds.",
            "single_ink_fallbacks": ["attributed transcript text", "1px timeline hairlines", "system-menu single ink"],
            "decorative_wash_policy": "Translucent card washes keep existing low alpha; their final contrast is not claimed as a 3:1 identity mark. Opaque rails fit against their composite grounds.",
            "gradient_direction": "left-to-right on every surface, including each narrow rail's own bounds",
            "readout_ground": "Gemini hover labels use the same explicit provider host ground within the unchanged panel bounds; other readouts retain regularMaterial",
            "claim": "Actual synthetic component renderers; not an assembled window, provider verification or visual acceptance",
        ]
        do {
            let encoded = try JSONSerialization.data(withJSONObject: data, options: [.sortedKeys])
            let file = URL(fileURLWithPath: dir).appendingPathComponent("provider-final-matrix-inputs.json")
            try encoded.write(to: file, options: .withoutOverwriting)
            try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: file.path)
        } catch {
            FileHandle.standardError.write(Data("PROVIDER_HUE_MATRIX_RECEIPT_FAILED: \(error)\n".utf8))
        }
    }
}

/// Pure DEBUG fixture input. Stored chat preferences still use ChatColourLevel.parse.
enum ProviderHueFinalDocumentFixture {
    static func look(preset: ChatStylePreset, level: ChatColourLevel) -> TranscriptLookPrefs.Values {
        let values = preset.values
        var look = TranscriptLookPrefs.Values(familyRaw: "", lineSpacingRaw: values.lineSpacing, wrapCode: false, densityRaw: values.density,
            userFillRaw: values.userFill, agentFillRaw: values.agentFill, measure: values.measure,
            columnRaw: values.column, colourRaw: level.rawValue)
        // Off is a legacy typed renderer input, not a selectable stored chat level.
        look.colour = level
        return look
    }
}

private struct ProviderHueFinalDocumentSheet: View {
    let preset: ChatStylePreset
    let level: ChatColourLevel
    let dark: Bool
    private var look: TranscriptLookPrefs.Values {
        ProviderHueFinalDocumentFixture.look(preset: preset, level: level)
    }
    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text("Actual \(preset.name) document · delivered \(look.colour.label) · \(dark ? "dark" : "light")").font(.headline)
            Text("\(ChatAgentPrefs.label("claude")) sender and \(ChatAgentPrefs.label("codex")) fixture note. Fixed synthetic IDs and text; no provider usage or assembled-window claim.")
                .font(.caption).foregroundStyle(.secondary)
            if level == .off {
                Text("Off: legacy typed renderer input, not a selectable chat level.")
                    .font(.caption).foregroundStyle(.secondary)
            }
            TranscriptDocView(messages: ProviderHueSampleFixture.messages,
                fontSizeName: preset.values.size, fontDesignName: preset.values.design, newMarker: nil,
                bubbleColorName: preset.values.color)
                .environment(\.chatAgentName, ChatAgentPrefs.label("claude"))
                .environment(\.transcriptLook, look)
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        }
        .padding(24).frame(width: 980, height: 760, alignment: .topLeading)
        .background(Color(nsColor: TranscriptPalette(.init(dark: dark, accent: .systemPurple, status: .standard, theme: nil)).background))
    }
}

private struct ProviderHueFinalUsageSheet: View {
    let level: ChatColourLevel
    let dark: Bool
    private let agents = ProviderHueMeasurement.identities
    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text("Actual Usage and Session Graph · selected level \(level.rawValue.capitalized) · \(dark ? "dark" : "light")").font(.headline)
            Text("Off is monochrome. Other levels share provider fills; Gemini uses the ordered four-colour gradient.")
                .font(.caption).foregroundStyle(.secondary)
            UsageLegend(agents: agents)
            HStack(alignment: .top, spacing: 24) {
                UsageBarChart(days: ProviderHueSampleFixture.days, agents: agents).frame(height: 230)
                UsageReadout(day: ProviderHueSampleFixture.days[1], agents: agents)
            }
            Text("Actual source badges · fictional accounts").font(.subheadline)
            HStack(spacing: 16) {
                ForEach(agents, id: \.self) { id in
                    SessionGraphSourceBadge(source: id, account: id == "claude" ? "fixture" : "default")
                }
            }
            Text("Fictional numbers and component fixtures. No provider usage or assembled-window claim.")
                .font(.caption).foregroundStyle(.secondary)
            Spacer(minLength: 0)
        }
        .padding(24).frame(width: 1120, height: 520, alignment: .topLeading)
        .background(Color(nsColor: TranscriptPalette(.init(dark: dark, accent: .systemPurple, status: .standard, theme: nil)).background))
        .environment(\.transcriptLook, ProviderIdentityPalette.look(level: level))
        .environment(\.transcriptPalette, TranscriptPalette(.init(dark: dark, accent: .systemPurple, status: .standard, theme: nil)))
    }
}

#endif
