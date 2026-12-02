package contract

// This file covers the read-only Bots list: GET /api/bots
// (cmd/commandem/web_bots.go). It lists the squadron templates (the shipped
// built-ins plus the owner's own) and the Loadout names, so a phone or web
// client can show what the Mac's Bots section shows. Read-only: there is no
// write route; templates and Loadouts are authored on the Mac.

// BotTemplate is one squadron template row: its latest version, plus whether
// it ships with the binary or is the owner's own.
type BotTemplate struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	// Version is the latest saved version number (shipped templates are 1).
	Version int `json:"version"`
	// Builtin marks a template shipped with the binary.
	Builtin bool `json:"builtin"`
	// ShadowsBuiltin marks an owner template whose name hides a built-in.
	ShadowsBuiltin bool `json:"shadows_builtin,omitempty"`
}

// BotLoadout is one Loadout, by name only. Account, model and notes stay on
// the Mac.
type BotLoadout struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	BuiltIn bool   `json:"built_in,omitempty"`
	Agent   string `json:"agent,omitempty"`
}

// BotsResponse is the body of GET /api/bots. Templates and Loadouts read
// independently: an unreadable Loadouts file leaves Templates intact and sets
// LoadoutsError, so one bad file never blanks the other list.
type BotsResponse struct {
	Templates     []BotTemplate `json:"templates"`
	Loadouts      []BotLoadout  `json:"loadouts"`
	LoadoutsError string        `json:"loadouts_error,omitempty"`
}
