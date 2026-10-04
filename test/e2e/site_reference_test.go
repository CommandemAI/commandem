package e2e

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/webshot"
)

// Uses the same production man JSON consumed by the app. No indexed command
// is executed, no account is contacted and no installed CLI is replaced.
func TestSiteReferenceCLIContract(t *testing.T) {
	c := newCLI(t)
	out, stderr, code := c.run("man", "--json")
	if code != 0 {
		t.Fatalf("man: %s", stderr)
	}
	data, err := os.ReadFile(filepath.Join("..", "..", "gallery", "reference-cli.json"))
	if err != nil {
		t.Fatal(err)
	}
	var current, reviewed any
	if err := json.Unmarshal([]byte(out), &current); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &reviewed); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(current, reviewed) {
		t.Fatal("visible CLI contract changed: review the reference summaries, targets and search index; do not silently regenerate")
	}
}

func TestSiteReferenceOfflineBrowser(t *testing.T) {
	if os.Getenv("COMMANDEM_SITE_DOCS_BROWSER") != "1" {
		t.Skip("opt-in browser gate")
	}
	chrome, ok := webshot.ChromePath()
	if !ok {
		t.Fatal("headless Chrome required for this explicit gate")
	}
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	for _, layout := range []string{"gallery", "dist"} {
		t.Run(layout, func(t *testing.T) {
			folder := t.TempDir()
			for _, name := range []string{"reference.html", "reference.js", "content.css", "content.js", "favicon.svg"} {
				data, err := os.ReadFile(filepath.Join(root, layout, name))
				if err != nil {
					t.Fatal(err)
				}
				if name == "reference.html" {
					text := strings.Replace(string(data), "</head>", offlineReferenceInstrumentation+"</head>", 1)
					text = strings.Replace(text, "</body>", siteLaunchAssertions+offlineReferenceVerdict+"</body>", 1)
					data = []byte(text)
				}
				if err := os.WriteFile(filepath.Join(folder, name), data, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			fixture := url.URL{Scheme: "file", Path: filepath.Join(folder, "reference.html")}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, chrome, "--headless=new", "--disable-gpu", "--disable-background-networking", "--no-first-run",
				"--user-data-dir="+t.TempDir(), "--host-resolver-rules=MAP * ~NOTFOUND", "--virtual-time-budget=2000", "--dump-dom", fixture.String())
			cmd.WaitDelay = 3 * time.Second
			// This host's headless Chrome can finish the DOM and keep running
			// (the production webshot helper documents the same behavior).
			// Read a complete verdict, then kill/reap only this fresh process.
			outPath := filepath.Join(folder, "rendered-dom.html")
			outFile, err := os.Create(outPath)
			if err != nil {
				t.Fatal(err)
			}
			defer outFile.Close()
			cmd.Stdout = outFile
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
			ticker := time.NewTicker(100 * time.Millisecond)
			defer ticker.Stop()
			complete := false
			for !complete {
				select {
				case <-ctx.Done():
					t.Fatal("offline browser did not produce a complete verdict before deadline")
				case <-ticker.C:
					out, err := os.ReadFile(outPath)
					if err != nil || !strings.Contains(string(out), "</html>") {
						continue
					}
					if !strings.Contains(string(out), `<body data-offline-contract="pass">`) {
						t.Fatal("offline file/search negative verdict")
					}
					complete = true
				}
			}
			_ = cmd.Process.Kill()
			evidence := os.Getenv("COMMANDEM_SITE_DOCS_EVIDENCE_DIR")
			if evidence == "" {
				evidence = t.TempDir()
			}
			if err := os.MkdirAll(evidence, 0o700); err != nil {
				t.Fatal(err)
			}
			shot := filepath.Join(evidence, "reference-offline-"+layout+".png")
			original := url.URL{Scheme: "file", Path: filepath.Join(root, layout, "reference.html")}
			if err := webshot.Capture(ctx, original.String(), shot, webshot.Options{Width: 1280, Height: 1100}); err != nil {
				t.Fatal(err)
			}
			assertSiteScreenshotSize(t, shot, 1280, 1100)
			t.Logf("offline reference screenshot: %s", shot)
		})
	}
}

const offlineReferenceInstrumentation = `<script>
window.referenceFixtureErrors = 0;
console.error = () => { window.referenceFixtureErrors++; };
window.addEventListener('error', () => { window.referenceFixtureErrors++; });
window.fetch = () => { window.referenceFixtureErrors++; throw Error('Unexpected network request'); };
window.XMLHttpRequest = function() { window.referenceFixtureErrors++; throw Error('Unexpected network request'); };
</script>`

const offlineReferenceVerdict = `<script>
window.addEventListener('load', () => setTimeout(() => {
document.body.dataset.offlineContract = window.referenceFixtureErrors ? 'fail' : 'pass';
}, 700));
</script>`
