package i18n

// messages is the catalog: a stable key -> locale -> fmt-template map. English
// ("en") is MANDATORY per key (the fallback). Keys are namespaced by area
// ("status.*") so the catalog stays navigable as it grows.
//
// English templates MUST stay byte-identical to the literal each one replaced,
// so default-locale output (and the golden/JSON contracts) are unchanged.
//
// Adding a locale = adding the third-key entries below. No code changes, no new
// keys required, partial coverage is fine (missing keys fall back to English).
// This is the intended community contribution path (see CONTRIBUTING).
var messages = map[string]map[string]string{
	// --- status: section headers + the muted footer ---
	"status.attention_header": {
		"en": "Needs attention (%d):",
		"es": "Requiere atención (%d):",
		"de": "Benötigt Aufmerksamkeit (%d):",
	},
	"status.active_header": {
		"en": "Active (%d):",
		"es": "Activo (%d):",
		"de": "Aktiv (%d):",
	},
	"status.idle_header": {
		"en": "Idle (%d): %s",
		"es": "Inactivo (%d): %s",
		"de": "Inaktiv (%d): %s",
	},
	"status.muted": {
		"en": "Muted: %s",
		"es": "Silenciado: %s",
		"de": "Stummgeschaltet: %s",
	},
	// acked / snoozed are pluralized (Spanish agrees in number; English uses
	// one form for both, which the two identical entries preserve).
	"status.acked.one": {
		"en": "%d acked",
		"es": "%d confirmado",
		"de": "%d bestätigt",
	},
	"status.acked.other": {
		"en": "%d acked",
		"es": "%d confirmados",
		"de": "%d bestätigt",
	},
	"status.snoozed.one": {
		"en": "%d snoozed",
		"es": "%d pospuesto",
		"de": "%d zurückgestellt",
	},
	"status.snoozed.other": {
		"en": "%d snoozed",
		"es": "%d pospuestos",
		"de": "%d zurückgestellt",
	},
}
