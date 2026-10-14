## Signal

The `api` project's `health_url` monitor has been down for 3 consecutive checks.

## Suspected cause

The deploy at 14:02 UTC changed the health endpoint's response shape; the
monitor's `expect_body` pattern no longer matches.
