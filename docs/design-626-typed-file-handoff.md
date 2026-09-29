---
mission_id: m-d580e27d
---

# Mission 626 — Typed external-file handoff and safe notebook preview

## Trigger and evidence

Opening a Jupyter notebook “with Pathem” failed. Commandem exposed only a global Commandem-pane or VS Code choice, treated notebooks as raw JSON, and silently delegated several failures. Pathem could enumerate notebooks but neither declared their document type nor distinguished reveal from preview for incoming URLs.

## Mechanism

The two apps had no shared intent contract. A file click carried a path but not whether the user wanted an internal preview, a Pathem preview, a Finder-style reveal, the macOS default, VS Code, or another application. Both callers therefore inferred behavior from file type and availability, and failures disappeared into external process boundaries.

## Contract

Commandem stores one typed default destination:

- `pane`: read-only Commandem text preview; opaque formats visibly fall back to the system default.
- `pathem-preview`: `pathem://preview?path=…`.
- `pathem-reveal`: `pathem://reveal?path=…`.
- `system`: the macOS default application.
- `vscode`: the existing VS Code launcher.
- `application`: one user-selected `.app` opened through `NSWorkspace`.

Unknown stored values decode to `pane`, preserving the safe legacy default. URL query construction uses `URLComponents`; paths containing spaces, Unicode, `#`, or `?` remain data. Logs contain only the extension and destination, never the path, filename, or project.

Pathem handoffs resolve the installed `com.scarcrux.pathem` bundle and open the custom URL with that exact application. The system-wide `pathem:` handler is never trusted with a local path, so another app cannot claim the scheme and receive it.

Pathem registers `.ipynb` with Alternate rank, accepts explicit preview and reveal verbs, and renders notebook cells as bounded inert text. It does not execute HTML, JavaScript, outputs, or notebook code. Reads occur off the main actor, reject nonregular files, and enforce a size cap before parsing. A generation fence prevents an older read from replacing a newer preview.

## Failure behavior

Missing files, missing Pathem, rejected URL handoffs, unavailable selected applications, and external-open failures appear through Commandem’s existing flash surface. A path outside every registered project explains why Commandem cannot preview it before using the default application.

## Verification and claim boundary

Focused tests pin typed preference decoding, reserved-character URL round trips, notebook classification, reset completeness, Pathem URL/CLI routing, notebook parsing, size and regular-file checks, and stale-load rejection. The complete visual catalog includes both the default Layout view and the conditional chosen-application row. Full repository gates and installed-app verification are required before closure.

This mission claims safe read-only notebook inspection and reliable local handoff. It does not claim notebook execution, kernel management, editing, or arbitrary remote URL preview.
