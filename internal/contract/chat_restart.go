package contract

// Chat restart wire names mirror chat_restart in contract/vocab.json: the
// proxy event that asks the app to restart a chat with a brief, and the
// automatic reason the brief's first turn carries.
const (
	ChatRestartEvent           = "restart_requested"
	ChatRestartAutomaticReason = "restart_brief"
)
