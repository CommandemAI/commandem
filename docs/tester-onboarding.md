# Commandem beta.1 tester checklist

This tester build requires an Apple silicon Mac with macOS 14 or later. Use the ZIP and SHA-256 checksum you receive privately with your invitation.

## Install and set up

- [ ] In Terminal, run `shasum -a 256` followed by the ZIP path. Compare the output with the supplied checksum. If it differs, stop and ask for a fresh copy.
- [ ] Unzip the archive, move Commandem to Applications, and open it. If macOS blocks the app, send the message you see and stop there.
- [ ] Open Commandem from the menu bar and follow the first-run setup. Before starting a chat, open Settings and set the agent’s default mode to **Accept edits**. If that agent offers only **Ask** and **Full access**, choose **Ask**. Confirm the mode in the chat before sending a prompt and leave **Full access** off.
- [ ] Set up one supported agent and sign in with your own account through its normal sign-in flow. Keep passwords, tokens, and one-time codes out of Commandem chat and feedback.

## Try a short session

- [ ] Use a disposable project with no private files. Chat isolation varies by agent, and Claude chat does not use an operating-system sandbox. Start a chat and ask the agent to create a small text file. Check that the reply arrives and that the file appears in the project.
- [ ] Quit and reopen Commandem. Reopen the chat and check that you can still see the conversation and the selected agent.

## Send feedback

Reply through the same private channel as your invitation. Include the app version and build from About, your macOS version, the agent, the checklist step, what you expected, and what happened. If you attach a screenshot or excerpt, remove account identifiers, credentials, and private project details first.

To include diagnostics, run `commandem support bundle --apply` in Terminal.
It writes a redacted ZIP to your Desktop when that folder exists and prints
the saved path. The command never uploads the file. Review the ZIP before
attaching it to your private reply.

## FAQ

Answers for beta testers. The full change list and known issues are in `CHANGELOG.md` (section "Since the last tester build") and `docs/known-limitations.md`; this FAQ does not repeat them.

### Install

**How do I install it?** Verify the checksum, unzip, move Commandem to Applications and open it, as in the checklist above. The beta build needs an Apple silicon Mac on macOS 14 or later.

**macOS blocks the app. What now?** Do not work around it. Send the exact message you see through the private channel from your invitation.

**Do I need root?** No. Commandem never asks for administrator rights.

### Updates

**How does the app update?** Through Sparkle. When a new build is ready, the app offers **Relaunch to update**. An update never restarts the app by itself, so nothing is interrupted until you choose it.

**How do I know which build is running?** Open About and read the version and build. If a fix you were told about still looks broken, compare the time the app started with the time you installed the new build; an app that was not relaunched is still the old one.

### Signing in to agents

Sign in with your own account through each agent's normal flow. Never paste passwords, tokens or one-time codes into a chat.

- **Claude, Codex and Gemini:** sign in from Settings, or run `commandem account --agent <claude|codex|gemini> add <name>` and then `login <name>` for an extra account. Each account keeps its own isolated sign-in, so adding one does not log out another.
- **Antigravity:** run `commandem account --agent antigravity login <name>`. It opens the agent's own sign-in in Terminal, and Commandem never completes it for you. Check the result with `commandem account --agent antigravity status <name>`.
- **Grok:** run `commandem account --agent grok add <name>`, then `login`. Status can only say "signed in", not verify it. Grok usage-limit and sign-in errors currently read as generic lines.
- **Gemini and Antigravity are two different agents.** Do not expect one sign-in to cover both.

### First run

**What are the defaults?** New installs start in **Full auto** with the **sandbox on**, **quiet notifications** (only real problems alert you) and the **Midnight** theme. All three can be changed in Settings.

**Is Full auto safe?** The sandbox is the real boundary, not the tool deny list, which is best effort. Use a disposable project with no private files for your first session.

**The checklist says to choose Accept edits. Which wins?**
TODO(owner): the checklist step "set the agent's default mode to Accept edits" predates the Full auto plus sandbox defaults. Decide whether testers should keep the new defaults or switch, and update that step to match. Until then, follow the checklist.

### Importing projects

- `commandem import` lists the projects you have already used Claude in. It is a dry run; add `--apply` to register them.
- `commandem scan` finds git repositories under `~/Code`. Use `--path <dir>` to scan elsewhere, `--depth <n>` to go deeper, and `--dry-run` to preview what would be registered.

### Reporting problems

- **First step:** send diagnostics from the app, or run `commandem support bundle --apply`. It writes a redacted ZIP and never uploads it. Review it before sharing.
- **Private channel:** reply through the channel from your invitation, with the details listed under Send feedback above.
- **Other channels:** hello@commandem.ai and the Discord at https://commandem.ai/discord (both listed in `CHANGELOG.md` and `README.md`). Security problems go to security@commandem.ai only, never a public post.
- **GitHub Issues and Discussions** open once the repository is public. Until then, use the channels above.
- TODO(owner): confirm that email and Discord are the intended beta channels, or whether testers should use only the private invitation thread.

### Known gaps

- **Image paste in the Admiral chat does not work.** Drag and drop an image into the chat instead.
- **A chat can stall after many chats are open** (KI-001). Close tabs you no longer use, relaunch, and use the Continue chip. Send diagnostics if it returns.
- **Changing the agent, Access mode or privacy during a reply can cut it off** (KI-004). Wait for the reply to finish first.
- **A relaunch resumes interrupted chats once.** Use the Continue chip on a tab left unfinished (KI-006).
- **Right-click menus can stop appearing in long sessions** (KI-005). Relaunch.
- **Muse can write inside the workspace without an approval card.** Use it only where you can restore files.
- **The Linux server and web dashboard are previews,** and the iOS, Android and web clients are not part of this build (KI-026).

See `docs/known-limitations.md` for the rest.
