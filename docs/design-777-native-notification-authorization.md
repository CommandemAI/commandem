---
mission_id: m-29151c24
---

# Native notification eligibility and Automation purpose

Mission m-29151c24, bounded Q2 task t-891322f0.

## Trigger and observed mechanism

The onboarding roadmap called for notification settings to update native
eligibility and for the bundle to describe existing Automation use. Previously
`getNotificationSettings` only logged its observation. The route flag started
false and changed only when `requestAuthorization` completed.

A behavior-preserving injected bootstrap seam reproduced that mechanism:
delivered authorized and provisional observations both left the actual native
route decision false while the request completion was held. Denied,
not-determined and unknown observations correctly stayed false. Foundation's
native plist consumer parsed the real source resource but found no
`NSAppleEventsUsageDescription`. Those were three expected semantic failures
and three healthy passes, with callback registration/delivery asserted and no
system notification-center instance, permission request or notification sent.

The first cold lane-private build took 769.45 seconds; the six tests executed
in 2.155 seconds. The complete baseline naturally exited 1 in 788.02 seconds,
with source pins unchanged and its owned process group gone. This actual
unchanged reducer is the delivered wrong-behavior discriminator; the initially
proposed redundant private wrong reducer was not run. A Python XML-reader
failure on inherited comment syntax was an observer incompatibility, not a
product plist failure; Foundation and native `plutil` are the relevant readers.

## Bounded change

The native eligibility snapshot now accepts authorized or provisional settings
and conservatively rejects denied, not-determined and unknown values. A request
completion preserves the existing `granted` Bool behavior, invalidates earlier
settings observations, and registers one fresh passive settings read. It never
issues an extra authorization request. A late initial observation cannot erase
the newer request outcome; the fresh observation can update it.

A small lock protects only the snapshot and generation. No lock spans injected
or system calls. The manager remains callable from RenderWatch's background
sampler; it is not made MainActor-bound and submission is not enqueued on main.
Existing usable-bundle/test/snapshot guards, categories, response routing,
preferences, evidence handling and legacy fallback remain in place.

The purpose string describes existing Terminal/app project actions. It does
not assert that Automation happens only on an explicit user click: existing
Terminal cleanup can also run automatically. Purpose metadata does not grant
consent, repair a stale signing grant or establish browser ownership.

## Validation state and limits

Baseline criteria and receipts are under
`orchestration/evidence/codex-notification-authorization-20261018/`.
Matching source adds deterministic callback-order, stale-read, fresh-read,
error/Bool preservation, reentrant background access and concurrent snapshot
controls. All twelve matching tests passed, including every original baseline
identity, with no failures or skips. The process naturally exited 0 in 260.91
seconds (232.28 seconds rebuilding affected app/test code; test execution
0.008 seconds), source pins unchanged and its owned process group absent.
Native `plutil` lint and the Foundation test both accept the purpose resource.
Normal hooks, full integration and packaged-resource validation are separate
pending steps.

These controls evaluate the eligibility getter used by the real submission
branch without sending either transport. They do not certify banner display, click attribution, TCC consent,
grant survival across re-signing, actual delivery during a main-thread wedge,
general TSan certification, or the broader accounts/permissions wizard.
The source plist and eventual packaged resource are separate validation claims.
