import SwiftUI

// PolicySettingsPane: the app's editor for the FLEET POLICY -- the editable
// never / ask-first / allowed command rules the Go core enforces on every agent
// run. Redesigned around COMMANDS (grouped by what they do, each with a
// plain-English description + an inline Deny/Ask/Allow control), NOT tiers: the
// old tier-list forced remove-then-re-add to move a command and gave no hint
// what "git push"/"nc"/"twine" even do. A pure VIEW per the shell doctrine: it
// renders `commandem policy --json` and mutates via `commandem policy add|rm`;
// no policy logic lives Swift-side. Doctrine unchanged (user decision): the
// floor is editable, and lifting a floor command to Allow is DISCLOSED -- a
// confirm, written to unsafe_allow, and named on stderr at every run start.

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
    var floorMode: String = ""

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        deny = (try? c.decode([PolicyRule].self, forKey: .deny)) ?? []
        ask = (try? c.decode([PolicyRule].self, forKey: .ask)) ?? []
        allow = (try? c.decode([PolicyRule].self, forKey: .allow)) ?? []
        lifts = (try? c.decode([PolicyRule].self, forKey: .lifts)) ?? []
        floorMode = (try? c.decode(String.self, forKey: .floorMode)) ?? ""
    }
    init(deny: [PolicyRule] = [], ask: [PolicyRule] = [],
         allow: [PolicyRule] = [], lifts: [PolicyRule] = []) {
        self.deny = deny; self.ask = ask; self.allow = allow; self.lifts = lifts
    }
    enum CodingKeys: String, CodingKey { case deny, ask, allow, lifts
        case floorMode = "floor_mode"
    }
}

struct PolicyEnvelope: Decodable {
    let globalPath: String?
    let effective: PolicyEffective
    enum CodingKeys: String, CodingKey {
        case globalPath = "global_path"
        case effective
    }
}

// --- command catalog: category + plain-English description for the gated set -

enum PolicyTier: String { case deny, ask, allow }

struct PolicyCommandInfo: Identifiable {
    let pattern: String   // friendly form the CLI takes, e.g. "git push"
    let title: String     // display label
    let desc: String      // what it does + why it's gated
    // Mirrors policy.HardFloor() (Go): entries that IGNORE unsafe_allow --
    // never liftable, by any source. The UI must say so instead of offering
    // Allow/Ask choices that silently do nothing (the "Set all did nothing"
    // report: bulk lifts were written, recorded as refused, and the reload
    // showed no change with no explanation).
    var hardFloor = false
    var id: String { pattern }
}

struct PolicyCategory: Identifiable {
    let id: String
    let title: String
    let subtitle: String
    let commands: [PolicyCommandInfo]
}

