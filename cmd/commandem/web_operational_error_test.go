package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
)

func TestWebPlanningSyncReadFailureHidesPath(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("COMMANDEM_HOME", root)
	t.Setenv("COMMANDEM_SUPPORT_DIR", root)
	t.Setenv("COMMANDEM_NO_REDACT", "1")
	path := collabsync.DefaultOperationsStore().Path()
	if err := os.MkdirAll(path, 0o700); err != nil {
		t.Fatal("create a directory where the operation store expects a file")
	}
	w := webReq(t, newTestWebServer(t), http.MethodGet, "/api/planning-sync", "test-web-token", "")
	var body map[string]string
	if w.Code != http.StatusInternalServerError || json.Unmarshal(w.Body.Bytes(), &body) != nil ||
		len(body) != 2 || body["error"] != "Commandem hit an error while answering." ||
		body["code"] != "server" || strings.Contains(w.Body.String(), root) {
		t.Fatalf("unexpected planning-sync failure shape or unsafe detail (status %d)", w.Code)
	}
}

func TestWebConductOperationalErrorsKeepLegacyEnvelopes(t *testing.T) {
	root := t.TempDir()
	missing := filepath.Join(root, "missing-fixture")
	for _, tc := range []struct {
		name, route, request, expected string
	}{
		{"preview launch", "/api/conduct/plan", `{"goal":"fixture"}`, "Could not preview the plan."},
		{"execute launch", "/api/conduct/execute", `{"goal":"fixture","assigns":[{"project":"fixture","task":"sample"}]}`, "Could not start the approved plan."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newTestWebServer(t, func(c *webConfig) { c.BinPath = missing })
			w := webReq(t, s, http.MethodPost, tc.route, "test-web-token", tc.request)
			var body map[string]json.RawMessage
			var message string
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &body) != nil ||
				json.Unmarshal(body["error"], &message) != nil || message != tc.expected ||
				strings.Contains(w.Body.String(), root) {
				t.Fatalf("unexpected Conduct failure shape or unsafe detail (status %d)", w.Code)
			}
			if tc.route == "/api/conduct/plan" {
				if len(body) != 3 || string(body["plan"]) != "null" || string(body["dry_run"]) != "false" {
					t.Error("preview changed its legacy failure keys")
				}
			} else if len(body) != 2 || string(body["ok"]) != "false" {
				t.Error("execute changed its legacy failure keys")
			}
		})
	}
	if runtime.GOOS == "windows" {
		return
	}
	stub := filepath.Join(root, "fake-conductor")
	if err := os.WriteFile(stub, []byte("#!/bin/sh\nprintf '%s\\n' 'Authorization: Bearer synthetic-private-fixture-marker' >&2\nexit 1\n"), 0o700); err != nil {
		t.Fatal("write the fake conductor")
	}
	s := newTestWebServer(t, func(c *webConfig) { c.BinPath = stub })
	w := webReq(t, s, http.MethodPost, "/api/conduct/plan", "test-web-token", `{"goal":"fixture"}`)
	var body webConductPlanResponse
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &body) != nil || body.Error != "Could not preview the plan." {
		t.Fatalf("preview must withhold fake conductor stderr (status %d)", w.Code)
	}
}
