package teamclient

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/CommandemAI/commandem/internal/teamboard"
)

const viewSchema = 1

// WorkspaceView is safe for a shell to render from cache.
type WorkspaceView struct {
	SchemaVersion        int    `json:"schema_version"`
	Workspace            string `json:"workspace"`
	Server               string `json:"server"`
	Label                string `json:"label,omitempty"`
	Role                 string `json:"role,omitempty"`
	Device               string `json:"device,omitempty"`
	Fingerprint          string `json:"fingerprint,omitempty"`
	RotationPendingSince string `json:"rotation_pending_since,omitempty"`
	PulledAt             string `json:"pulled_at,omitempty"`
}

type BoardView struct {
	SchemaVersion int             `json:"schema_version"`
	Workspace     string          `json:"workspace"`
	Slot          string          `json:"slot"`
	Device        string          `json:"device"`
	Subject       string          `json:"subject"`
	Seq           uint64          `json:"seq"`
	Epoch         uint64          `json:"epoch"`
	PublishedAt   string          `json:"published_at"`
	FrozenAt      string          `json:"frozen_at,omitempty"`
	NewerSchema   bool            `json:"newer_schema,omitempty"`
	Board         teamboard.Board `json:"board"`
}

type WorkspaceResult struct {
	Org WorkspaceView `json:"org"`
}

type WorkspacesResult struct {
	Orgs []WorkspaceView `json:"orgs"`
}

type BoardResult struct {
	Board BoardView `json:"board"`
}

type BoardsResult struct {
	Boards []BoardView `json:"boards"`
}

const maxCacheMissions = 5000
const maxCacheSteps = 5000

// sanitizeDocument limits what untrusted teammate text reaches a renderer.
// The cache is consumed only by org read surfaces.
func sanitizeDocument(raw []byte) (teamboard.Board, bool, error) {
	var doc teamboard.Board
	if err := json.Unmarshal(raw, &doc); err != nil {
		return doc, false, errors.New("invalid board document")
	}
	if doc.SchemaVersion < 1 {
		return doc, false, errors.New("board has no supported schema version")
	}
	newer := doc.SchemaVersion > viewSchema
	doc.Missions = doc.Missions[:min(len(doc.Missions), maxCacheMissions)]
	stepsLeft := maxCacheSteps
	for i := range doc.Missions {
		m := &doc.Missions[i]
		m.ID, m.Status, m.Stage = clean(m.ID, 120), clean(m.Status, 120), clean(m.Stage, 120)
		m.StageReason, m.DoneBasis, m.KnownBy = clean(m.StageReason, 120), clean(m.DoneBasis, 120), clean(m.KnownBy, 120)
		m.Title = clean(m.Title, teamboard.MaxTitleChars)
		m.Steps = m.Steps[:min(len(m.Steps), stepsLeft)]
		stepsLeft -= len(m.Steps)
		for j := range m.Steps {
			s := &m.Steps[j]
			s.ID, s.Kind, s.State = clean(s.ID, 120), clean(s.Kind, 120), clean(s.State, 120)
			s.Asked, s.AnsweredAt, s.Title = clean(s.Asked, 64), clean(s.AnsweredAt, 64), clean(s.Title, teamboard.MaxTitleChars)
		}
		if m.Steps == nil {
			m.Steps = []teamboard.Step{}
		}
	}
	doc.Runs = doc.Runs[:min(len(doc.Runs), teamboard.MaxRuns)]
	for i := range doc.Runs {
		r := &doc.Runs[i]
		r.RunID, r.MissionRef, r.Kind, r.State = clean(r.RunID, 120), clean(r.MissionRef, 120), clean(r.Kind, 120), clean(r.State, 120)
		r.Agent, r.Model, r.CheckOutcome = clean(r.Agent, 120), clean(r.Model, 120), clean(r.CheckOutcome, 120)
		r.Started, r.Ended, r.LandedSHA = clean(r.Started, 64), clean(r.Ended, 64), clean(r.LandedSHA, 64)
	}
	if doc.Usage != nil {
		rows := (*doc.Usage)[:min(len(*doc.Usage), teamboard.MaxRuns)]
		for i := range rows {
			rows[i].Provider = clean(rows[i].Provider, 120)
		}
		doc.Usage = &rows
	}
	if doc.Missions == nil {
		doc.Missions = []teamboard.Mission{}
	}
	if doc.Runs == nil {
		doc.Runs = []teamboard.Run{}
	}
	return doc, newer, nil
}

func clean(s string, limit int) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) {
			continue
		}
		if limit == 0 {
			break
		}
		b.WriteRune(r)
		limit--
	}
	return b.String()
}

func orderedBoards(boards map[string]BoardView) []BoardView {
	out := make([]BoardView, 0, len(boards))
	for _, board := range boards {
		out = append(out, board)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Slot != b.Slot {
			return a.Slot < b.Slot
		}
		return a.Device < b.Device
	})
	return out
}

func timestamp(s string) (string, error) {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return "", fmt.Errorf("invalid team server timestamp")
	}
	return t.UTC().Format(time.RFC3339Nano), nil
}