// Mirrors internal/policy DefaultFloor(), grouped by what the command DOES.
// Keep in sync when the floor changes (a Go test lists the floor; this is the
// human-facing gloss).
let policyCatalog: [PolicyCategory] = [
    PolicyCategory(id: "net", title: "Network & egress",
                   subtitle: "Reach the internet or other hosts, the exfiltration surface.",
                   commands: [
                       .init(pattern: "curl", title: "curl", desc: "Fetch or send data over HTTP(S). Can upload files or secrets anywhere."),
                       .init(pattern: "wget", title: "wget", desc: "Download files from the network."),
                       .init(pattern: "ssh", title: "ssh", desc: "Open a shell or run commands on a remote host.", hardFloor: true),
                       .init(pattern: "scp", title: "scp", desc: "Copy files to/from a remote host over SSH.", hardFloor: true),
                       .init(pattern: "sftp", title: "sftp", desc: "Transfer files to/from a remote host.", hardFloor: true),
                       .init(pattern: "rsync", title: "rsync", desc: "Sync files to/from a remote host.", hardFloor: true),
                       .init(pattern: "nc", title: "nc (netcat)", desc: "Raw network connections used for reverse shells or data exfiltration.", hardFloor: true),
                       .init(pattern: "ncat", title: "ncat", desc: "A netcat variant for raw network connections.", hardFloor: true),
                       .init(pattern: "telnet", title: "telnet", desc: "Raw TCP connections to a remote host.", hardFloor: true),
                       .init(pattern: "WebFetch", title: "WebFetch", desc: "Claude's built-in web-fetch tool."),
                   ]),
    PolicyCategory(id: "git", title: "Git history & remotes",
                   subtitle: "Publish code or rewrite history. Changes are hard to undo once pushed.",
                   commands: [
                       .init(pattern: "git push", title: "git push", desc: "Publish commits to a remote. Can overwrite remote history."),
                       .init(pattern: "git reset", title: "git reset", desc: "Move HEAD or unstage changes. Can discard local commits.", hardFloor: true),
                       .init(pattern: "git rebase", title: "git rebase", desc: "Rewrite commit history.", hardFloor: true),
                       .init(pattern: "git filter-repo", title: "git filter-repo", desc: "Rewrite the ENTIRE repo history.", hardFloor: true),
                       .init(pattern: "git filter-branch", title: "git filter-branch", desc: "Rewrite entire repo history (legacy).", hardFloor: true),
                       .init(pattern: "git remote", title: "git remote", desc: "Change remote URLs. Can redirect where code is pushed.", hardFloor: true),
                       .init(pattern: "git tag", title: "git tag", desc: "Create or delete tags. Can move release pointers.", hardFloor: true),
                       .init(pattern: "gh", title: "gh (GitHub CLI)", desc: "GitHub CLI for pull requests, releases, and repository and settings changes."),
                   ]),
    PolicyCategory(id: "pub", title: "Package publishing",
                   subtitle: "Release a package to a public registry. This is irreversible.",
                   commands: [
                       .init(pattern: "npm publish", title: "npm publish", desc: "Publish a package to npm.", hardFloor: true),
                       .init(pattern: "pnpm publish", title: "pnpm publish", desc: "Publish an npm package (pnpm).", hardFloor: true),
                       .init(pattern: "yarn publish", title: "yarn publish", desc: "Publish an npm package (yarn).", hardFloor: true),
                       .init(pattern: "twine", title: "twine", desc: "Publish a Python package to PyPI.", hardFloor: true),
                       .init(pattern: "cargo publish", title: "cargo publish", desc: "Publish a Rust crate to crates.io.", hardFloor: true),
                       .init(pattern: "gem push", title: "gem push", desc: "Publish a Ruby gem to RubyGems.", hardFloor: true),
                   ]),
    PolicyCategory(id: "cloud", title: "Cloud CLIs",
                   subtitle: "Create, destroy, or bill cloud resources.",
                   commands: [
                       .init(pattern: "aws", title: "aws", desc: "AWS CLI to create or destroy resources and incur costs.", hardFloor: true),
                       .init(pattern: "gcloud", title: "gcloud", desc: "Google Cloud CLI.", hardFloor: true),
                       .init(pattern: "az", title: "az", desc: "Azure CLI.", hardFloor: true),
                   ]),
    PolicyCategory(id: "agents", title: "Nested agents",
                   subtitle: "An unattended run must not respawn a bare agent (it would inherit none of this run's wall).",
                   commands: [
                       .init(pattern: "claude", title: "claude", desc: "Spawn a nested claude that runs outside this run's tool denylist (floor-laundering).", hardFloor: true),
                       .init(pattern: "codex", title: "codex", desc: "Spawn a nested codex agent that runs outside this run's wall.", hardFloor: true),
                       .init(pattern: "gemini", title: "gemini", desc: "Spawn a nested gemini agent that runs outside this run's wall.", hardFloor: true),
                       .init(pattern: "agy", title: "agy (Antigravity)", desc: "Spawn a nested agy agent. It runs outside this run's wall.", hardFloor: true),
                       .init(pattern: "grok", title: "grok", desc: "Spawn a nested grok agent. It runs outside this run's wall.", hardFloor: true),
                       .init(pattern: "goose", title: "goose", desc: "Spawn a nested goose agent. It runs outside this run's wall.", hardFloor: true),
                       .init(pattern: "opencode", title: "opencode", desc: "Spawn a nested opencode agent. It runs outside this run's wall.", hardFloor: true),
                       .init(pattern: "cursor-agent", title: "cursor-agent", desc: "Spawn a nested cursor-agent agent. It runs outside this run's wall.", hardFloor: true),
                       .init(pattern: "copilot", title: "copilot", desc: "Spawn a nested copilot agent. It runs outside this run's wall.", hardFloor: true),
                       .init(pattern: "aider", title: "aider", desc: "Spawn a nested aider agent. It runs outside this run's wall.", hardFloor: true),
                   ]),
]

