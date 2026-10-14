# Client architecture: native per platform on one contract

Status: DECIDED by the owner, 2026-10-14. Supersedes the 2026-07 "PWA stays
status-only" rule and the same-day "no native Android" decision (Mission 799).

## Causal chain

- **Trigger.** Owner, 2026-10-14, after comparing Paseo (one React Native
  codebase for iOS/Android/web plus an Electron desktop): "plan and design
  missions to make commandem far superior to paseo ... we'll have a windows
  client eventually too", then "i want the best architecture not the
  simplest", noting the project is solo today with funding planned.
- **Evidence.** A headless capture of the status-only web page over real data
  (~25s first paint, CLI strings as row text, a 227-run queue dump;
  docs/design-web-client.md); the Mac and iOS apps share almost no code (the
  status palette is hand-copied, API models are decoded twice, the 2026-10-14
  neutral-exit change had to be written twice; Mission 829); Paseo's source
  analysis (docs/paseo-analysis-2026-10-13.md); the 2026-10-14 surface plans
  in docs/plans/.
- **Mechanism.** Every client that re-implements labels, counts and payload
  shapes by hand drifts from the others; the web page fell furthest behind
  because nothing forced it to keep up.
- **Decision.** Native UI on every platform where native is the product,
  held together by one versioned contract that every client is generated
  from and tested against. The contract is built first, because it is what
  makes five UIs maintainable by one person now and by a team later.

## The shape

```
                  Go core (all logic, policy, guardrails, state)
                                   |
        Versioned API contract: one schema; generated types for
        Swift / TypeScript / Kotlin / C#; request + streaming channels;
        a conformance suite every client must pass
                                   |
  macOS      iOS/iPadOS   Web          Android        Windows     Linux
  SwiftUI    SwiftUI      React + TS   Kotlin +       WinUI 3     CLI + TUI +
  (flagship)              (any         Jetpack        (C#/XAML)   installed web
                          browser)     Compose                    app
  \_________/
  CommandemKit (shared Swift package: vocabulary, models, API client core,
  tokens, parsers)

  One design-token source generated for Swift, CSS, Kotlin and C#.
```

| Surface | Client | Why |
|---|---|---|
| macOS | Native SwiftUI over the Go core | The flagship and the strongest contrast with Electron tools |
| iOS/iPadOS | Native SwiftUI | Widgets, Live Activities, App Intents and push are Swift-native |
| Web | React + TypeScript, mobile-first, embedded in the Go binary | Any browser; the stand-in on every platform before its native client exists. React over Preact because one web codebase now serves several platforms, so ecosystem depth and familiarity outweigh ~35 KB |
| Android | Native Kotlin + Jetpack Compose | The best Android experience; the owner has a device and the app is small (iOS is ~9.5k lines) |
| Windows | Native WinUI 3, built in the owner's Windows 11 ARM VM (VMware Fusion) over SSH | The best Windows experience; replaces the Tauri bake-off in Mission 586 |
| Linux | CLI + TUI + the installable web app | Linux developers are CLI-first and the desktop is fragmented; a native shell (GTK4 or Tauri) only on user demand |

## The contract (built first)

- One schema, versioned, for every `/api` payload and stream event the clients
  read, derived from the Go types (the agentdef JSON-Schema generator from
  2026-10-14 is the precedent) and checked in; drift fails a test.
- Generated client types for Swift (CommandemKit), TypeScript (web),
  Kotlin (Android) and C# (Windows). No client hand-writes a payload type.
- A conformance suite: recorded server fixtures that every client's decoder
  and view-model layer must pass, including degraded inputs (unknown fields,
  missing optionals, zero times). One rule set for labels, the "needs you"
  count (Mission 823) and which actions an item offers.
- Additive evolution and schema ceilings, exactly as CLAUDE.md's contract
  resilience section already requires.

## Staging

1. Now (solo): the contract and its code generation; CommandemKit (Mission
   829); multi-target design tokens (Mission 817); the React web client
   (Mission 805, docs/design-web-client.md); native Android P0 once the
   owner approves installing the JDK and Android SDK; the Windows VM made
   agent-buildable.
2. Next: Android to iOS parity; WinUI 3 P0 (shell, pairing, status, needs
   you) in the VM.
3. With funding: dedicated owners per client, each building against the
   contract and passing the conformance suite from day one.

## Costs, stated

Five UI codebases eventually (Mac, iOS, web, Android, Windows). That is only
sustainable with the contract, generated types and conformance tests in
place first; adding native clients before them would repeat the web page's
drift on more platforms. Windows builds share the machine with everything
else and follow the one-heavy-build-at-a-time rule. WinUI 3 needs the
encrypted VM running (its password is the owner's).
