# Commandem downloads

This repository holds signed builds of Commandem for testers, and nothing else.
It has no source code. It is the update feed the app checks.

Commandem is a command center for coding work across many projects. It shows
what needs you, dispatches work to agents (Claude, Codex, Gemini, Antigravity,
local models) under one set of rules, and keeps the evidence of what they did.
Everything runs on your Mac and never needs root.

Current beta: **1.0.0-beta.2**. It is a beta: expect rough edges.

## Install

1. Download the latest `Commandem-<version>-b<build>-macos-arm64.dmg` (the disk
   image) from the Releases page. Apple silicon only.
2. Check it, if you like: `shasum -a 256 -c <file>.dmg.sha256` in the same folder.
3. Open the disk image and drag `Commandem.app` to `/Applications`.
4. Open it. A copy of the `commandem` command-line tool is inside the app
   bundle (`Contents/Helpers/commandem`); put it on your PATH if you want it.
5. Follow the first-run guide: register a project, then try a chat or a queued
   job with a check.

You need your own agent CLI and account (for example `claude`). Commandem does
not provide model access.

## What macOS will show you

The app is signed with a Developer ID certificate and notarized by Apple, so
Gatekeeper should open it without a warning on first launch. You may see one
standard prompt: "Commandem is an app downloaded from the Internet. Are you sure
you want to open it?" Choose Open.

If macOS says the app is damaged or from an unidentified developer, do not work
around it. Stop and report it (see below): that means the download is corrupt or
not ours. Never run `xattr` or disable Gatekeeper for this app.

## Updates

Commandem uses Sparkle. The app checks the feed in `appcast.xml` in this
repository, and every update is verified against a public key built into the
app before it is installed. Nothing is installed without your say-so: the app
offers "Relaunch to update" and never restarts itself. You can also download a
newer disk image by hand and replace the app. The ZIP on the release page is the
archive in-app updates use; you do not need it to install.

A newer build always has a higher build number (the `b<number>` in the file
name), which is how updates are ordered. Version names such as `1.0.0-beta.2`
are for people.

## Report a problem

Open an issue in this repository, or write to the person who invited you.
Include: the version and build number (the app's About or settings view), your macOS
version, what you did, what you expected, and what happened. Do not paste API
keys, tokens, or private code. If the problem is security-related, read
`SECURITY.md` first.

## Known limits

- Apple silicon Macs only. Intel, Linux and Windows are not supported builds.
- Unattended runs are only as safe as the sandbox you choose. See the
  changelog and the first-run guide.
- Some features need a signed-in agent CLI and use your own quota.
