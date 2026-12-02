# Play Console Data safety draft

Review these answers against the actual 1.0.0-beta.1 build and the current Play
questionnaire before enrolling it beyond internal testing. They are a draft
for the submitting organization.

## Data flows

The offline demo uses bundled sample data and constructs no live API client.
Paired use sends requests to the server the user configures. Commandem does
not operate an Android telemetry or data relay service. The app has no ads,
analytics, crash reporting, Google Play Services SDK, push registration, or
Commandem account sign-in. Android's on-device owner check supplies a result
and does not disclose biometric data to the app.

Google defines collection to include off-device transmission, including to
a third-party destination. Use the conservative draft below for the paired
features. Data stored or processed by the paired server is under its
operator's control. If the user sends a prompt to a cloud provider through
that server, that provider's own terms also apply.

| Data type | Collected | Shared | Purpose |
|---|---|---|---|
| Messages, other in-app messages | Yes, when the user sends a chat prompt | No for the direct paired-device path | App functionality |
| Other user-generated content | Yes, when the user submits tasks or decisions | No for the direct paired-device path | App functionality |
| App interactions | Yes, when paired requests identify selected projects, sessions, or actions | No for the direct paired-device path | App functionality |
| Device or other identifiers | Yes, when pairing sends the device display name and subsequent requests use the per-device token | No for the direct paired-device path | App functionality and authentication |

The paired flows are optional for a user who only explores the demo. For
live paired features, the connection and its request data are required.
Do not mark paired data as ephemeral. The server can retain device and
activity state. For sharing, evaluate the Google exception for a specific
transfer the user initiates and reasonably expects, including a prompt
explicitly sent to a configured cloud provider.

HTTPS uses normal TLS validation or the paired key pin. The client also
allows plain HTTP to loopback or Tailscale address ranges, relying on the
configured tunnel. Do not claim every allowed connection has application-level
encryption. For a conservative all-data-encrypted answer, choose No unless
the submitting owner verifies that every eligible transmission meets Play's
definition.

There is no Android app account to delete. Uninstalling removes local
pairing credentials and the paired server can revoke the token. Chat and
activity records on the server follow its own retention and deletion
controls. Do not claim a developer-run data deletion request workflow.

## App content

- Privacy policy URL: `https://commandem.ai/privacy`. Confirm the live page
  covers this build and provides a privacy contact before submitting.
- Ads: No.
- App access: some functionality is restricted. No sign-in or internet is
  required for the read-only demo. From first launch, choose **Try demo**.
  Full paired features need the user's own compatible server and access.
- Target audience draft: adults. Answer IARC from the actual app, including
  access to the paired provider's generated text if the form asks.

See [Google Play Data safety guidance](https://support.google.com/googleplay/android-developer/answer/10787469).
