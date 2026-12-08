package agentspec

// CapabilityStatus distinguishes an adapter feature from a vendor capability.
type CapabilityStatus string

const (
	CapabilitySupported   CapabilityStatus = "supported"
	CapabilityConditional CapabilityStatus = "conditional"
	CapabilityUnsupported CapabilityStatus = "not supported"
)

// Capability records one selector or feature on a specific adapter route.
// Vendor describes documented inputs, while Adapter describes what Commandem
// actually passes or negotiates. This record does not authorize a launch.
type Capability struct {
	ID      string
	Label   string
	Status  CapabilityStatus
	Vendor  string
	Adapter string
}

// HelpOption is a case-sensitive option advertised by a specific help command.
// A nil Choices slice means help does not advertise a complete enumeration.
type HelpOption struct {
	Flag    string
	Choices []string
	Alias   string
}

type HelpRoute struct {
	Args        []string
	UsagePrefix string
	Commands    []string
	Options     []HelpOption
}

// EffortPreset maps a picker choice to optional model and reasoning overrides.
// Empty values preserve the selected model or the vendor's default effort.
type EffortPreset struct {
	ID     string
	Label  string
	Model  string
	Effort string
}

// GrokEffortPresets describes the intended picker choices using IDs from the
// installed account catalog. A preset is not a claim about grok.com internals.
func GrokEffortPresets() []EffortPreset {
	return []EffortPreset{
		{ID: "auto", Label: "Auto"},
		{ID: "fast", Label: "Fast", Model: "grok-4.7-build-fast"},
		{ID: "expert", Label: "Expert", Effort: "high"},
		{ID: "heavy", Label: "Heavy", Effort: "xhigh"},
	}
}

type ProviderCapabilities struct {
	ID            string
	Label         string
	Binary        string
	Version       string
	Route         string
	Modes         []Capability
	Options       []Capability
	Help          []HelpRoute
	EffortPresets []EffortPreset
}

// CapabilityRegistry returns independent versioned evidence records. Live
// model eligibility and protocol capabilities still require negotiation.
func CapabilityRegistry() []ProviderCapabilities {
	return []ProviderCapabilities{grokCapabilities(), antigravityCapabilities()}
}

func antigravityCapabilities() ProviderCapabilities {
	return ProviderCapabilities{
		ID: "antigravity", Label: "Antigravity", Binary: "agy",
		Version: "agy 1.5.1+",
		Route:   "agy --output-format stream-json --disable-slash-commands",
		Modes: []Capability{
			{ID: "default", Label: "Ask", Status: CapabilitySupported, Vendor: "Native `--sandbox`.", Adapter: "Commandem runs under macOS seatbelt confinement; approval gate disclosed as none until proven."},
			{ID: "acceptEdits", Label: "Edits", Status: CapabilitySupported, Vendor: "Native `--sandbox --mode accept-edits`.", Adapter: "Commandem runs under macOS seatbelt confinement."},
			{ID: "auto", Label: "Auto", Status: CapabilityUnsupported, Vendor: "Native auto is not an OS boundary.", Adapter: "Commandem refuses native `auto` on Antigravity."},
			{ID: "plan", Label: "Plan", Status: CapabilitySupported, Vendor: "Native `--mode plan` is inert with slash commands disabled.", Adapter: "Commandem enforces read-only Plan via its PreToolUse gate plus macOS seatbelt confinement."},
			{ID: "bypassPermissions", Label: "Native bypass", Status: CapabilitySupported, Vendor: "Native `--dangerously-skip-permissions`.", Adapter: "Commandem keeps interactive native bypass confined under macOS seatbelt (own workbench/project, announce/announce_acks/squadrons/slots, provider state, temp; fail closed)."},
			{ID: "yolo", Label: "YOLO (unconfined)", Status: CapabilityConditional, Vendor: "Native `--dangerously-skip-permissions` without OS sandbox.", Adapter: "Allowed only via the explicit two-key owner switch on a watched interactive turn with an independent gate; refused under COMMANDEM_AGENT_RUN or COMMANDEM_PLUGIN."},
		},
		Options: []Capability{
			{ID: "sandbox", Label: "Sandbox profile", Status: CapabilitySupported, Vendor: "Native `--sandbox` plus Commandem macOS seatbelt (`sandbox-exec`).", Adapter: "Commandem enforces seatbelt confinement on unattended and interactive native bypass turns and emits the shared SpawnDisclosure notice."},
			{ID: "writable-roots", Label: "Writable roots", Status: CapabilitySupported, Vendor: "Seatbelt profile roots.", Adapter: "Own workbench/project, minimal Commandem store subpaths (announce, announce_acks, announce_named, squadrons, slots), provider state, and per-turn temp scratch; support root, policy, and sibling workbenches stay read-only."},
			{ID: "model", Label: "Models", Status: CapabilityConditional, Vendor: "CLI `--model <MODEL>`.", Adapter: "Passed when explicitly selected; omitted for default."},
			{ID: "effort", Label: "Reasoning effort", Status: CapabilityConditional, Vendor: "CLI `--effort <EFFORT>`.", Adapter: "Passed when explicitly selected; omitted for default."},
			{ID: "resume", Label: "Resume", Status: CapabilitySupported, Vendor: "CLI `--conversation <ID>`.", Adapter: "Passed on resume; `--new-project` used on new conversations."},
		},
	}
}