private let catalogPatterns: Set<String> = Set(policyCatalog.flatMap { $0.commands.map(\.pattern) })

// --- the editor sheet --------------------------------------------------------

struct PolicyEditorSheet: View {
    let commandemPath: String?
    @Environment(\.dismiss) private var dismiss

    @State private var eff = PolicyEffective()
    @State private var loading = true
    @State private var status = ""
    @State private var statusIsError = false
    @State private var newPattern = ""
    // Floor command a "→ Allow" or "→ Ask" is asking to lift (drives the
    // confirm). Ask-gating a floor command ALSO lifts the deny (else Go's
    // floor-deny wins and the ask is inert), so both routes confirm the lift;
    // `ask` distinguishes them.
    @State private var liftCandidate: LiftReq?
    @State private var powerModeOn = false
    struct LiftReq: Equatable { let cmd: String; let ask: Bool }
    // Scope: nil = global (ALL projects); else a specific project name whose
    // manifest [policy] table is edited. Threaded through every policy command.
    @State private var scopeProject: String?
    @State private var projectNames: [String] = []
    // Type-to-confirm ONLY the GLOBAL "disable all guardrails" (the big blast
    // radius: every repo at once). Per-project + per-command stay one click.
    @State private var showGlobalDisableConfirm = false
    @State private var confirmDisableText = ""
    // The phrase the user must type to arm the global floor disable.
    private static let disablePhrase = "disable all"

    // The project-pattern suffix appended to every policy command for the
    // current scope ([] for global).
    private var scopeArgs: [String] { scopeProject.map { [$0] } ?? [] }

    // True when EVERY shipped floor command is currently lifted in this scope
    // (the whole guardrail floor is off). Drives the warning banner.
    private var floorFullyLifted: Bool {
        !catalogPatterns.isEmpty
            && catalogPatterns.allSatisfy { p in
                eff.lifts.contains { $0.friendly == p } || eff.allow.contains { $0.friendly == p }
            }
    }

    private let fixture: Bool
    init(commandemPath: String?) { self.commandemPath = commandemPath; self.fixture = false }
    init(fixture eff: PolicyEffective) {
        self.commandemPath = nil; self.fixture = true
        _eff = State(initialValue: eff); _loading = State(initialValue: false)
    }

    // Effective tier for a command: allow (incl. a floor lift) > ask > deny.
    private func tier(for pattern: String) -> PolicyTier {
        // Ask WINS over a lift for display: a floor command that is lifted AND
        // ask-ruled is effectively ask-gated (Go routes it to eff.ask, since a
        // lift removes it from the deny floor and `unsafe_allow` != the allow
        // tier), not allowed. Checking lifts first (the old order) misreported
        // every lift+ask as Allow.
        if eff.ask.contains(where: { $0.friendly == pattern }) { return .ask }
        if eff.allow.contains(where: { $0.friendly == pattern })
            || eff.lifts.contains(where: { $0.friendly == pattern }) { return .allow }
        return .deny
    }

    // Custom rules the user added that aren't in the built-in catalog.
    private var customRules: [PolicyRule] {
        (eff.deny + eff.ask + eff.allow)
            .filter { $0.source != "floor" && !catalogPatterns.contains($0.friendly) }
    }

