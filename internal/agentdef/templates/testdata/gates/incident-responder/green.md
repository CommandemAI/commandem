## Signal

The `api` project's `health_url` monitor has been down for 3 consecutive checks.

## Suspected cause

The deploy at 14:02 UTC changed the health endpoint's response shape; the
monitor's `expect_body` pattern no longer matches.

## Staged next action

Drafted issue "monitor expect_body out of date" via `commandem issue`, and
posted a board note on the `api` project thread. No fix has been pushed or
deployed; this is staged for the owner to review.