func grokCapabilities() ProviderCapabilities {
	return ProviderCapabilities{
		ID: "grok", Label: "Grok Build", Binary: "grok",
		Version:       "grok 1.0.100 (a43f92cc35ed) [stable]",
		Route:         "grok [root options] agent --no-leader [agent options] stdio (ACP)",
		EffortPresets: GrokEffortPresets(),
		Modes: []Capability{
			{ID: "default", Label: "Ask", Status: CapabilitySupported, Vendor: "Root help: `--permission-mode default`.", Adapter: "Commandem leaves the vendor mode flag unset and gates delivered ACP permission requests."},
			{ID: "acceptEdits", Label: "Edits", Status: CapabilityUnsupported, Vendor: "Root help: `--permission-mode acceptEdits`.", Adapter: "Commandem refuses Edits on this route."},
			{ID: "auto", Label: "Auto", Status: CapabilityUnsupported, Vendor: "Root help: `--permission-mode auto`.", Adapter: "Commandem refuses Auto on this route."},
			{ID: "plan", Label: "Plan", Status: CapabilityUnsupported, Vendor: "Root help: `--permission-mode plan`.", Adapter: "Commandem refuses Plan on this route."},
			{ID: "dontAsk", Label: "Don't ask", Status: CapabilityUnsupported, Vendor: "Root help: `--permission-mode dontAsk`.", Adapter: "Commandem has no matching Grok choice."},
			{ID: "bypassPermissions", Label: "Custom auto (native bypass)", Status: CapabilitySupported, Vendor: "Root help also lists native `--permission-mode bypassPermissions`.", Adapter: "Commandem auto-allows ordinary operations that reach its approval gate. Owner rules and the deny floor still apply to delivered requests. The native mode flag stays unset."},
			{ID: "yolo", Label: "YOLO", Status: CapabilityUnsupported, Vendor: "Native bypass is advertised as `--permission-mode bypassPermissions` at the root, and `agent --always-approve` is also advertised.", Adapter: "Commandem does not offer a separate Grok choice that lifts its approval gate."},
		},
		Options: []Capability{
			{ID: "effort", Label: "Reasoning effort", Status: CapabilityUnsupported, Vendor: "Agent help: `--reasoning-effort <EFFORT>`, alias `--effort`. Bundled docs list `none`, `minimal`, `low`, `medium`, `high`, `xhigh`, `max` and per-model menu IDs. Help does not enumerate values. The installed account catalog reports `low`, `medium`, `high`, and `xhigh` as both IDs and wire values for all three listed models, with `high` as their advertised default.", Adapter: "Commandem refuses explicit effort on this route. The default omits the flag. Picker presets are pending."},
			{ID: "model", Label: "Models", Status: CapabilityConditional, Vendor: "Agent help: `--model <MODEL>`. Root help advertises the `models` subcommand for discovery. The installed account catalog lists `grok-4.7` (default), `grok-4.7-build-fast`, and `grok-4.6`.", Adapter: "Commandem uses the account's discovery results where available, passes an explicit ID as `agent --model <MODEL> stdio` and omits the flag for the default."},
			{ID: "sandbox", Label: "Sandbox profile", Status: CapabilitySupported, Vendor: "Root help: `--sandbox <PROFILE>` with `enabled` and `disabled` aliases. Bundled docs list `off`, `workspace`, `devbox`, `read-only`, `strict`, `minimal` and named profiles in `sandbox.toml`.", Adapter: "Commandem passes `--sandbox workspace`. Real-provider enforcement is unverified."},
			{ID: "writable-roots", Label: "Writable roots", Status: CapabilityUnsupported, Vendor: "Bundled sandbox guide: `profiles.<name>.read_write` in `sandbox.toml`. Root `--add-dir <DIR>` adds workspace context.", Adapter: "Commandem passes `--add-dir` for scoped Commandem directories. That flag alone does not grant write access."},
			{ID: "resume", Label: "Resume", Status: CapabilityConditional, Vendor: "Root help: `--resume [<SESSION_ID_OR_TITLE>]`. ACP uses `session/load`.", Adapter: "Commandem loads an explicit session when the peer advertises that capability. It does not pass `--resume`."},
			{ID: "images", Label: "Images", Status: CapabilityConditional, Vendor: "Help does not show a native image flag for this route. ACP advertises `promptCapabilities.image`.", Adapter: "A watched turn sends ACP image content only when the peer advertises image support."},
		},
		Help: []HelpRoute{
			{Args: []string{"--help"}, Commands: []string{"agent", "models"}, Options: []HelpOption{
				{Flag: "--permission-mode", Choices: []string{"default", "acceptEdits", "auto", "dontAsk", "bypassPermissions", "plan"}},
				{Flag: "--sandbox"}, {Flag: "--add-dir"}, {Flag: "--resume"},
			}},
			{Args: []string{"agent", "--help"}, UsagePrefix: "grok agent [", Commands: []string{"stdio"}, Options: []HelpOption{
				{Flag: "--model"}, {Flag: "--reasoning-effort", Alias: "--effort"}, {Flag: "--no-leader"}, {Flag: "--always-approve"},
			}},
			{Args: []string{"agent", "stdio", "--help"}, UsagePrefix: "grok agent stdio ["},
		},
	}
}
