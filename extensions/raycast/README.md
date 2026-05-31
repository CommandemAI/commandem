# Polaris Raycast Extension

Raycast extension for the Polaris project command center. Shows project
status and dispatches open actions directly from Raycast.

## Commands

- **Project Status** -- shows all projects grouped by attention bucket
  (attention / active / idle) with live data from `polaris status --json`.
- **Open Project** -- lists all projects with actions to open in Claude,
  VS Code, or Terminal via `polaris open`.

## Requirements

- `polaris` binary on `$PATH` (installed via `go install` or `make install`).
- Raycast installed (https://raycast.com).

## Development

```bash
cd extensions/raycast
npm install
npm run dev
```

This opens Raycast in development mode with hot reload.

## Install (local, not published)

```bash
cd extensions/raycast
npm install
npm run build
```

Then in Raycast: Extensions > "+" > "Import Extension" and point to
this directory.

## How it works

The extension shells out to `polaris status --json` and `polaris open`
subprocesses. No network calls, no API keys. The PATH is extended to
include `~/go/bin` so the binary is found even if Raycast's environment
does not inherit shell PATH modifications.
