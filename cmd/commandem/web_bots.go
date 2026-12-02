package main

// web_bots.go: the read-only Bots list for the phone and web clients.
// GET /api/bots lists squadron templates (shipped and the owner's own) and
// Loadout names, from the same stores the Mac's Bots section reads
// (internal/swarmtemplate, internal/loadout). There is no write route and no
// body parameter: templates and Loadouts are authored on the Mac. Account,
// model and notes of a Loadout are deliberately not sent.

import (
	"net/http"

	"github.com/CommandemAI/commandem/internal/contract"
	"github.com/CommandemAI/commandem/internal/loadout"
	"github.com/CommandemAI/commandem/internal/swarmtemplate"
)

// botsLoadoutsUnreadable is what phone clients see when the Loadouts file
// cannot be read; the detail stays on the Mac.
const botsLoadoutsUnreadable = "The Loadouts file could not be read on your Mac."

func (s *webServer) handleBots(w http.ResponseWriter, _ *http.Request) {
	rows, err := swarmtemplate.Open().ListReadOnlyWithBuiltins()
	if err != nil {
		webJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not list templates"})
		return
	}
	out := contract.BotsResponse{
		Templates: make([]contract.BotTemplate, 0, len(rows)),
		Loadouts:  []contract.BotLoadout{},
	}
	for _, r := range rows {
		out.Templates = append(out.Templates, contract.BotTemplate{
			Name: r.Name, Description: r.Description, Version: r.Latest.Version,
			Builtin: r.Builtin, ShadowsBuiltin: r.ShadowsBuiltin,
		})
	}
	// LoadFrom never writes; an unreadable file is reported, not repaired, and
	// does not hide the templates.
	f, err := loadout.Load()
	if err != nil {
		// A fixed message: err.Error() can carry the support-dir path and the
		// parser's text, which a phone client has no business seeing.
		out.LoadoutsError = botsLoadoutsUnreadable
	} else {
		for _, l := range f.Loadouts {
			out.Loadouts = append(out.Loadouts, contract.BotLoadout{ID: l.ID, Name: l.Name, BuiltIn: l.BuiltIn, Agent: l.Agent})
		}
	}
	webJSON(w, http.StatusOK, out)
}
