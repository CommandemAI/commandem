# Short brand links on commandem.ai

A tiny Cloudflare Worker that serves short links on `commandem.ai`. Today
there is one: `/discord` redirects (302) to the Discord invite.

## Scope

The Worker only runs on the routes listed in `wrangler.toml`
(`commandem.ai/discord*` and `www.commandem.ai/discord`). Every other path
is never routed to it, so the rest of the site is served by Pages untouched.
If a routed path is not in the `LINKS` table in `worker.js`, the request
passes through to the origin unchanged.

## Adding a link

Add the path to `LINKS` in `worker.js` and a matching route to
`wrangler.toml`. Keep both lists in step: a path in `LINKS` with no route
never runs.

## Deploying

Not deployed from this repository's automation. The owner deploys it with
`wrangler deploy` from this folder after review.
