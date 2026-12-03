package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/secrets"
)

func TestWebReadFailureStatusAndCopy(t *testing.T) {
	// Keep this copy aligned with contract/vocab.json read_failure_words.
	words := map[string]string{
		"server":       "Commandem hit an error while answering.",
		"timeout":      "Commandem took too long to answer.",
		"unauthorized": "This device is not signed in. Pair it again.",
		"unknown":      "Something went wrong.",
	}
	for _, tc := range []struct {
		status int
		kind   string
	}{
		{http.StatusUnauthorized, "unauthorized"},
		{http.StatusRequestTimeout, "timeout"},
		{http.StatusGatewayTimeout, "timeout"},
		{http.StatusInternalServerError, "server"},
		{http.StatusNotImplemented, "server"},
		{http.StatusServiceUnavailable, "server"},
		{599, "server"},
		{http.StatusBadRequest, "unknown"},
		{http.StatusForbidden, "unknown"},
		{http.StatusNotFound, "unknown"},
		{http.StatusTooManyRequests, "unknown"},
	} {
		t.Run(fmt.Sprint(tc.status), func(t *testing.T) {
			want := words[tc.kind]
			w := httptest.NewRecorder()
			webReadFailure(w, tc.status, "contract fixture", nil)
			if w.Code != tc.status || w.Header().Get("Content-Type") != "application/json" {
				t.Fatal("failure responder changed status or content type")
			}
			var body map[string]string
			if json.Unmarshal(w.Body.Bytes(), &body) != nil || len(body) != 2 ||
				body["code"] != tc.kind || body["error"] != want {
				t.Fatal("failure response drifted from the shared error key, code or words")
			}
		})
	}
}

func auditWebReadFailureCause(name string) (cause error, credential string) {
	value := strings.Repeat("synthetic", 4)
	detail := "unavailable /synthetic-private-path "
	switch name {
	case "bearer":
		return errors.New(detail + "Authorization: Bearer " + value), value
	case "basic":
		encoded := base64.StdEncoding.EncodeToString([]byte("synthetic-user:" + value))
		return errors.New(detail + "Authorization: Basic " + encoded), encoded
	case "userinfo":
		return errors.New(detail + "https://synthetic-user:" + value + "@fixture.invalid"), value
	case "opaque":
		return errors.New(detail + "provider diagnostic " + value), value
	case "errno":
		return &os.PathError{Op: "open", Path: detail + value, Err: syscall.EACCES}, value
	}
	return nil, ""
}

type auditWebReadFailureCapture struct {
	Status int             `json:"status"`
	Body   json.RawMessage `json:"body"`
}

func TestWebReadFailureKeepsCredentialsOutOfBodyAndLocalDiagnostic(t *testing.T) {
	const fixture = "COMMANDEM_WEB_READ_FAILURE_DIAGNOSTIC_FIXTURE"
	const capture = "COMMANDEM_WEB_READ_FAILURE_DIAGNOSTIC_CAPTURE"
	if probe := os.Getenv(fixture); probe != "" {
		cause, _ := auditWebReadFailureCause(probe)
		if cause == nil || secrets.Enabled() {
			t.Fatal("fixture did not disable display-time redaction or pick a synthetic cause")
		}
		log.SetLevel(log.Warn)
		w := httptest.NewRecorder()
		webReadFailure(w, http.StatusInternalServerError, "diagnostic fixture", cause)
		raw, err := json.Marshal(auditWebReadFailureCapture{Status: w.Code, Body: w.Body.Bytes()})
		if err != nil || os.WriteFile(os.Getenv(capture), raw, 0o600) != nil {
			t.Fatal("write private capture")
		}
		return
	}
	binary, err := os.Executable()
	if err != nil {
		t.Fatal("resolve the isolated test binary")
	}
	for _, probe := range []string{"bearer", "basic", "userinfo", "opaque", "errno"} {
		t.Run(probe, func(t *testing.T) {
			_, credential := auditWebReadFailureCause(probe)
			path := filepath.Join(t.TempDir(), "response.json")
			cmd := exec.CommandContext(t.Context(), binary,
				"-test.run=^TestWebReadFailureKeepsCredentialsOutOfBodyAndLocalDiagnostic$")
			cmd.Env = append(os.Environ(), fixture+"="+probe, capture+"="+path, "COMMANDEM_NO_REDACT=1")
			var diagnostics bytes.Buffer
			cmd.Stderr = &diagnostics
			if err := cmd.Run(); err != nil {
				t.Fatal("run isolated diagnostic fixture")
			}
			if !strings.Contains(diagnostics.String(), "web diagnostic fixture") {
				t.Error("fixture did not observe a local diagnostic")
			}
			if strings.Contains(diagnostics.String(), credential) || strings.Contains(diagnostics.String(), "synthetic-private-path") {
				t.Error("local diagnostic contains private cause text")
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal("read private capture")
			}
			var observed auditWebReadFailureCapture
			if json.Unmarshal(raw, &observed) != nil || observed.Status != http.StatusInternalServerError {
				t.Fatal("unexpected capture shape or status")
			}
			if bytes.Contains(observed.Body, []byte(credential)) ||
				bytes.Contains(observed.Body, []byte("synthetic-private-path")) {
				t.Error("remote response contains synthetic internal data")
			}
			var body map[string]string
			if json.Unmarshal(observed.Body, &body) != nil || len(body) != 2 ||
				body["code"] != "server" || body["error"] != "Commandem hit an error while answering." {
				t.Error("remote failure shape or fixed wording changed")
			}
		})
	}
}
