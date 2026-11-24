# Play Console Data safety form (draft answers)

Status: draft for the owner to enter in Play Console (App content, Data
safety). The answers describe the app at version 0.1.0. Recheck them before
any release that adds notifications, a camera (QR scan), crash reporting or
any third-party SDK.

## Why the answer is "no data collected"

Google's definition of "collected" is data transmitted off the device by the
app to the developer or a third party. This app transmits only to the server
the user pairs it with, which is the user's own Mac. The developer (Scarcrux)
operates no server that receives anything from the app. Google's guidance
treats data sent only to a destination the user controls, at the user's
direction, as outside "collection" by the developer. If the owner prefers the
most conservative reading, the alternative answers are in the last section.

## Evidence in the code

| Claim | Where to check |
|---|---|
| One declared permission, `INTERNET`; the `androidx.biometric` library adds `USE_BIOMETRIC` and its older twin `USE_FINGERPRINT` for the optional on-device owner check (the app receives only success, failure or cancel) | `android/app/src/main/AndroidManifest.xml`, `android/README.md` |
| No analytics, ads, crash or Play Services SDK | `android/app/build.gradle.kts` dependencies |
| Every connection goes to the paired server through one gate | `android/app/src/main/kotlin/app/commandem/android/data/Transport.kt`, `TransportGateTest` |
| Credentials encrypted at rest, excluded from backup | `data/SecureCredentialStore.kt`, `res/xml/backup_rules.xml`, `res/xml/data_extraction_rules.xml` |

## Form answers

### Data collection and security

| Question | Answer |
|---|---|
| Does your app collect or share any of the required user data types? | No |
| Is all of the user data collected by your app encrypted in transit? | Not asked when the answer above is No. For reference: HTTPS with a pinned certificate by default; plain HTTP only inside a Tailscale tunnel or to the device itself |
| Do you provide a way for users to request that their data is deleted? | Not asked when the answer above is No. For reference: nothing is held by the developer; uninstalling removes the stored address and token, and the Mac can revoke the token |

### Data types

Every category is "not collected, not shared": location, personal info,
financial info, health and fitness, messages, photos and videos, audio,
files and docs, calendar, contacts, app activity, web browsing, app info and
performance, device or other IDs.

Notes on the two categories a reviewer might question:

- Messages: chat text the user types goes to the user's own Mac and is not
  sent to the developer.
- Device or other IDs: the pairing sends a device display name (manufacturer
  and model) to the user's own Mac so the Mac can list paired devices. It is
  not sent to the developer. No advertising ID or hardware ID is read.

### Other declarations in App content

| Declaration | Answer |
|---|---|
| Privacy policy | URL where the owner hosts `privacy-policy.md` |
| Ads | No ads |
| App access | All functions need a paired Commandem server on the reviewer's own Mac. Provide instructions, or a demo server, in the "App access" section |
| Target audience | 18 and over; not directed at children |
| Government app, financial features, health | No |

## Conservative alternative

If the owner would rather declare the data sent to the user's own Mac:

| Data type | Collected | Shared | Processed ephemerally | Required | Purpose |
|---|---|---|---|---|---|
| Messages, other in-app messages | Yes | No | No | Required | App functionality |
| Device or other IDs (device name) | Yes | No | No | Required | App functionality |

With this alternative, "encrypted in transit" is Yes and the deletion answer
is that the user deletes the data on their own Mac. The recommended answer
remains "No data collected", because none of it reaches the developer.
