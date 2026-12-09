package main

// Admiral from a paired phone or the web client (Mission m-5ff993a5, slice
// Go3): a read of where the registered @admiral lane stands, and a way to
// stage one message for it. Neither route returns or logs transcript content.
//
// Framing of a say (decision, 2026-12-01): the note is staged as a DEVICE
// note, not an owner-origin note. The existing owner rule (announceOwnerDecision)
// stamps from_owner only for a person the CLI confirmed at a terminal, or for
// the app's own UI through --as-owner; this server sees only a bearer token,
// which it cannot tie to a person, and a leaked device token must not be able
// to speak to the Admiral with the owner's authority. The Admiral therefore
// receives "[note] Via paired device: ..." with no authority claim, and an
// owner decision still goes through the structured steps answer, never free
// text. A delivered announce also never counts as the owner's answer to a step
// (ownerask.FindAnswer treats the announce wire prefix as injected).

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/contract"
	"github.com/CommandemAI/commandem/internal/support"
)

// admiralSayMaxBytes caps one say. Smaller than the named-note limit so the
// framing prefix always fits.
const admiralSayMaxBytes = 4000

// admiralSayPrefix is the device framing; it claims no authority.
const admiralSayPrefix = "Via paired device: "

// admiralLaneState reads the registered @admiral binding and the app's lane
// ledger. A variable so tests can supply a fake.
var admiralLaneState = readAdmiralLaneState

func readAdmiralLaneState() contract.AdmiralLaneResponse {
	out := contract.AdmiralLaneResponse{SchemaVersion: 1}
	b, err := announce.LookupName(admiralRegisteredName)
	if err != nil {
		return out
	}
	out.Registered = true
	out.Project = b.Project
	snap, err := chatlanes.Read(support.InspectionPath("chat_processes.json"))
	if err != nil {
		return out
	}
	for _, l := range snap.Lanes {
		if l.Project == nil || l.PreferenceKey == nil || *l.Project != b.Project || !announce.SameLaneKey(*l.PreferenceKey, b.PreferenceKey) {
			continue
		}
		out.Live = true
		if l.State == chatlanes.StateBusy {
			out.Busy = true
		}
		if l.SessionID != nil && *l.SessionID != "" && out.SessionID == "" {
			out.SessionID = *l.SessionID
		}
	}
	return out
}

func (s *webServer) handleAdmiral(w http.ResponseWriter, _ *http.Request) {
	webJSON(w, http.StatusOK, admiralLaneState())
}

func (s *webServer) handleAdmiralSay(w http.ResponseWriter, r *http.Request) {
	fail := func(code int, msg string) {
		webJSON(w, code, contract.AdmiralSayResponse{SchemaVersion: 1, Error: msg})
	}
	if !s.cfg.AllowDispatch {
		fail(http.StatusForbidden, "messaging the Admiral is disabled; start `commandem web` with --allow-dispatch to enable it")
		return
	}
	// One extra byte of room so an over-cap body is refused, not truncated.
	raw, err := io.ReadAll(io.LimitReader(r.Body, admiralSayMaxBytes*2+1024))
	if err != nil {
		fail(http.StatusBadRequest, "bad body")
		return
	}
	var req contract.AdmiralSayRequest
	if json.Unmarshal(raw, &req) != nil {
		fail(http.StatusBadRequest, "invalid JSON")
		return
	}
	text := strings.TrimSpace(req.Text)
	switch {
	case text == "":
		fail(http.StatusBadRequest, "text is required")
		return
	case len(text) > admiralSayMaxBytes:
		fail(http.StatusRequestEntityTooLarge, "text is too long")
		return
	case !utf8.ValidString(text):
		fail(http.StatusBadRequest, "text must be valid UTF-8")
		return
	}
	if !admiralLaneState().Registered {
		fail(http.StatusConflict, "the Admiral chat is not registered; open it in the Commandem app first")
		return
	}
	rec := announce.Record{ID: newAnnounceID(), Message: admiralSayPrefix + text, To: "@" + admiralRegisteredName}
	stored, err := announce.StageNamed(admiralRegisteredName, rec, time.Now().UTC())
	if err != nil {
		logWebReadFailure("stage paired Admiral note", err)
		fail(http.StatusConflict, "Could not send the note. Open the Admiral in Commandem and check for it before trying again.")
		return
	}
	webJSON(w, http.StatusOK, contract.AdmiralSayResponse{SchemaVersion: 1, OK: true, ID: stored.ID})
}
