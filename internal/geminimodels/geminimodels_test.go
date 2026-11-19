package geminimodels

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func fakePeer(t *testing.T, body string) *exec.Cmd {
	t.Helper()
	dir := t.TempDir()
	script := filepath.Join(dir, "peer.py")
	if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	return exec.Command("python3", "-I", script)
}

const peerHead = `import sys, json
def send(o): sys.stdout.write(json.dumps(o) + "\n"); sys.stdout.flush()
def recv(): return json.loads(sys.stdin.readline())
init = recv()
send({"jsonrpc":"2.0","method":"session/update","params":{"noise":1}})
send({"jsonrpc":"2.0","id":init["id"],"result":{"protocolVersion":1}})
new = recv()
assert new["method"] == "session/new"
`

func TestDiscoverReadsTheModelsTheCLIReports(t *testing.T) {
	cmd := fakePeer(t, peerHead+`send({"jsonrpc":"2.0","id":new["id"],"result":{"sessionId":"s1","models":{"currentModelId":"auto-gemini-3","availableModels":[{"modelId":"auto-gemini-3","name":"Auto (Gemini 3)","description":"x"},{"modelId":"gemini-2.5-pro","name":"gemini-2.5-pro"}]}}})
`)
	got := Discover(context.Background(), cmd, t.TempDir())
	if got.CatalogStatus != "available" || got.Current != "auto-gemini-3" {
		t.Fatalf("status %q current %q (%s)", got.CatalogStatus, got.Current, got.CatalogText)
	}
	if want := []string{"auto-gemini-3", "gemini-2.5-pro"}; !reflect.DeepEqual(got.Models, want) {
		t.Fatalf("models %v", got.Models)
	}
	if got.ModelLabels["auto-gemini-3"] != "Auto (Gemini 3)" {
		t.Fatalf("labels %v", got.ModelLabels)
	}
}

func TestDiscoverIsHonestWhenTheCLIReportsNothingUsable(t *testing.T) {
	cases := map[string]struct{ body, status string }{
		"no models key": {`send({"jsonrpc":"2.0","id":new["id"],"result":{"sessionId":"s1"}})`, "unavailable"},
		"empty list":    {`send({"jsonrpc":"2.0","id":new["id"],"result":{"models":{"availableModels":[]}}})`, "empty"},
		"bad id":        {`send({"jsonrpc":"2.0","id":new["id"],"result":{"models":{"availableModels":[{"modelId":"a b; rm","name":"x"}]}}})`, "unavailable"},
		"duplicate id":  {`send({"jsonrpc":"2.0","id":new["id"],"result":{"models":{"availableModels":[{"modelId":"a","name":"x"},{"modelId":"a","name":"y"}]}}})`, "unavailable"},
		"auth rejected": {`send({"jsonrpc":"2.0","id":new["id"],"error":{"code":-32000,"message":"Authentication required"}})`, "unavailable"},
		"process exits": {`sys.exit(3)`, "unavailable"},
	}
	for name, c := range cases {
		got := Discover(context.Background(), fakePeer(t, peerHead+c.body+"\n"), t.TempDir())
		if got.CatalogStatus != c.status || len(got.Models) != 0 {
			t.Errorf("%s: status %q models %v (%s)", name, got.CatalogStatus, got.Models, got.CatalogText)
		}
		if got.CatalogText == "" {
			t.Errorf("%s: unknown must say why", name)
		}
	}
}

func TestDiscoverTimesOutInsteadOfHanging(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 600*time.Millisecond)
	defer cancel()
	start := time.Now()
	got := Discover(ctx, fakePeer(t, "import time\ntime.sleep(30)\n"), t.TempDir())
	if got.CatalogStatus != "unavailable" || time.Since(start) > 10*time.Second {
		t.Fatalf("status %q after %s", got.CatalogStatus, time.Since(start))
	}
}
