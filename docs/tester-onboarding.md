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
