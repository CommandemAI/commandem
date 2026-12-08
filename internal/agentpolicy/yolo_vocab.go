package agentpolicy

// Wire vocabulary for the YOLO toggle (Mission m-9f0d252a, package YO-1),
// pinned against contract/vocab.json by cmd/commandem's contract test and by
// the Swift WireVocabTests. YOLO is not a chat mode; it is an owner-only toggle
// on Full auto. Scopes, expiries and end reasons live in internal/timedgrant
// because the machinery is shared; the publishing classes and the labels are
// YOLO's.

// Publishing classes: what "publishing and going public" means.
const (
	PublishPackage    = "package_publish"
	PublishRepoVis    = "repo_visibility"
	PublishPublicSite = "public_deploy"
)

// PublishingClasses lists the publishing vocabulary.
func PublishingClasses() []string {
	return []string{PublishPackage, PublishRepoVis, PublishPublicSite}
}

// YOLOLabels is the user-facing text, keyed by name. No em-dashes. A {time},
// {tabs} or {count} token is replaced by the client. Clients render these from
// contract/vocab.json; they carry no literal copy of their own.
func YOLOLabels() map[string]string {
	return map[string]string{
		"toggle":                  "YOLO",
		"toggle_caption":          "No approval cards, except a few catastrophic actions that always ask first. Lifts the guardrail list except publishing and going public. Every call is logged.",
		"sheet_title":             "Turn on YOLO?",
		"sheet_body":              "Agents will run blocked commands without asking, including other agent tools, history rewrites, remote shells, cloud tools, and changes to git hooks and agent settings. Your Deny rules still apply. Publishing and going public stay blocked when Commandem recognizes them. Erasing your home folder or a disk and changing Commandem's own permission files still ask you first. YOLO ends if Commandem restarts. Publishing checks are best effort: they read shell commands by name, so agent and MCP tools are not checked.",
		"sheet_confirm":           "Turn on YOLO",
		"sheet_cancel":            "Cancel",
		"scope_tab":               "This tab",
		"scope_fleet":             "Every tab",
		"ends_1h":                 "In 1 hour",
		"ends_4h":                 "In 4 hours",
		"ends_until_i_leave":      "When I leave",
		"ends_none":               "When I turn it off",
		"publishing_toggle":       "Include publishing and going public",
		"publishing_title":        "Allow publishing and going public?",
		"publishing_body":         "Until this ends, agents can publish packages, change repository visibility, and deploy to public sites without asking. These can be copied or indexed within seconds and cannot be undone.",
		"publishing_confirm_word": "publish",
		"publishing_confirm":      "Allow publishing",
		"badge":                   "YOLO {time}",
		"badge_until_leave":       "YOLO until you leave",
		"badge_publishing":        "YOLO + publishing",
		"bridge_chip":             "YOLO on: {tabs} tabs, {time} left",
		"bridge_turn_off":         "Turn off",
		"notice_start":            "YOLO is on for this tab until {time}. The guardrail list is lifted except publishing and going public. A few catastrophic actions still ask first. Every call is logged. Publishing checks are best effort: they read shell commands by name, so agent and MCP tools are not checked.",
		"notice_end":              "YOLO ended ({reason}). This tab is back to Custom auto.",
		"refusal_publishing":      "Blocked: publishing and going public stay off in YOLO. Turn on Include publishing and going public to allow it.",
		"receipt":                 "Ran under YOLO ({scope}, {expiry}). {count} calls allowed past the guardrail list.",
	}
}
