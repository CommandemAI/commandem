# ACP model-list cache

## Problem

`commandem model --agent copilot --json` (also `opencode` and `cursor`, the ACP
presets) reads the agent's model list by starting the agent and sending
`session/new` in a scratch folder; the list is part of that reply. Copilot keeps
every session it is asked to open. The app ran the verb on every model-picker
refresh (`ChatProviderModels.refresh`, throttled only to 60 seconds), so each
refresh left one more empty Copilot session behind.

## Measurement

26 of 33 Copilot session folders were empty (a `workspace.yaml`, no
`events.jsonl`, `client_name` commandem). The cause is recorded in Mission
m-8d28667d. The regression test `TestACPModelListRefreshOpensOneSession`
(`test/e2e/acp_model_cache_test.go`) counts `session-new` events in the fake
agent's own log across two refreshes per preset: 2 before this change, 1 after.

## Design

- **Where:** the verb (`cmdModelACP`, `cmd/commandem/model_acp.go`) with the
  store in `internal/acpmodelcache`, so every client (app, web, CLI) shares it.
- **Key:** agent, account and the agent CLI's version. The version comes from
  `<command> --version` run through the bounded, output-capped probe runner
  `setup agents` uses (`runCLIProbe`); no session is opened to learn it. If the
  version cannot be determined the cache is a miss and nothing is written; the
  live result is still returned.
- **TTL:** 12 hours, from the entry's `fetched_at`. A future-dated entry is a miss.
- **File:** `<support>/acp_model_cache/<hash>.json` (hash of the key, so no
  agent, account or version text reaches the file system). Schema 1, additive:
  `schema, agent, account, version, fetched_at, status, models, model_labels,
  current_model`. Written with `store.WriteAtomic`, 0600 file in a 0700 folder.
- **Resilience:** an unparsable file is renamed to `<name>.corrupt` and read as a
  miss. A file stamped with a newer schema is a miss and is never overwritten.
- **What is cached:** successful observations (`available` or `empty`). When
  Copilot opens the session but omits its catalog, the cache stores an empty
  observation. The CLI still reports `unavailable` and tells the owner they
  can type a model ID. Launch, authentication, and transport errors remain
  uncached.
- **Privacy:** the file holds model ids and display labels only. No
  conversation, prompt, path or credential, so it needs no privacy gate.

## Wire

`model --agent <preset> --json` keeps every existing field. Two additive fields:
`catalog_source` (`live` or `cache`) and `fetched_at` (RFC 3339, when the list was
actually observed; omitted when the read failed). The text output is
unchanged except one stderr line saying the list came from the cache and its age.

## Refresh

`--refresh` skips the cache read for that run and writes the fresh result. It is
a usage error (exit 2, clean stdout) with any agent that is not an ACP preset
and without `--agent`.

## What the app does

Automatic refreshes (launch, tab open, after sign-in, the 60-second throttle)
send no flag and so hit the cache. Only an explicit owner action, the model
menu's Refresh button, sends `--refresh`.

## Unchanged

The 26 existing empty sessions are not touched, deleted or cleaned by this
change, and nothing reads or writes the real `~/.copilot`.
