import AppKit

/// Native menu content constructed only when its DeferredMenu is opened.
/// The discrete levels are the existing provider-specific setting values;
/// creating or displaying this control never changes the pane's binding.
@MainActor
final class ComposerEffortSliderView: NSView {
    let levels: [String]
    let slider: NSSlider
    let valueLabel: NSTextField
    private let agent: String
    private var committedValue: String
    private let readCurrentValue: (() -> String)?
    private let onCommit: (String) -> Void
    private var tickLabels: [NSTextField] = []
    private var tickLabelSizes: [NSSize] = []
    private var tickRail: NSView?
    private var layoutStack: NSStackView?

    static func admittedLevels(agent: String, levels: [String]? = nil) -> [String] {
        let vocabulary = ChatEffortPrefs.all(for: agent)
        var result = ["default"]
        for value in levels ?? vocabulary where value != "default" && vocabulary.contains(value) {
            if !result.contains(value) { result.append(value) }
        }
        return result
    }

    static func supports(agent: String, levels: [String]? = nil) -> Bool {
        admittedLevels(agent: agent, levels: levels).count > 1
    }

    static func label(_ value: String, agent: String) -> String {
        switch value {
        case "default": return "Provider default"
        case "minimal": return "Minimal"
        case "xhigh": return "Extra high"
        case "max": return "Max"
        case "ultra": return "Ultra"
        default: return ChatEffortPrefs.label(value)
        }
    }

    private static func tickLabel(_ value: String) -> String {
        switch value {
        case "default": return "Default"
        case "minimal": return "Min"
        case "medium": return "Med"
        case "xhigh": return "XHigh"
        case "max": return "Max"
        default: return value.prefix(1).uppercased() + value.dropFirst()
        }
    }

    init(agent: String, selected: String, readCurrentValue: (() -> String)? = nil,
         levels: [String]? = nil, onCommit: @escaping (String) -> Void) {
        self.agent = agent
        let supportedLevels = Self.admittedLevels(agent: agent, levels: levels)
        self.levels = supportedLevels
        committedValue = selected
        self.readCurrentValue = readCurrentValue
        self.onCommit = onCommit
        let index = supportedLevels.firstIndex(of: selected) ?? 0
        let nativeSlider = ComposerEffortNativeSlider(value: Double(index), minValue: 0,
            maxValue: Double(max(1, supportedLevels.count - 1)), target: nil, action: nil)
        nativeSlider.names = supportedLevels.map { Self.label($0, agent: agent) }
        slider = nativeSlider
        valueLabel = NSTextField(labelWithString: Self.label(selected, agent: agent))
        super.init(frame: NSRect(x: 0, y: 0, width: 320, height: 86))
        autoresizingMask = [.width]

        let title = NSTextField(labelWithString: "Reasoning effort")
        title.font = .systemFont(ofSize: 11, weight: .medium)
        valueLabel.font = .systemFont(ofSize: 11)
        valueLabel.textColor = .secondaryLabelColor
        valueLabel.setContentHuggingPriority(.required, for: .horizontal)
        let heading = NSStackView(views: [title, NSView(), valueLabel])
        heading.orientation = .horizontal
        heading.alignment = .centerY

        slider.numberOfTickMarks = supportedLevels.count
        slider.allowsTickMarkValuesOnly = true
        slider.tickMarkPosition = .below
        // Native mouse tracking sends the action on release. Keyboard and
        // accessibility adjustments keep their normal NSSlider action path.
        slider.isContinuous = false
        slider.controlSize = .small
        slider.target = self
        slider.action = #selector(commitSelection(_:))
        slider.setAccessibilityLabel("Reasoning effort")
        slider.setAccessibilityHelp("Choose a supported reasoning level. Changes apply when the adjustment finishes.")
        slider.isEnabled = supportedLevels.count > 1
        slider.isHidden = supportedLevels.count <= 1
        slider.identifier = NSUserInterfaceItemIdentifier("composer.reasoning.slider")

        let labels = supportedLevels.map { value -> NSTextField in
            let field = NSTextField(labelWithString: Self.tickLabel(value))
            field.font = .systemFont(ofSize: 9)
            field.textColor = .secondaryLabelColor
            field.alignment = .center
            field.setAccessibilityElement(false)
            return field
        }
        tickLabels = labels
        tickLabelSizes = labels.map {
            NSSize(width: ceil(max(0, $0.intrinsicContentSize.width)) + 4,
                   height: ceil(max(12, $0.intrinsicContentSize.height)))
        }
        // Keep the heading's 14pt inset, but give endpoint captions their own
        // measured half-width plus 6pt of outer breathing room. The native cell
        // still determines all tick locations; these are not guessed columns.
        let leadingInset = max(0, (tickLabelSizes.first?.width ?? 0) / 2 + 6 - 14)
        let trailingInset = max(0, (tickLabelSizes.last?.width ?? 0) / 2 + 6 - 14)
        let sliderRail = NSView()
        slider.translatesAutoresizingMaskIntoConstraints = false
        sliderRail.addSubview(slider)
        NSLayoutConstraint.activate([
            slider.leadingAnchor.constraint(equalTo: sliderRail.leadingAnchor, constant: leadingInset),
            slider.trailingAnchor.constraint(equalTo: sliderRail.trailingAnchor, constant: -trailingInset),
            slider.centerYAnchor.constraint(equalTo: sliderRail.centerYAnchor),
            sliderRail.heightAnchor.constraint(equalToConstant: 22),
        ])
        // Labels are children of the whole custom view so endpoint text can
        // occupy its natural width instead of clipping in the inset rail.
        let labelsRail = NSView()
        labelsRail.heightAnchor.constraint(equalToConstant: tickLabelSizes.map(\.height).max() ?? 12).isActive = true
        tickRail = labelsRail
        let stack = NSStackView(views: [heading, sliderRail, labelsRail])
        layoutStack = stack
        stack.orientation = .vertical
        stack.alignment = .width
        stack.spacing = 4
        stack.translatesAutoresizingMaskIntoConstraints = false
        addSubview(stack)
        labels.forEach { addSubview($0) }
        NSLayoutConstraint.activate([
            stack.leadingAnchor.constraint(equalTo: leadingAnchor, constant: 14),
            stack.trailingAnchor.constraint(equalTo: trailingAnchor, constant: -14),
            stack.topAnchor.constraint(equalTo: topAnchor, constant: 10),
            stack.bottomAnchor.constraint(equalTo: bottomAnchor, constant: -10),
            slider.heightAnchor.constraint(equalToConstant: 22),
        ])
    }

