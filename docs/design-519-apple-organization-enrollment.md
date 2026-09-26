---
mission_id: m-7474e843
status: approved
approved_at: 2026-09-21T06:45:43Z
approved_hash: bc7b1766970096c047c6ecc384340476f0095c33a228a80635bad50e29f5f478
---
# Phase 519 — Form the Commandem LLC and activate Apple distribution

## Trigger and intended result

Wireless development builds work on the paired iPhone, but the Personal Team
profile expires after seven days and cannot distribute builds through
TestFlight. The owner wants remote testing and build delivery under the product
name rather than a personal App Store seller name.

This phase ends when the legal entity is active, Apple has approved it as an
organization, App Store Connect is available, and one internal TestFlight build
has reached the owner's iPhone. It does not publish Commandem to the public App
Store. Never record a personal address, phone number, legal name, EIN, D-U-N-S
number, Apple Team ID, or account credential in this phase, source control, or
chat.

## Expected timeline and cost

- New Mexico domestic LLC filing: $50. Historical processing was often same
  day, but the live state queue can be slower; wait for the filed formation
  document before applying for federal identifiers.
- IRS EIN: free and normally issued immediately through the official online
  application after formation.
- D-U-N-S: free through Apple's D&B workflow; Apple says issuance can take up
  to five business days, followed by up to two business days for the record to
  reach Apple.
- Apple Developer Program: $99 per year. Apple does not publish a guaranteed
  organization-verification turnaround.

A reasonable planning range is two to four weeks from filing to TestFlight,
with the state filing queue and Apple verification as the unbounded parts.

## Checklist instructions

### 1. Prepare the public business identity

1. Choose the exact LLC legal name and confirm availability in the
   [New Mexico business portal](https://enterprise.sos.nm.gov/). Use the same
   spelling, punctuation, address, and entity type in every later application.
2. Choose a New Mexico registered agent and qualifying street address. Decide
   which business address can safely appear in public records before filing.
3. Register the product/company domain. Create a work email address on that
   domain for Apple enrollment.
4. Publish a functional website on that domain. It should identify the
   product/company and provide real contact or support information; Apple says
   a registrar placeholder or minimal social page is insufficient.

### 2. Form the New Mexico LLC

1. Create an account with MFA in the
   [Secretary of State portal](https://enterprise.sos.nm.gov/).
2. File **Articles of Organization — Domestic LLC**, supply the registered
   agent information, and pay the $50 filing fee.
3. Save the filed Articles/formation confirmation outside the repository.
   Record only `approved` in the roadmap after the state accepts it.
4. Create and retain an operating agreement and decide the LLC's tax treatment
   with a qualified adviser when needed. Neither document belongs in this repo.

### 3. Obtain the federal identifier

1. After state approval, use the
   [official IRS EIN application](https://www.irs.gov/businesses/small-businesses-self-employed/get-an-employer-identification-number).
   The IRS application is free; avoid paid lookalike sites.
2. Save the EIN confirmation letter privately. Never add the number or letter
   to Commandem files, roadmap comments, screenshots, or chat.

### 4. Establish the D-U-N-S record

1. Start with Apple's
   [D-U-N-S lookup](https://developer.apple.com/help/account/membership/D-U-N-S/)
   to check whether D&B has already created a record for the exact legal entity.
2. If absent, request the free D-U-N-S number and provide the filed formation
   document when D&B asks. Do not pay an expediter; Apple says expediting does
   not shorten its stated five-business-day wait.
3. Confirm that D&B lists the exact legal name, entity status, and address.
4. After receiving the number, wait up to two business days for D&B's record to
   reach Apple before attempting organization enrollment.

### 5. Enroll the organization with Apple

1. Use an Apple Account with two-factor authentication enabled. Confirm that
   the account profile contains accurate legal information.
2. Open [Apple program enrollment](https://developer.apple.com/help/account/membership/program-enrollment/)
   and choose **Organization**, not Individual or Enterprise.
3. Enter the exact LLC legal name and D-U-N-S record, work-domain email,
   functional website, and owner/founder binding-authority information.
4. Respond promptly if Apple calls or requests filed or notarized documents.
   Keep those documents outside the repository.
5. When Apple approves the entity, accept the license and pay the $99 annual
   membership. Membership confirmation should normally arrive within 24 hours
   after purchase; contact Apple with the enrollment ID if it does not.

### 6. Prove distribution works

1. Sign in to App Store Connect and accept any current agreements.
2. Select the organization Team in the local Xcode project. Keep the Team ID
   and signing artifacts in local/gitignored configuration.
3. Register the production bundle identifier and create the Commandem app
   record in App Store Connect.
4. Archive and upload an internal TestFlight build. This is a private beta
   action and does not authorize a public App Store release.
5. Install the build from TestFlight on the paired iPhone and verify it starts,
   pairs with the desktop app, and loads status.

## Causal acceptance record

For each completed group, add a phase comment containing only the completion
date, outcome, and any non-sensitive blocker. The final comment should name the
TestFlight build number and physical acceptance result, without account or
device identifiers. Public App Store submission remains a separate,
owner-approved phase.
