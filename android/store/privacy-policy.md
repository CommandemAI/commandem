# Commandem for Android: privacy policy (draft)

Status: draft for the owner to review and host at a public URL. Play Console
needs that URL in the store listing. Nothing in this file is published until
the owner publishes it. Fill in the two bracketed fields before hosting.

Effective date: [date of publication]

## Summary

Commandem for Android is a remote control for the Commandem app running on
your own Mac. The Android app talks only to the Mac you pair it with. It does
not send any data to Scarcrux, the developer, or to any third party. There is
no account, no analytics, no advertising and no crash reporting.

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
Mac. Those requests carry your device token and the actions you take, such as
reading project status, answering an approval, or sending a chat message. The
content shown in the app (project names, agent activity, chat text) comes from
your Mac and is held in memory while you view it.

Nothing is sent to Scarcrux. The developer operates no server that receives
data from this app and cannot see your projects, your messages or your usage.

## How the connection is protected

- By default the app connects over HTTPS and checks your Mac's certificate
  against the fingerprint received during pairing.
- Plain HTTP is accepted only to a Tailscale address (where Tailscale already
  encrypts the traffic) or to the phone itself. Any other plain HTTP address
  is refused.

## What your Mac does with what you send

Commandem on your Mac may pass a chat message or a task to the AI provider
you configured there (for example Anthropic, OpenAI or Google), using your
own credentials and under that provider's terms. That happens on your Mac,
under your configuration, not from the Android app. See the Commandem privacy
page for details: [public URL of docs/privacy.md].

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
