package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/contract"
	"github.com/spf13/cobra"
)

func TestLoopbackPairingChecksActualPeer(t *testing.T) {
	for _, exchangeFromLAN := range []bool{true, false} {
		name := "token"
		if exchangeFromLAN {
			name = "code"
		}
		t.Run(name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			s := newTestWebServer(t)
			server := httptest.NewServer(s)
			defer server.Close()
			t.Cleanup(waitForLastSeenFlushes)
			cmd := &cobra.Command{}
			cmd.Flags().Bool("loopback-only", true, "")
			cmd.Flags().Bool("json", true, "")
			cmd.Flags().String("url", server.URL, "")
			cmd.Flags().String("scope", "dispatch", "")
			exit, out, _ := attributionCLICapture(t, func() int { return cmdPair(cmd, nil) })
			var pair struct{ Code string }
			if exit != 0 || json.Unmarshal([]byte(out), &pair) != nil || pair.Code == "" {
				t.Fatal("arming local pairing failed")
			}
			payload, _ := json.Marshal(map[string]string{"code": pair.Code})
			request := func(method, path, token, peer, body string) *httptest.ResponseRecorder {
				r := httptest.NewRequest(method, path, strings.NewReader(body))
				r.RemoteAddr = peer
				r.Header.Set("X-Forwarded-For", "127.0.0.1")
				r.Header.Set("Forwarded", "for=127.0.0.1")
				if token != "" {
					r.Header.Set("Authorization", "Bearer "+token)
				}
				w := httptest.NewRecorder()
				s.ServeHTTP(w, r)
				return w
			}
			if exchangeFromLAN {
				for range 3 {
					w := request("POST", "/api/pair", "", "192.0.2.1:6500", string(payload))
					if w.Code != http.StatusForbidden {
						t.Fatalf("LAN pair returned HTTP %d, want 403", w.Code)
					}
				}
			}
			w := request("POST", "/api/pair", "", "127.0.0.1:6500", string(payload))
			var paired contract.PairResponse
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &paired) != nil ||
				paired.Token == "" || paired.Scope != "dispatch" {
				t.Fatalf("loopback exchange failed with HTTP %d", w.Code)
			}
			for _, peer := range []string{"192.0.2.1:6500", "[2001:db8::1]:6500", "not-a-peer"} {
				w = request("GET", "/api/health", paired.Token, peer, "")
				if w.Code != http.StatusForbidden {
					t.Fatalf("non-loopback health returned HTTP %d, want 403", w.Code)
				}
			}
			for _, peer := range []string{"127.0.0.1:6500", "[::1]:6500"} {
				w = request("GET", "/api/health", paired.Token, peer, "")
				if w.Code != http.StatusOK {
					t.Fatalf("loopback health returned HTTP %d, want 200", w.Code)
				}
			}
			w = request("DELETE", "/api/pair/current", paired.Token, "127.0.0.1:6500", "")
			if w.Code != http.StatusOK {
				t.Fatalf("local token revoke returned HTTP %d, want 200", w.Code)
			}
		})
	}
}
