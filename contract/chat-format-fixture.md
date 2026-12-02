# Release check

This reply exercises every chat formatting element each client must render.

The build is **green** on main, the flaky test is *quarantined*, and the
verb to rerun it is `commandem slot run`.

```bash
commandem slot run --label check -- go test ./internal/rules
```

Steps to land:

1. Run the focused tests.
2. Read the diff.
3. Land the batch.

What changed:

- Web renders tables.
- iOS renders bubbles as markdown.
- Android follows the same fixture.

| Client | Tables | Options |
|---|---|---|
| Web | yes | yes |
| iOS | yes | yes |

See the [testing guide](https://commandem.ai/guide-testing.html) for details.

```options
Land the batch now
Rerun the tests first
```
