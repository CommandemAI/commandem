package main

import (
	"net/http"
	"net/url"
	"strconv"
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
	serveProjectNews(r.Context(), query.Get("name"), limit, s.news, projectNewsHTTPOutput(w))
}