    var body: some View {
        VStack(spacing: 0) {
            HStack {
                Label("Agent policy", systemImage: "shield.lefthalf.filled").font(.headline)
                Spacer()
                Button("Done") { dismiss() }.keyboardShortcut(.cancelAction)
            }
            .padding()
            // The persona-hardness knob, VISIBLE (owner request): Hard wall
            // (regulated posture; hard-floor lifts refused) vs Disclosed
            // (solo posture; everything liftable, always disclosed).
            HStack(spacing: 8) {
                Text("Floor").font(.callout.weight(.semibold))
                Picker("", selection: Binding(
                    get: { eff.floorMode == "disclosed" ? "disclosed" : "hard" },
                    set: { runSeq([["policy", "floor-mode", $0]],
                                  then: $0 == "disclosed"
                                  ? "Disclosed: everything is liftable; every lift is disclosed at spawn."
                                  : "Hard wall: hard-floor lifts are refused (regulated posture).") }
                )) {
                    Text("Hard wall").tag("hard")
                    Text("Disclosed").tag("disclosed")
                }
                .pickerStyle(.segmented).fixedSize().labelsHidden()
                Text(eff.floorMode == "disclosed"
                     ? "Your machine, your rules. Guardrail overrides are disclosed at the start of each run."
                     : "Catastrophic-class commands refuse lifts (ssh, publishers, cloud CLIs).")
                    .font(.caption2).foregroundStyle(.secondary)
                Spacer()
            }
            // POWER MODE: policy is the only gate. Everything the rules above
            // permit auto-approves with no card, in every chat mode; prompts
            // surface only for ask-tier entries and the gated sets.
            HStack(spacing: 8) {
                Toggle(isOn: Binding(
                    get: { powerModeOn },
                    set: { on in
                        powerModeOn = on
                        runSeq([["prefs", "power_mode", on ? "true" : "false"]],
                               then: on
                               ? "Power mode ON: policy decides; presence never adds prompts. New sessions pick it up."
                               : "Power mode off: interactive modes prompt per call again.")
                    }
                )) {
                    Text("Power mode").font(.callout.weight(.semibold))
                }
                .toggleStyle(.switch).controlSize(.small)
                Text("Auto-accept everything the policy allows. Prompt only for Ask entries and gated sets.")
                    .font(.caption2).foregroundStyle(.secondary)
                Spacer()
            }
            .task {
                let r = await CommandemExec.capture(commandemPath: commandemPath, ["prefs", "power_mode"])
                powerModeOn = r.ok && r.output.trimmingCharacters(in: .whitespacesAndNewlines) == "true"
            }
            Text("What agents may run unattended, per command. Deny = blocked · Ask = prompt you in interactive chat · Allow = permitted. Allowing a gated command is disclosed at every run start.")
                .font(.caption).foregroundStyle(.secondary)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.horizontal).padding(.bottom, 8)

            // Scope: apply this policy globally (all projects) or to one
            // project's manifest. Threaded through every mutation + the load.
            HStack(spacing: 8) {
                Image(systemName: "scope").foregroundStyle(.secondary).font(.caption)
                Picker("Scope", selection: $scopeProject) {
                    Text("All projects (global)").tag(String?.none)
                    if !projectNames.isEmpty { Divider() }
                    ForEach(projectNames, id: \.self) { n in
                        Text(n).tag(String?.some(n))
                    }
                }
                .labelsHidden().fixedSize()
                Spacer()
            }
            .padding(.horizontal).padding(.bottom, 8)
            .onChange(of: scopeProject) { _, _ in Task { loading = true; await load() } }

            // The whole floor is off in this scope: a loud, persistent
            // disclosure (the doctrine invariant is disclosure, not friction).
            if floorFullyLifted {
                HStack(spacing: 8) {
                    Image(systemName: "exclamationmark.shield.fill").foregroundStyle(StatusPalette.bad)
                    Text("Guardrails OFF for \(scopeProject ?? "ALL projects"). Every gated command is permitted in unattended runs.")
                        .font(.caption.weight(.medium))
                    Spacer()
                    Button("Restore floor") { restoreWholeFloor() }
                        .font(.caption)
                }
                .padding(.horizontal, Space.md).padding(.vertical, 6)
                .background(StatusPalette.bad.opacity(0.12))
            }
            Divider()

            if loading {
                ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                List {
                    ForEach(policyCatalog) { cat in
                        Section {
                            ForEach(cat.commands) { c in
                                PolicyCommandRow(info: c, tier: tier(for: c.pattern), floorModeHard: eff.floorMode != "disclosed") { newTier in
                                    setTier(c.pattern, to: newTier, isFloor: true)
                                }
                                .equatable()
                            }
                        } header: {
                            categoryHeader(cat)
                        }
                    }
                    if !customRules.isEmpty {
                        Section("Custom rules") {
                            ForEach(customRules) { r in
                                PolicyCommandRow(info: .init(pattern: r.friendly, title: r.friendly, desc: "Your custom rule."),
                                                 tier: PolicyTier(rawValue: r.tier) ?? .deny) { newTier in
                                    setTier(r.friendly, to: newTier, isFloor: false)
                                }
                                .equatable()
                            }
                        }
                    }
                }
                .listStyle(.inset)

                Divider()
                HStack(spacing: 8) {
                    TextField("Add a custom command, e.g.  docker push", text: $newPattern)
                        .textFieldStyle(.roundedBorder)
                        .onSubmit { addCustom() }
                    Button("Add (deny)") { addCustom() }
                        .disabled(newPattern.trimmingCharacters(in: .whitespaces).isEmpty)
                    Spacer()
                    // One-click: lift the ENTIRE floor for this scope (or put it
                    // back). Immediate (no modal) per the user's low-friction
                    // ask; the persistent banner above + the stderr disclosure
                    // at every run spawn are the guardrail.
                    if floorFullyLifted {
                        Button("Restore full floor") { restoreWholeFloor() }
                    } else {
                        Button("Disable all guardrails", role: .destructive) {
                            // Global = every repo at once: gate it behind a
                            // type-to-confirm. A single project is one click.
                            if scopeProject == nil {
                                confirmDisableText = ""
                                showGlobalDisableConfirm = true
                            } else {
                                disableWholeFloor()
                            }
                        }
                        .help("Lift every gated command for \(scopeProject ?? "all projects").\n\nGlobal requires typing to confirm;\na single project is one click.\n\nStays disclosed at every run start;\na banner shows while off.")
                    }
                    Button("Reset to safe defaults", role: .destructive) { resetAll() }
                        .help("Remove every override and restore the default deny for each command.")
                }
                .padding(Space.md)
            }

            Divider()
            // Hard-floor authorization (CapBroker): enroll the Touch ID / passphrase
            // factor from the app, not only the CLI. Self-contained child view so it
            // does not add to this pane's body type-check load.
            CapBrokerSettingsSection(commandemPath: commandemPath, fixture: fixture)

            if !status.isEmpty {
                Divider()
                Text(status).font(.caption)
                    .foregroundStyle(statusIsError ? StatusPalette.bad : .secondary)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, Space.md).padding(.vertical, 6)
            }
        }
        .frame(minWidth: 600, idealWidth: 680, minHeight: 500, idealHeight: 600)
        .task { if !fixture { await load() } }
        .confirmationDialog(
            liftCandidate?.ask == true
                ? "Ask-first for \"\(liftCandidate?.cmd ?? "")\"? (lifts the floor deny)"
                : "Allow \"\(liftCandidate?.cmd ?? "")\" in unattended agent runs?",
            isPresented: Binding(get: { liftCandidate != nil },
                                 set: { if !$0 { liftCandidate = nil } }),
            titleVisibility: .visible
        ) {
            if let req = liftCandidate {
                if req.ask {
                    Button("Ask-first", role: .destructive) {
                        runSeq([["policy", "rm", "allow", req.cmd], ["policy", "add", "unsafe-allow", req.cmd],
                                ["policy", "add", "ask", req.cmd]],
                               then: "\(req.cmd): ask first (interactive; denied unattended).")
                        liftCandidate = nil
                    }
                } else {
                    Button("Allow it", role: .destructive) {
                        runSeq([["policy", "rm", "ask", req.cmd], ["policy", "add", "unsafe-allow", req.cmd]],
                               then: "\(req.cmd): allowed (disclosed at every run start).")
                        liftCandidate = nil
                    }
                }
            }
            Button("Cancel", role: .cancel) { liftCandidate = nil }
        } message: {
            Text(liftCandidate?.ask == true
                 ? "Lifts the floor deny and routes it to an interactive Allow/Deny prompt. Unattended agents still DENY it. Written to policy.toml (unsafe_allow + ask) and disclosed at every run start."
                 : "Agents will be able to run it with no human in the loop. Written to policy.toml (unsafe_allow) and named on stderr at every run start.")
        }
        .sheet(isPresented: $showGlobalDisableConfirm) { globalDisableConfirmSheet }
    }

    // globalDisableConfirmSheet: the type-to-confirm gate for lifting the whole
    // floor GLOBALLY (all repos). Deliberately higher friction than any other
    // action here — a stray click must not disarm every project's guardrails.
    private var globalDisableConfirmSheet: some View {
        let armed = confirmDisableText.trimmingCharacters(in: .whitespaces).lowercased() == Self.disablePhrase
        return VStack(alignment: .leading, spacing: Space.md) {
            Label("Disable ALL guardrails, for ALL projects?", systemImage: "exclamationmark.shield.fill")
                .font(.headline).foregroundStyle(StatusPalette.bad)
            Text("Every gated command (git push, ssh, aws, curl, publishers, WebFetch, …) will be PERMITTED in unattended agent runs across every registered repo. A banner shows while guardrails are off, and each run discloses this on stderr at startup. Agents can run these commands.")
                .font(.callout).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            VStack(alignment: .leading, spacing: 4) {
                Text("Type \(Text("“\(Self.disablePhrase)”").bold()) to confirm:")
                    .font(.caption)
                TextField(Self.disablePhrase, text: $confirmDisableText)
                    .textFieldStyle(.roundedBorder)
                    .onSubmit { if armed { confirmGlobalDisable() } }
            }
            HStack {
                Spacer()
                Button("Cancel", role: .cancel) { showGlobalDisableConfirm = false }
                    .keyboardShortcut(.cancelAction)
                Button("Disable all guardrails", role: .destructive) { confirmGlobalDisable() }
                    .disabled(!armed)
                    .keyboardShortcut(.defaultAction)
            }
        }
        .padding(Space.lg)
        .frame(width: 460)
    }

    private func confirmGlobalDisable() {
        showGlobalDisableConfirm = false
        disableWholeFloor()
    }

    private func categoryHeader(_ cat: PolicyCategory) -> some View {
        HStack(alignment: .firstTextBaseline) {
            VStack(alignment: .leading, spacing: 2) {
                Text(cat.title)
                Text(cat.subtitle).font(.caption2).foregroundStyle(.secondary).textCase(nil)
            }
            Spacer()
            // Bulk: the "approve all" you asked for, per category.
            Menu {
                Button("Allow all in this group") { bulk(cat, to: .allow) }
                Button("Ask for all") { bulk(cat, to: .ask) }
                Button("Deny all (default)") { bulk(cat, to: .deny) }
            } label: {
                Text("Set all").font(.caption2)
            }
            .menuStyle(.borderlessButton).fixedSize().textCase(nil)
        }
    }

    // --- mutations (all through the CLI; reload after) -----------------------

    private func setTier(_ cmd: String, to newTier: PolicyTier, isFloor: Bool) {
        switch newTier {
        case .deny:
            runSeq([["policy", "rm", "allow", cmd], ["policy", "rm", "ask", cmd],
                    ["policy", "rm", "unsafe-allow", cmd]] + (isFloor ? [] : [["policy", "add", "deny", cmd]]),
                   then: "\(cmd): denied.")
        case .ask:
            if isFloor {
                // A floor command is deny-by-default; "ask" must LIFT the floor
                // deny AND add the ask rule (else Go's floor-deny wins and the
                // ask is inert). It's a disclosed lift, so confirm it.
                liftCandidate = LiftReq(cmd: cmd, ask: true)
            } else {
                // A custom command is created via `add deny`, so it ALWAYS carries
                // an explicit deny -- rm it, else deny-wins keeps it denied and the
                // ask is silently lost.
                runSeq([["policy", "rm", "allow", cmd], ["policy", "rm", "unsafe-allow", cmd],
                        ["policy", "rm", "deny", cmd], ["policy", "add", "ask", cmd]],
                       then: "\(cmd): ask first.")
            }
        case .allow:
            if isFloor {
                liftCandidate = LiftReq(cmd: cmd, ask: false)   // confirm the lift
            } else {
                // rm deny too (see above) -- else the command stays DENIED while
                // the UI shows Allow, and it renders as a duplicate deny+allow row.
                runSeq([["policy", "rm", "ask", cmd], ["policy", "rm", "unsafe-allow", cmd],
                        ["policy", "rm", "deny", cmd], ["policy", "add", "allow", cmd]],
                       then: "\(cmd): allowed.")
            }
        }
    }

    // Bulk over a whole (floor) category. Allow/Ask both lift (a floor command
    // needs the lift for either to take effect); no per-item confirm -- the
    // category action IS the intent, and it's disclosed at run start.
    private func bulk(_ cat: PolicyCategory, to newTier: PolicyTier) {
        var seq: [[String]] = []
        var skipped = 0
        for c in cat.commands {
            let cmd = c.pattern
            switch newTier {
            case .allow:
                // Hard-floor entries IGNORE unsafe_allow (recorded as refused
                // lifts) -- writing one changes nothing, which read as "Set
                // all did nothing". Skip and SAY so instead.
                if c.hardFloor {
                    skipped += 1
                    continue
                }
                seq += [["policy", "rm", "ask", cmd], ["policy", "add", "unsafe-allow", cmd]]
            case .ask:
                if c.hardFloor {
                    skipped += 1
                    continue
                }
                seq += [["policy", "rm", "allow", cmd], ["policy", "add", "unsafe-allow", cmd],
                        ["policy", "add", "ask", cmd]]
            case .deny:
                seq += [["policy", "rm", "allow", cmd], ["policy", "rm", "ask", cmd],
                        ["policy", "rm", "unsafe-allow", cmd]]
            }
        }
        let hardNote = skipped > 0
            ? " \(skipped) hard-floor entr\(skipped == 1 ? "y" : "ies") kept denied (never liftable)."
            : ""
        let note: String
        switch newTier {
        case .allow: note = "\(cat.title): liftable entries allowed (disclosed at every run start).\(hardNote)"
        case .ask:   note = "\(cat.title): liftable entries ask-first.\(hardNote)"
        case .deny:  note = "\(cat.title): all denied."
        }
        if seq.isEmpty {
            status = "\(cat.title): every entry is hard-floor -- never liftable, by design."
            statusIsError = false
            return
        }
        runSeq(seq, then: note)
    }

    private func addCustom() {
        let p = newPattern.trimmingCharacters(in: .whitespaces)
        guard !p.isEmpty else { return }
        newPattern = ""
        runSeq([["policy", "add", "deny", p]], then: "Added \(p) (denied).")
    }

    private func resetAll() {
        // restore-floor lifts the WHOLE shipped floor back to deny in one atomic
        // write -- robust even if the Go floor grows past this catalog. Then clear
        // any ask/allow rules on catalog commands + every custom rule.
        var seq: [[String]] = [["policy", "restore-floor"]]
        for c in catalogPatterns.sorted() {
            seq += [["policy", "rm", "allow", c], ["policy", "rm", "ask", c]]
        }
        for r in customRules { seq.append(["policy", "rm", r.tier, r.friendly]) }
        runSeq(seq, then: "Reset every command to its default.")
    }

    // runSeq runs policy mutations in order, then reloads once. Every command
    // is scoped to the current project (or global) by appending scopeArgs.
    private func runSeq(_ cmds: [[String]], then note: String) {
        let scoped = cmds.map { $0 + scopeArgs }
        Task {
            var failed: String?
            for args in scoped {
                let r = await CommandemExec.capture(commandemPath: commandemPath, args)
                // `rm` of a non-existent rule is a benign no-op; only surface a
                // real add/set/disable/restore failure.
                if !r.ok, args.count > 1, ["add", "disable-floor", "restore-floor"].contains(args[1]) {
                    failed = r.stderr.isEmpty ? r.output : r.stderr
                    break
                }
            }
            if let failed { status = failed; statusIsError = true }
            else { status = note; statusIsError = false }
            await load()
        }
    }

    private func load() async {
        guard !fixture else { return }
        // Project names for the scope picker (load once).
        if projectNames.isEmpty {
            let pr = await CommandemExec.capture(commandemPath: commandemPath, ["projects", "--json"])
            if pr.ok, let d = pr.output.data(using: .utf8),
               let obj = try? JSONSerialization.jsonObject(with: d) as? [String: Any],
               let arr = obj["projects"] as? [[String: Any]] {
                projectNames = arr.compactMap { $0["Name"] as? String }.sorted()
            }
        }
        let r = await CommandemExec.capture(commandemPath: commandemPath, ["policy", "--json"] + scopeArgs)
        loading = false
        guard r.ok, let data = r.output.data(using: .utf8),
              let env = try? JSONDecoder().decode(PolicyEnvelope.self, from: data) else {
            status = "Could not load the policy (\(r.stderr.isEmpty ? "bad JSON" : r.stderr))."
            statusIsError = true
            return
        }
        eff = env.effective
    }

    // One-click floor toggles (the "disable all guardrails" the user asked for).
    private func disableWholeFloor() {
        let scope = scopeProject ?? "ALL projects"
        runSeq([["policy", "disable-floor"]],
               then: "Guardrails DISABLED for \(scope). Disclosed at every run start.")
    }
    private func restoreWholeFloor() {
        let scope = scopeProject ?? "ALL projects"
        runSeq([["policy", "restore-floor"]], then: "Full guardrail floor restored for \(scope).")
    }
}

