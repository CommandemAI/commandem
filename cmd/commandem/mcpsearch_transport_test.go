package main

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type mcpDiagnosticTransport func(*http.Request) (*http.Response, error)

func (f mcpDiagnosticTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

type mcpDiagnosticReadFailure struct{}

func (mcpDiagnosticReadFailure) Read([]byte) (int, error) {
	return 0, errors.New("mcp-body-fixture-private")
}

func TestMCPRegistryDiagnosticFailuresKeepRequestAndTransportPrivate(t *testing.T) {
	const (
		base  = "https://registry.fixture.invalid"
		query = "mcp-query-fixture-private"
		setup = "mcp-setup-fixture-private"
	)
	client := &http.Client{Transport: mcpDiagnosticTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("invalid URL reached the transport")
		return nil, nil
	})}
	_, err := mcpRegistrySearchWithClient(t.Context(), client, base+"/%zz/"+setup, query, 5)
	assertMCPRegistryDiagnostic(t, err, "invalid MCP registry URL", setup, query)

	client.Transport = mcpDiagnosticTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Query().Get("search") != query {
			t.Fatal("fixture request did not carry the synthetic query")
		}
		// http.Client attaches req.URL to this cause in its *url.Error.
		return nil, errors.New("mcp-transport-fixture-private")
	})
	_, err = mcpRegistrySearchWithClient(t.Context(), client, base, query, 5)
	assertMCPRegistryDiagnostic(t, err, "could not contact the MCP registry", query, "mcp-transport-fixture-private")

	client.Transport = mcpDiagnosticTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(mcpDiagnosticReadFailure{})}, nil
	})
	_, err = mcpRegistrySearchWithClient(t.Context(), client, base, query, 5)
	assertMCPRegistryDiagnostic(t, err, "could not read the MCP registry response", "mcp-body-fixture-private", query)
}

func TestMCPRegistryMalformedSuccessKeepsResponseDataPrivate(t *testing.T) {
	const marker = "78365291047283659104728365910472836591"
	client := &http.Client{Transport: mcpDiagnosticTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"servers":[],"metadata":{"count":` + marker + `}}`)),
		}, nil
	})}
	result, err := mcpRegistrySearchWithClient(t.Context(), client, "https://registry.fixture.invalid", "fixture", 5)
	if result != nil {
		t.Error("an incompatible registry response must not be presented as an empty result")
	}
	assertMCPRegistryDiagnostic(t, err, "Check the registry URL or try again later", marker)
}

func assertMCPRegistryDiagnostic(t *testing.T, err error, hint string, markers ...string) {
	t.Helper()
	if err == nil {
		t.Fatal("expected registry failure")
	}
	message := err.Error()
	if !strings.Contains(message, hint) {
		t.Error("registry diagnostic omitted the next step")
	}
	for _, marker := range markers {
		if strings.Contains(message, marker) {
			t.Error("registry diagnostic included a private fixture value")
		}
	}
}
