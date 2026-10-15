package app.commandem.android.data

// Aliases to canonical generated payloads, never a second handwritten wire
// schema. The UI models remain presentation types (timestamps/buckets/counts).
internal typealias WireInboxItem = app.commandem.android.contract.inbox.Item
internal typealias WireInboxResponse = app.commandem.android.contract.inbox.Inbox
internal typealias WireRun = app.commandem.android.contract.queue.Run
internal typealias WireQueueResponse = app.commandem.android.contract.queue.Queue
internal typealias WireProjectDetail = app.commandem.android.contract.project.Project
internal typealias WireDispatchRequest = app.commandem.android.contract.dispatch_request.DispatchRequest
internal typealias WireDispatchResponse = app.commandem.android.contract.dispatch.Dispatch
