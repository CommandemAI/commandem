package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/activity"
	"github.com/CommandemAI/commandem/internal/contract"
	"github.com/CommandemAI/commandem/internal/registry"
)

const (
	projectNewsDefaultLimit = 5
	projectNewsMaxLimit     = 50
	projectNewsResponseCap  = 1 << 20
	projectNewsCoverage     = "recent_retained_snapshot"
	projectNewsOlder        = "not_supported"
)

// Pure process-local allocation only: authenticated reads do not happen during
// initialization. All default server instances share this admission ceiling.
var defaultProjectNewsAdmission = projectNewsAdmission{active: map[string]bool{}}

type projectNewsAdmission struct {
	mu     sync.Mutex
	active map[string]bool
}

func (a *projectNewsAdmission) acquire(canonicalProject string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.active) >= 4 || a.active[canonicalProject] {
		return false
	}
	if a.active == nil {
		a.active = map[string]bool{}
	}
	a.active[canonicalProject] = true
	return true
}

func (a *projectNewsAdmission) release(canonicalProject string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.active, canonicalProject)
}

// Private test seams have no HTTP/configuration bypass. Nil values always use
// the process-wide guard and the actual bounded activity reader.
type projectNewsRuntime struct {
	admission *projectNewsAdmission
	gather    func(context.Context, registry.ProjectConfig, int) ([]activity.Event, error)
}

func projectNewsFailure(w http.ResponseWriter, status int, project, code string) {
	message := "Project news is unavailable; no partial activity was returned."
	switch code {
	case "invalid_request":
		message = "Use one exact project name and an optional limit from 1 to 50; older paging is not supported."
	case "project_not_found":
		message = "The exact registered project was not found."
	case "busy":
		message = "A project-news read is already active or the server read limit is reached; try again later."
	case "request_cancelled":
		message = "The project-news request was cancelled; no partial activity was returned."
	}
	// Canonical names have no registry length ceiling. Reserve ample fixed
	// framing before worst-case JSON escaping; conservatively omit an oversized
	// identity, not an error code or a fragment of the response.
	if len(project) > (projectNewsResponseCap-1024)/6 {
		project = ""
	}
	envelope := contract.ProjectNewsUnavailable{Project: project, CheckedAt: time.Now().UTC(), ReasonCode: code, Error: message}
	encoded, err := json.Marshal(envelope)
	w.Header().Set("Cache-Control", "no-store")
	if err != nil || len(encoded)+1 > projectNewsResponseCap {
		// No prefix has been sent. This branch cannot expose a source error.
		http.Error(w, "Project news is unavailable.", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(append(encoded, '\n'))
}

func (s *webServer) handleProjectNews(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	query, queryErr := url.ParseQuery(r.URL.RawQuery)
	valid := queryErr == nil && len(query["name"]) == 1 && query.Get("name") != ""
	for name, values := range query {
		if (name != "name" && name != "limit") || len(values) != 1 {
			valid = false
		}
	}
	limit := projectNewsDefaultLimit
	if values, present := query["limit"]; present {
		var err error
		limit, err = strconv.Atoi(values[0])
		valid = valid && err == nil && limit >= 1 && limit <= projectNewsMaxLimit
	}
	if !valid {
		projectNewsFailure(w, http.StatusBadRequest, "", "invalid_request")
		return
	}
	configs, err := registry.Load()
	if err != nil {
		projectNewsFailure(w, http.StatusServiceUnavailable, "", "registry_unavailable")
		return
	}
	var selected *registry.ProjectConfig
	for i := range configs {
		if configs[i].Name == query.Get("name") {
			if selected != nil { // Refuse ambiguous canonical identities.
				projectNewsFailure(w, http.StatusServiceUnavailable, "", "registry_unavailable")
				return
			}
			selected = &configs[i]
		}
	}
	if selected == nil {
		projectNewsFailure(w, http.StatusNotFound, "", "project_not_found")
		return
	}
	if r.Context().Err() != nil {
		projectNewsFailure(w, http.StatusServiceUnavailable, selected.Name, "request_cancelled")
		return
	}
	admission := s.news.admission
	if admission == nil {
		admission = &defaultProjectNewsAdmission
	}
	// Resolve first: raw user strings, aliases and directory paths are not keys.
	// Distinct registered names retain their distinct project-store identities.
	if !admission.acquire(selected.Name) {
		projectNewsFailure(w, http.StatusServiceUnavailable, selected.Name, "busy")
		return
	}
	// Synchronous ownership is intentional. Cancellation must not release this
	// slot while a filesystem read is still running. It spans the handler write.
	defer admission.release(selected.Name)
	gather := s.news.gather
	if gather == nil {
		gather = activity.GatherProject
	}
	started := time.Now().UTC()
	events, err := gather(r.Context(), *selected, limit)
	if r.Context().Err() != nil {
		projectNewsFailure(w, http.StatusServiceUnavailable, selected.Name, "request_cancelled")
		return
	}
	if err != nil {
		projectNewsFailure(w, http.StatusServiceUnavailable, selected.Name, "source_unavailable")
		return
	}
	for _, event := range events {
		if event.Project != selected.Name || event.TS.IsZero() {
			projectNewsFailure(w, http.StatusServiceUnavailable, selected.Name, "source_unavailable")
			return
		}
	}
	response := projectNewsProjection(selected.Name, limit, events, started, time.Now().UTC())
	encoded, err := json.Marshal(response)
	if err != nil || len(encoded)+1 > projectNewsResponseCap {
		projectNewsFailure(w, http.StatusServiceUnavailable, selected.Name, "response_refused")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(append(encoded, '\n'))
}

func projectNewsProjection(project string, limit int, source []activity.Event, from, at time.Time) contract.ProjectNewsResponse {
	rows := make([]contract.ProjectNewsEvent, 0, len(source))
	for _, row := range source {
		rows = append(rows, contract.ProjectNewsEvent{ID: row.ID, Kind: row.Kind, Project: row.Project, TS: row.TS, Title: row.Title, OK: row.OK, URL: row.URL})
	}
	// Observation timestamps are excluded. The token expresses snapshot equality,
	// not source identity, history completeness, a cursor or authorization.
	identity, _ := json.Marshal(struct {
		Project, Coverage, Older string
		Limit, GitCommitLimit    int
		Events                   []contract.ProjectNewsEvent
	}{project, projectNewsCoverage, projectNewsOlder, limit, 10, rows})
	digest := sha256.Sum256(identity)
	return contract.ProjectNewsResponse{Project: project, SnapshotID: hex.EncodeToString(digest[:]), ObservedFrom: from, ObservedAt: at, RefreshMS: 15000, Coverage: projectNewsCoverage, Older: projectNewsOlder, Limit: limit, GitCommitLimit: 10, Count: len(rows), Events: rows}
}
