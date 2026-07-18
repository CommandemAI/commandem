import SwiftUI

// PolicySettingsPane: the app's editor for the FLEET POLICY -- the editable
// never / ask-first / allowed command rules the Go core enforces on every
// agent run. A pure VIEW per the shell doctrine: it renders `commandem policy
// --json` and mutates via `commandem policy add|rm`; no policy logic lives
// Swift-side. Doctrine (user decision, recorded): every tier is editable
// including the shipped floor -- the invariant is DISCLOSURE, so lifts are the
// LOUDEST thing on this screen.

// --- wire model (decodes `commandem policy --json`) --------------------------

struct PolicyRule: Decodable, Equatable, Identifiable {
    let entry: String
    let tier: String
    let source: String
    var id: String { tier + "|" + entry }

    // FriendlyName mirror (display only; the Go side owns the mapping).
    var friendly: String {
        if entry.hasPrefix("Bash(") && entry.hasSuffix(":*)") {
            return String(entry.dropFirst("Bash(".count).dropLast(":*)".count))
        }
        return entry
    }
}

struct PolicyEffective: Decodable, Equatable {
    var deny: [PolicyRule]
    var ask: [PolicyRule]
    var allow: [PolicyRule]
    var lifts: [PolicyRule]

    // Go marshals nil slices as JSON null: tolerate absent/null arrays.
    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        deny = (try? c.decode([PolicyRule].self, forKey: .deny)) ?? []
        ask = (try? c.decode([PolicyRule].self, forKey: .ask)) ?? []
        allow = (try? c.decode([PolicyRule].self, forKey: .allow)) ?? []
        lifts = (try? c.decode([PolicyRule].self, forKey: .lifts)) ?? []
    }

    init(deny: [PolicyRule] = [], ask: [PolicyRule] = [],
         allow: [PolicyRule] = [], lifts: [PolicyRule] = []) {
        self.deny = deny; self.ask = ask; self.allow = allow; self.lifts = lifts
    }

    enum CodingKeys: String, CodingKey { case deny, ask, allow, lifts }
}

struct PolicyEnvelope: Decodable {
    let globalPath: String?
    let effective: PolicyEffective
    enum CodingKeys: String, CodingKey {
        case globalPath = "global_path"
        case effective
    }
}

// --- the editor sheet --------------------------------------------------------

struct PolicyEditorSheet: View {
    let commandemPath: String?
    @Environment(\.dismiss) private var dismiss

    @State private var eff = PolicyEffective()
    @State private var loading = true
    @State private var status = ""
    @State private var statusIsError = false
    @State private var newPattern = ""
    @State private var newTier = "deny"
    // The floor entry a "Lift…" tap is asking to permit (drives the confirm).
    @State private var liftCandidate: PolicyRule?

    // Snapshot-harness seam: a fixture skips the live load.
    private let fixture: Bool
    init(commandemPath: String?) {
        self.commandemPath = commandemPath
        self.fixture = false
    }
    init(fixture eff: PolicyEffective) {
        self.commandemPath = nil
        self.fixture = true
        _eff = State(initialValue: eff)
        _loading = State(initialValue: false)
    }

