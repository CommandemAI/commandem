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
	// --- agent queue: the staged/queued confirmations (enqueue) ---
	"agent.enqueued": {
		"en": "commandem: queued %s for %s (mode %s, run %s).",
		"es": "commandem: %s en cola para %s (modo %s, run %s).",
		"de": "commandem: %s für %s eingereiht (Modus %s, Run %s).",
	},
	"agent.enqueued_hint": {
		"en": "commandem: inspect with `commandem queue`; nothing runs until `commandem runner`.",
		"es": "commandem: revisa con `commandem queue`; nada se ejecuta hasta `commandem runner`.",
		"de": "commandem: mit `commandem queue` prüfen; nichts läuft, bis `commandem runner` startet.",
	},
	"agent.enqueued_for": {
		"en": "commandem: queued for %s (mode %s, run %s).",
		"es": "commandem: en cola para %s (modo %s, run %s).",
		"de": "commandem: für %s eingereiht (Modus %s, Run %s).",
	},
	"agent.enqueued_summary": {
		"en": "commandem: queued %d task(s). `commandem queue` to review; nothing runs until `commandem runner`.",
		"es": "commandem: %d tarea(s) en cola. Revisa con `commandem queue`; nada se ejecuta hasta `commandem runner`.",
		"de": "commandem: %d Aufgabe(n) eingereiht. Mit `commandem queue` prüfen; nichts läuft, bis `commandem runner` startet.",
	},
	// --- design intake: the staging confirmation ---
	"design.staged": {
		"en": "commandem: staged the design task for %s (mode %s, run %s).",
		"es": "commandem: tarea de diseño preparada para %s (modo %s, run %s).",
		"de": "commandem: Design-Aufgabe für %s vorgemerkt (Modus %s, Run %s).",
	},
	"design.staged_hint": {
		"en": "commandem: inspect with `commandem queue`; nothing runs until `commandem runner` (or approve it from the app).",
		"es": "commandem: revisa con `commandem queue`; nada se ejecuta hasta `commandem runner` (o apruébala desde la app).",
		"de": "commandem: mit `commandem queue` prüfen; nichts läuft, bis `commandem runner` startet (oder in der App genehmigen).",
	},
	// --- conduct: the plan header + dispatch/confirm lines. The confirm text
	// is three physical lines, kept as three keys so the English stays
	// byte-identical to the literals it replaced (translators: the three
	// templates form ONE sentence).
	"conduct.plan_header": {
		"en": "commandem: conduct -- %d assignment(s) from %d candidate project(s), up to %d concurrent, each isolated in its own worktree:",
		"es": "commandem: conduct -- %d asignación(es) de %d proyecto(s) candidato(s), hasta %d en paralelo, cada una aislada en su propio worktree:",
		"de": "commandem: conduct -- %d Zuweisung(en) aus %d Kandidaten-Projekt(en), bis zu %d parallel, jede isoliert im eigenen Worktree:",
	},
	"conduct.dispatching": {
		"en": "commandem: conducting %d project(s) (fan-out %d)...",
		"es": "commandem: dirigiendo %d proyecto(s) (fan-out %d)...",
		"de": "commandem: dirigiere %d Projekt(e) (Fan-out %d)...",
	},
	"conduct.confirm_1": {
		"en": "commandem: this runs %d UNATTENDED claude agents (up to %d at once), one per project, auto-approving",
		"es": "commandem: esto ejecuta %d agentes claude DESATENDIDOS (hasta %d a la vez), uno por proyecto, aprobando automáticamente",
		"de": "commandem: dies startet %d UNBEAUFSICHTIGTE claude-Agenten (bis zu %d gleichzeitig), einen pro Projekt, mit automatischer Freigabe",
	},
	"conduct.confirm_2": {
		"en": "  every tool (bypassPermissions) under the egress denylist floor. Each runs in an isolated",
		"es": "  cada herramienta (bypassPermissions) bajo el piso de la denylist de egreso. Cada uno corre en una",
		"de": "  jedes Tools (bypassPermissions) unter der Egress-Denylist. Jeder läuft in einem isolierten",
	},
	"conduct.confirm_3": {
		"en": "  worktree branch in its own repo, which you review afterward. It spends Claude quota.",
		"es": "  rama de worktree aislada en su propio repo, que revisas después. Consume cuota de Claude.",
		"de": "  Worktree-Branch im eigenen Repo, den du danach prüfst. Es verbraucht Claude-Kontingent.",
	},
	// The y/N prompt (note the trailing space; the answer is typed on the
	// same line). The y/N letters stay English -- confirmYes() parses them.
	"confirm.proceed": {
		"en": "Proceed? [y/N] ",
		"es": "¿Continuar? [y/N] ",
		"de": "Fortfahren? [y/N] ",
	},
	// --- kill: the targeted fleet-worker outcome line ---
	"kill.fleet_worker": {
		"en": "commandem: %s is a fleet worker; marked killed, stops at its next turn boundary.",
		"es": "commandem: %s es un worker de la flota; marcado como terminado, se detiene en su próximo límite de turno.",
		"de": "commandem: %s ist ein Flotten-Worker; als beendet markiert, stoppt an der nächsten Turn-Grenze.",
	},
}
