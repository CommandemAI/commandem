package fleet

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAuditDispatchResultMustProveSuccess(t *testing.T) {
	for _, body := range []string{`{"ok":false,"error":"fixture command failed"}`, `{}`, `broken`, `{"ok":true}`} {
		t.Run(body, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/queue" {
					io.WriteString(w, `{"runs":[],"readiness":{"status":"ready"}}`)
					return
				}
				io.WriteString(w, body)
			}))
			defer server.Close()
			node := Node{BaseURL: server.URL, Token: "fixture"}
			for name, call := range map[string]func() error{"kill": func() error { return KillRemote(context.Background(), node, "r") }, "enqueue": func() error { return EnqueueRemote(context.Background(), node, "p", "task") }, "op-start": func() error { return DispatchOpStart(context.Background(), node, "op-fixture") }} {
				err := call()
				if body == `{"ok":true}` {
					if err != nil {
						t.Errorf("%s valid success refused: %v", name, err)
					}
				} else {
					if err == nil {
						t.Errorf("%s reported success without proof: %s", name, body)
					} else if strings.Contains(body, "fixture command failed") && !strings.Contains(err.Error(), "fixture command failed") {
						t.Errorf("%s lost node error: %v", name, err)
					}
				}
			}
		})
	}
}
