package contract

// Chat mode display labels mirror chat_mode_display_labels in contract/vocab.json.
// Mode and autonomy values on the wire and in preferences use separate vocabularies.
const (
	ChatModeLabelGuardedAuto = "Custom auto (guarded)"
	ChatModeLabelFullAuto    = "Custom auto"
	ChatModeLabelGeminiYOLO  = "YOLO"
	ChatModeLabelClaudeAuto  = "Auto (Claude decides)"

	ChatModeLabelAntigravityFullAutoPreview = "Custom auto (Preview)"
)
