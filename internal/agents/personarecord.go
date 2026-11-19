package agents

// Which Persona a provider session was created with. Codex bakes the persona
// into the session at creation and ignores a later instruction field on resume,
// and Antigravity applies --agent only when a conversation is created, so the
// proxy must know what a session already carries to decide between "nothing to
// do", "append a persona-update item" and "refuse". The record holds only the
// slug and a content hash, never the persona text, and lives in the support
// directory (0600, atomic write, quarantine on corruption, bounded).

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// PersonaRecord is what one session was created or last updated with. An empty
// Hash means "created with no persona".
type PersonaRecord struct {
	Slug string `json:"slug,omitempty"`
	Hash string `json:"hash"`
	At   string `json:"at"`
	// Swapped (Claude only, additive): the persona was changed on an existing
	// session, so the session's own system prompt still carries the ORIGINAL
	// persona and the current one reached it as a conversation message. It
	// stays set for the life of the session so a relaunch keeps the label
	// honest.
	Swapped bool `json:"swapped,omitempty"`
}

type personaRecordFile struct {
	SchemaVersion int                      `json:"schema_version"`
	Sessions      map[string]PersonaRecord `json:"sessions"`
}

const personaRecordSchema = 1
const personaRecordMax = 2000

// personaHash identifies a persona's delivered content: its instructions and
// its canonical tool limit. Empty for no persona.
func personaHash(p *ChatPersona) string {
	if p == nil {
		return ""
	}
	caps := append([]string(nil), p.Capabilities...)
	sort.Strings(caps)
	h := sha256.New()
	h.Write([]byte(strings.TrimSpace(p.System)))
	h.Write([]byte{0})
	h.Write([]byte(strings.Join(caps, ",")))
	h.Write([]byte{0})
	if p.limited() {
		h.Write([]byte("limited"))
	}
	if p.DeclaresMCP {
		h.Write([]byte("mcp:" + strings.Join(p.MCPAllowed, ",")))
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

func personaRecordPath() string { return support.Path("chat_persona_sessions.json") }

func personaRecordKey(engine, session string) string { return engine + ":" + session }

func readPersonaRecords(path string) personaRecordFile {
	f := personaRecordFile{SchemaVersion: personaRecordSchema, Sessions: map[string]PersonaRecord{}}
	b, err := os.ReadFile(path)
	if err != nil {
		return f
	}
	var in personaRecordFile
	if json.Unmarshal(b, &in) != nil {
		// Corrupt: keep the bytes for recovery and continue empty.
		_, _ = store.QuarantineCorrupt(path)
		return f
	}
	if in.Sessions != nil {
		f.Sessions = in.Sessions
	}
	f.SchemaVersion = in.SchemaVersion
	return f
}

// LookupPersonaRecord returns the record for a session, if one exists.
func LookupPersonaRecord(engine, session string) (PersonaRecord, bool) {
	if session == "" {
		return PersonaRecord{}, false
	}
	r, ok := readPersonaRecords(personaRecordPath()).Sessions[personaRecordKey(engine, session)]
	return r, ok
}

// SavePersonaRecord records what a session now carries. A file written by a
// newer binary (schema above ours) is never rewritten.
func SavePersonaRecord(engine, session string, p *ChatPersona) error {
	return savePersonaRecord(engine, session, p, false)
}

// savePersonaRecord is SavePersonaRecord with the Claude swap marker. A marker
// already on the session's record is never cleared.
func savePersonaRecord(engine, session string, p *ChatPersona, swapped bool) error {
	if session == "" {
		return nil
	}
	path := personaRecordPath()
	return store.WithLock(path, func() error {
		f := readPersonaRecords(path)
		if f.SchemaVersion > personaRecordSchema {
			return nil
		}
		f.SchemaVersion = personaRecordSchema
		rec := PersonaRecord{Hash: personaHash(p), At: time.Now().UTC().Format(time.RFC3339)}
		if p != nil {
			rec.Slug = p.Slug
		}
		rec.Swapped = swapped || f.Sessions[personaRecordKey(engine, session)].Swapped
		f.Sessions[personaRecordKey(engine, session)] = rec
		if len(f.Sessions) > personaRecordMax {
			type kv struct {
				k string
				t string
			}
			var all []kv
			for k, v := range f.Sessions {
				all = append(all, kv{k, v.At})
			}
			sort.Slice(all, func(i, j int) bool { return all[i].t < all[j].t })
			for _, e := range all[:len(all)-personaRecordMax] {
				delete(f.Sessions, e.k)
			}
		}
		out, err := json.Marshal(f)
		if err != nil {
			return err
		}
		return store.WriteAtomic(path, out, 0o600)
	})
}
