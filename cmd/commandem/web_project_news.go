package main

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

func projectNewsHTTPOutput(w http.ResponseWriter) projectNewsOutput {
	return func(status int, contentType string, body []byte) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", contentType)
		if contentType != "application/json" {
			w.Header().Set("X-Content-Type-Options", "nosniff")
		}
		w.WriteHeader(status)
		_, _ = w.Write(body)
	}
}

func projectNewsFailure(w http.ResponseWriter, status int, project, code string) {
	projectNewsFailureTo(projectNewsHTTPOutput(w), status, project, code)
}

func (s *webServer) handleProjectNews(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	query, queryErr := url.ParseQuery(r.URL.RawQuery)
	valid := queryErr == nil && len(query["name"]) == 1 && query.Get("name") != ""
	for name, values := range query {
		if (name != "name" && name != "limit" && name != "significance" && name != "kind") || len(values) != 1 {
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
	// significance/kind are optional, comma-separated, additive query params
	// mirroring the CLI's --significance/--kind flags (same shared
	// internal/activity filter helpers downstream); absent = unfiltered,
	// today's exact response. No exclude-tag equivalent: this endpoint
	// always names exactly one project, the case the cross-project feed's
	// own exclude-tag already exempts.
	filter := projectNewsFilter{}
	if v := query.Get("significance"); v != "" {
		filter.Significance = strings.Split(v, ",")
	}
	if v := query.Get("kind"); v != "" {
		filter.Kind = strings.Split(v, ",")
	}
	serveProjectNews(r.Context(), query.Get("name"), limit, filter, s.news, projectNewsHTTPOutput(w))
}