    var body: some View {
        VStack(spacing: 0) {
            HStack {
                Label("Agent policy", systemImage: "shield.lefthalf.filled")
                    .font(.headline)
                Spacer()
                Button("Done") { dismiss() }.keyboardShortcut(.cancelAction)
            }
            .padding()
            Divider()

            if loading {
                ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                List {
                    if !eff.lifts.isEmpty {
                        Section {
                            ForEach(eff.lifts) { r in
                                PolicyLiftRow(rule: r) { restore(r) }
                                    .equatable()
                            }
                        } header: {
                            Label("Floor lifts -- these commands are PERMITTED in agent runs",
                                  systemImage: "exclamationmark.triangle.fill")
                                .foregroundStyle(StatusPalette.warn)
                        } footer: {
                            Text("Each lift is disclosed on stderr at every run start. Restore returns the entry to the deny wall.")
                                .font(.caption2).foregroundStyle(.secondary)
                        }
                    }

                    tierSection("Never (deny)",
                                subtitle: "Blocked in every run. Floor entries can be lifted; your own entries can be removed.",
                                rules: eff.deny, tier: "deny")
                    tierSection("Ask first",
                                subtitle: "Prompts you in interactive chat -- even in Full auto. Unattended runs deny these.",
                                rules: eff.ask, tier: "ask")
                    tierSection("Explicitly allowed",
                                subtitle: "Overrides an ask rule for a specific command.",
                                rules: eff.allow, tier: "allow")
                }
                .listStyle(.inset)

                Divider()
                HStack(spacing: 8) {
                    Picker("", selection: $newTier) {
                        Text("deny").tag("deny")
                        Text("ask").tag("ask")
                        Text("allow").tag("allow")
                    }
                    .pickerStyle(.segmented)
                    .frame(width: 190)
                    TextField("command prefix, e.g.  docker push", text: $newPattern)
                        .textFieldStyle(.roundedBorder)
                        .onSubmit { addRule() }
                    Button("Add") { addRule() }
                        .disabled(newPattern.trimmingCharacters(in: .whitespaces).isEmpty)
                }
                .padding(Space.md)
            }

            if !status.isEmpty {
                Divider()
                Text(status).font(.caption)
                    .foregroundStyle(statusIsError ? StatusPalette.bad : .secondary)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, Space.md).padding(.vertical, 6)
            }
        }
        .frame(minWidth: 560, idealWidth: 620, minHeight: 480, idealHeight: 560)
        .task { if !fixture { await load() } }
        .confirmationDialog(
            "Permit \"\(liftCandidate?.friendly ?? "")\" in agent runs?",
            isPresented: Binding(get: { liftCandidate != nil },
                                 set: { if !$0 { liftCandidate = nil } }),
            titleVisibility: .visible
        ) {
            Button("Lift the floor for this command", role: .destructive) {
                if let r = liftCandidate { lift(r) }
                liftCandidate = nil
            }
            Button("Cancel", role: .cancel) { liftCandidate = nil }
        } message: {
            Text("Agents will be able to run it unattended. The lift is written to policy.toml (unsafe_allow) and disclosed at every run start -- never silent.")
        }
    }

    @ViewBuilder
    private func tierSection(_ title: String, subtitle: String,
                             rules: [PolicyRule], tier: String) -> some View {
        Section {
            if rules.isEmpty {
                Text("none").font(.caption).foregroundStyle(.tertiary)
            }
            ForEach(rules) { r in
                PolicyRuleRow(rule: r,
                              onRemove: r.source == "floor" ? nil : { remove(r, tier: tier) },
                              onLift: r.source == "floor" ? { liftCandidate = r } : nil)
                    .equatable()
            }
        } header: {
            VStack(alignment: .leading, spacing: 2) {
                Text(title)
                Text(subtitle).font(.caption2).foregroundStyle(.secondary)
                    .textCase(nil)
            }
        }
    }

    // --- mutations (all through the CLI; reload after) -----------------------

    private func run(_ args: [String], then note: String) {
        Task {
            let r = await CommandemExec.capture(commandemPath: commandemPath, args)
            if r.ok {
                status = note
                statusIsError = false
            } else {
                status = r.stderr.isEmpty ? r.output : r.stderr
                statusIsError = true
            }
            await load()
        }
    }

    private func addRule() {
        let p = newPattern.trimmingCharacters(in: .whitespaces)
        guard !p.isEmpty else { return }
        newPattern = ""
        run(["policy", "add", newTier, p], then: "Added \(p) to \(newTier).")
    }

    private func remove(_ r: PolicyRule, tier: String) {
        run(["policy", "rm", tier, r.friendly], then: "Removed \(r.friendly) from \(tier).")
    }

    private func lift(_ r: PolicyRule) {
        run(["policy", "add", "unsafe-allow", r.friendly],
            then: "Floor lifted for \(r.friendly) -- disclosed at every run start.")
    }

    private func restore(_ r: PolicyRule) {
        run(["policy", "rm", "unsafe-allow", r.friendly],
            then: "\(r.friendly) restored to the deny wall.")
    }

    private func load() async {
        guard !fixture else { return }
        let r = await CommandemExec.capture(commandemPath: commandemPath, ["policy", "--json"])
        loading = false
        guard r.ok, let data = r.output.data(using: .utf8),
              let env = try? JSONDecoder().decode(PolicyEnvelope.self, from: data) else {
            status = "Could not load the policy (\(r.stderr.isEmpty ? "bad JSON" : r.stderr))."
            statusIsError = true
            return
        }
        eff = env.effective
    }
}

// --- rows (Equatable child structs per the render doctrine; closures excluded)

struct PolicyRuleRow: View, Equatable {
    let rule: PolicyRule
    var onRemove: (() -> Void)?
    var onLift: (() -> Void)?

    static func == (a: Self, b: Self) -> Bool { a.rule == b.rule }

    var body: some View {
        HStack(spacing: 8) {
            Text(rule.friendly)
                .font(.system(.body, design: .monospaced))
            SourceChip(source: rule.source)
            Spacer()
            if let onLift {
                Button("Lift…", action: onLift)
                    .buttonStyle(.borderless)
                    .font(.caption)
                    .foregroundStyle(StatusPalette.warn)
                    .help("Permit this floor command in agent runs (disclosed, never silent)")
            }
            if let onRemove {
                Button(action: onRemove) { Image(systemName: "xmark.circle.fill") }
                    .buttonStyle(.borderless)
                    .foregroundStyle(.secondary)
                    .help("Remove this rule")
            }
        }
    }
}

struct PolicyLiftRow: View, Equatable {
    let rule: PolicyRule
    var onRestore: (() -> Void)?

    static func == (a: Self, b: Self) -> Bool { a.rule == b.rule }

    var body: some View {
        HStack(spacing: 8) {
            Image(systemName: "lock.open.fill").foregroundStyle(StatusPalette.warn)
            Text(rule.friendly).font(.system(.body, design: .monospaced))
            SourceChip(source: rule.source)
            Spacer()
            if let onRestore {
                Button("Restore", action: onRestore)
                    .buttonStyle(.bordered)
                    .font(.caption)
            }
        }
    }
}

struct SourceChip: View {
    let source: String
    var body: some View {
        Text(source)
            .font(.caption2)
            .padding(.horizontal, 6).padding(.vertical, 1)
            .background(Color.secondary.opacity(0.12), in: Capsule())
            .foregroundStyle(.secondary)
    }
}