    required init?(coder: NSCoder) { fatalError("init(coder:) has not been implemented") }

    override var intrinsicContentSize: NSSize { NSSize(width: 320, height: 86) }

    override func layout() {
        super.layout()
        // The custom view exists only while its lazy native menu is open.
        // Settle our owned stack before measuring its actual native cell.
        layoutStack?.layoutSubtreeIfNeeded()
        guard let tickRail, slider.numberOfTickMarks == tickLabels.count,
              let cell = slider.cell as? NSSliderCell else { return }
        let labelBand = tickRail.convert(tickRail.bounds, to: self)
        for (index, label) in tickLabels.enumerated() {
            let nativeTick = cell.rectOfTickMark(at: index)
            let tick = slider.convert(nativeTick, to: self)
            let size = tickLabelSizes[index]
            label.frame = NSRect(x: tick.midX - size.width / 2,
                                 y: labelBand.midY - size.height / 2,
                                 width: size.width, height: size.height)
        }
    }

    @objc private func commitSelection(_ sender: NSSlider) {
        let index = min(max(Int(sender.doubleValue.rounded()), 0), levels.count - 1)
        sender.doubleValue = Double(index)
        let value = levels[index]
        valueLabel.stringValue = Self.label(value, agent: agent)
        let currentValue = readCurrentValue?() ?? committedValue
        committedValue = value
        guard value != currentValue else { return }
        onCommit(value)
        syncRadioRows(to: readCurrentValue?() ?? value)
    }

    static let rowIdentifierPrefix = "composer.effort.row."

    /// The radio rows under the slider were ticked when the menu was built, and
    /// the menu stays open across a commit. Re-tick them once, on commit only.
    private func syncRadioRows(to current: String) {
        guard let siblings = enclosingMenuItem?.menu?.items else { return }
        let shown = current.isEmpty ? "default" : current
        for item in siblings {
            guard let id = item.identifier?.rawValue, id.hasPrefix(Self.rowIdentifierPrefix) else { continue }
            item.state = id == Self.rowIdentifierPrefix + shown ? .on : .off
        }
    }
}

/// Keep native slider keyboard/AX behavior and add the semantic level name
/// rather than presenting its internal zero-based position as the meaning.
@MainActor
private final class ComposerEffortNativeSlider: NSSlider {
    var names: [String] = []
    override func accessibilityValueDescription() -> String? {
        guard !names.isEmpty else { return nil }
        let index = min(max(Int(doubleValue.rounded()), 0), names.count - 1)
        return names[index]
    }
}