// --- row: title + description + inline Deny/Ask/Allow -------------------------

struct PolicyCommandRow: View, Equatable {
    let info: PolicyCommandInfo
    let tier: PolicyTier
    // Hard-floor rows show the lock ONLY in hard mode; disclosed mode
    // unlocks every row (the persona-scoped hardness decision).
    var floorModeHard: Bool = true
    var onChange: (PolicyTier) -> Void

    static func == (a: Self, b: Self) -> Bool {
        a.info.pattern == b.info.pattern && a.tier == b.tier && a.floorModeHard == b.floorModeHard
    }

    var body: some View {
        HStack(alignment: .center, spacing: 12) {
            VStack(alignment: .leading, spacing: 1) {
                Text(info.title).font(.system(.body, design: .monospaced))
                Text(info.desc).font(.caption2).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            Spacer(minLength: 8)
            if info.hardFloor && floorModeHard {
                Label("Agent-proof", systemImage: "lock.fill")
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .help("Not human-proof -- agent-proof.\n\nYOU can run this live in chat\n(one-time override at the gate, chat_allow_override).\n\nWhat no SETTING can do is grant it to an UNATTENDED run,\nbecause every setting is a file the agent itself can write --\nhonoring one lets the agent impersonate you\n(the 2026-07-24 incident).\n\nA forgery-proof grant channel\n(CapBroker: Touch ID / phone approval at spawn or pause-and-page)\nis the designed fix.")
            } else {
                Picker("", selection: Binding(get: { tier }, set: { onChange($0) })) {
                    Text("Deny").tag(PolicyTier.deny)
                    Text("Ask").tag(PolicyTier.ask)
                    Text("Allow").tag(PolicyTier.allow)
                }
                .pickerStyle(.segmented)
                .fixedSize()
                .labelsHidden()
                .tint(tier == .allow ? StatusPalette.warn : nil)
            }
        }
        .padding(.vertical, 2)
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
