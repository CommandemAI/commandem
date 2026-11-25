# Commandem for Android: privacy policy (draft)

Status: draft for the owner to review and host at a public URL. Play Console
needs that URL in the store listing. Nothing in this file is published until
the owner publishes it. Fill in the two bracketed fields before hosting.

Effective date: [date of publication]

## Summary

Commandem for Android is a remote control for the Commandem app running on
your own Mac. The offline demo uses bundled samples and does not connect
to a server. In paired mode the app sends requests to the server you choose.
There is no Android app account, analytics, advertising, or crash reporting.

## What the app stores on your phone

- The address of your Mac's Commandem server, which you enter or which comes
  from the pairing code.
- A device token your Mac issues when you pair. You can revoke it on the Mac
  at any time with `commandem pair --revoke`.
- The fingerprint of your Mac's certificate, when the pairing code includes
  one, so the app can confirm it is talking to the same Mac later.

These are encrypted with a key held in the Android Keystore and are excluded
from Android backup and device-to-device transfer. Uninstalling the app
removes them.

## What the app sends, and to whom

The app sends requests only to the server address you paired with: your own
Mac. The pairing request sends the code and a device display name. Paired
requests carry your device token and the actions you take, such as
reading project status, answering an approval, or sending a chat message. The
content shown in the app (project names, agent activity, chat text) comes from
your Mac and is held in memory while you view it.

The Android app has no developer-operated telemetry or relay. Opening the
Privacy policy link takes you to the public website in your browser.

## How the connection is protected

- The app supports HTTPS with standard certificate validation or a
  server key pin supplied during pairing.
- Plain HTTP is accepted only to a Tailscale address (where Tailscale already
  encrypts the traffic) or to the phone itself. Any other plain HTTP address
  is refused.

## What your Mac does with what you send

Commandem on your Mac may pass a chat message or a task to the AI provider
you configured there (for example Anthropic, OpenAI or Google), using your
own credentials and under that provider's terms. That happens on your Mac,
under your configuration, not from the Android app. See the Commandem privacy
page for details: [Commandem privacy](https://commandem.ai/privacy).

## Permissions

The app requests network access, to reach your Mac. If you turn on the
optional security check, it also uses your phone's biometric or screen-lock
prompt. That check happens on your phone; the app learns only whether it
succeeded and never receives biometric data.

## Children

The app is a developer tool and is not directed at children.

## Changes

If this policy changes, the new version will be posted at the same URL with a
new effective date.

## Contact

[contact address or page chosen by the owner]
