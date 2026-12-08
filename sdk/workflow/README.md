# Commandem Workflow SDK for Go

**PREVIEW.** Shipped with the 1.0.0-beta.1 preview. The Go API may change before
SDK 1.0; the wire format (`schema_version` 1) only grows additively. Commandem
Server, which this SDK talks to, is a loopback-only preview.

## What is not supported

- Any non-loopback listener or built-in TLS on the server (reach it through a
  tailnet or HTTPS front you run yourself).
- Multiple sources, tenants or organizations; roles; shared workspaces.
- Runners, dispatch, accept or dismiss actions, public status links.
- Status lookup by receipt, and TypeScript or Python SDKs.
- Automatic retries, redirects, or reading keys from environment or disk. The
  caller passes the key and decides when to retry.
- Importing `internal/` packages; the SDK is stdlib only.

Use `github.com/CommandemAI/commandem/sdk/workflow` from a website backend or an
internal Go service. It submits version 1 feedback to Commandem Server for
owner review.

```go
client, err := workflow.NewClient(gatewayURL, "feedback-site", key, nil)
if err != nil {
    return err
}
receipt, err := client.SubmitFeedback(ctx, "feedback-42", "The project list is hard to find.")
if err != nil {
    return err
}
fmt.Println(receipt.ID, receipt.Status)
```

Configure the source and signing key with the gateway administrator. Keep the
key on the backend. The local pilot defaults to `http://127.0.0.1:7380`. Use
HTTPS for a gateway reached over the network.

Choose an event ID once and save it with the message. A retry with the same ID
and message gets the original receipt. HTTP 409 means the gateway received the
same ID with a different payload. Use `errors.As` with `*workflow.HTTPError` to
read the status code. The package adds no automatic retries.

A `pending_review` receipt acknowledges that feedback was staged for review.
Project and workflow bindings come from the gateway's configuration.

## Wire vectors

`testdata/wire-vectors.json` defines the exact request bytes and HMAC-SHA256
signature for each case, plus accepted and rejected inputs. The SDK tests read
it; other SDKs and the server should read the same file.
