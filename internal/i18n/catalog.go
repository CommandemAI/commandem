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
		"en": "polaris: queued %s for %s (mode %s, run %s).",
		"es": "polaris: %s en cola para %s (modo %s, run %s).",
		"de": "polaris: %s für %s eingereiht (Modus %s, Run %s).",
	},
	"agent.enqueued_hint": {
		"en": "polaris: inspect with `polaris queue`; nothing runs until `polaris runner`.",
		"es": "polaris: revisa con `polaris queue`; nada se ejecuta hasta `polaris runner`.",
		"de": "polaris: mit `polaris queue` prüfen; nichts läuft, bis `polaris runner` startet.",
	},
	"agent.enqueued_for": {
		"en": "polaris: queued for %s (mode %s, run %s).",
		"es": "polaris: en cola para %s (modo %s, run %s).",
		"de": "polaris: für %s eingereiht (Modus %s, Run %s).",
	},
	"agent.enqueued_summary": {
		"en": "polaris: queued %d task(s). `polaris queue` to review; nothing runs until `polaris runner`.",
		"es": "polaris: %d tarea(s) en cola. Revisa con `polaris queue`; nada se ejecuta hasta `polaris runner`.",
		"de": "polaris: %d Aufgabe(n) eingereiht. Mit `polaris queue` prüfen; nichts läuft, bis `polaris runner` startet.",
	},
	// --- design intake: the staging confirmation ---
	"design.staged": {
		"en": "polaris: staged the design task for %s (mode %s, run %s).",
		"es": "polaris: tarea de diseño preparada para %s (modo %s, run %s).",
		"de": "polaris: Design-Aufgabe für %s vorgemerkt (Modus %s, Run %s).",
	},
	"design.staged_hint": {
		"en": "polaris: inspect with `polaris queue`; nothing runs until `polaris runner` (or approve it from the app).",
		"es": "polaris: revisa con `polaris queue`; nada se ejecuta hasta `polaris runner` (o apruébala desde la app).",
		"de": "polaris: mit `polaris queue` prüfen; nichts läuft, bis `polaris runner` startet (oder in der App genehmigen).",
	},
	// --- conduct: the plan header + dispatch/confirm lines. The confirm text
	// is three physical lines, kept as three keys so the English stays
	// byte-identical to the literals it replaced (translators: the three
	// templates form ONE sentence).
	"conduct.plan_header": {
		"en": "polaris: conduct -- %d assignment(s) from %d candidate project(s), up to %d concurrent, each isolated in its own worktree:",
		"es": "polaris: conduct -- %d asignación(es) de %d proyecto(s) candidato(s), hasta %d en paralelo, cada una aislada en su propio worktree:",
		"de": "polaris: conduct -- %d Zuweisung(en) aus %d Kandidaten-Projekt(en), bis zu %d parallel, jede isoliert im eigenen Worktree:",
	},
	"conduct.dispatching": {
		"en": "polaris: conducting %d project(s) (fan-out %d)...",
		"es": "polaris: dirigiendo %d proyecto(s) (fan-out %d)...",
		"de": "polaris: dirigiere %d Projekt(e) (Fan-out %d)...",
	},
	"conduct.confirm_1": {
		"en": "polaris: this runs %d UNATTENDED claude agents (up to %d at once), one per project, auto-approving",
		"es": "polaris: esto ejecuta %d agentes claude DESATENDIDOS (hasta %d a la vez), uno por proyecto, aprobando automáticamente",
		"de": "polaris: dies startet %d UNBEAUFSICHTIGTE claude-Agenten (bis zu %d gleichzeitig), einen pro Projekt, mit automatischer Freigabe",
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
		"en": "polaris: %s is a fleet worker; marked killed, stops at its next turn boundary.",
		"es": "polaris: %s es un worker de la flota; marcado como terminado, se detiene en su próximo límite de turno.",
		"de": "polaris: %s ist ein Flotten-Worker; als beendet markiert, stoppt an der nächsten Turn-Grenze.",
	},
}
