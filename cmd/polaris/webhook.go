package main

// `polaris webhook` receives GitHub webhook POSTs and invalidates the
// snapshot cache for the matching project so the next status poll sees
// fresh data. This closes the feedback loop between a push/PR/check
// event on GitHub and the polaris status surface.
//
// Security:
//   - HMAC-SHA256 signature verification (X-Hub-Signature-256) against
//     a shared secret read from --secret-file. Missing or invalid
//     signatures get 401 with no detail.
//   - Loopback bind by default (127.0.0.1:7376). Expose via reverse
//     proxy or Tailscale for remote GitHub delivery.
//   - Graceful shutdown on SIGINT/SIGTERM.

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/example-org/private-repo/internal/cache"
	"github.com/example-org/private-repo/internal/log"
	"github.com/example-org/private-repo/internal/registry"
)

const webhookDefaultListen = "127.0.0.1:7376"

func cmdWebhook(args []string) int {
	flagSet := flag.NewFlagSet("webhook", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(),
			"Usage: polaris webhook --secret-file <path> [--listen 127.0.0.1:7376]")
		fmt.Fprintln(flagSet.Output(),
			"  Receives GitHub webhook POSTs, verifies the HMAC-SHA256 signature,")
		fmt.Fprintln(flagSet.Output(),
			"  and invalidates the snapshot cache for the matching project.")
		flagSet.PrintDefaults()
	}
	listen := flagSet.String("listen", webhookDefaultListen,
		"host:port to bind.")
	secretFile := flagSet.String("secret-file", "",
		"Path to a file whose contents are the GitHub webhook shared secret.")
	if err := flagSet.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	if *secretFile == "" {
		fmt.Fprintln(os.Stderr,
			"polaris: --secret-file is required (path to a file containing the GitHub webhook secret).")
		return 2
	}
	secret, err := readControlToken(*secretFile)
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 2
	}

	remoteMap := buildRemoteMap()
	if len(remoteMap) == 0 {
		fmt.Fprintln(os.Stderr,
			"polaris: warning: no registered projects have a resolvable git remote.")
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/webhook", webhookHandler(secret, remoteMap))

	httpSrv := &http.Server{
		Addr:              *listen,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		// Bound idle/read/write so a stalled peer can't pin a handler or
		// hold an fd on a long-lived server.
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 90 * time.Second,
		IdleTimeout:  120 * time.Second,
	}

	ctx, cancel := signal.NotifyContext(context.Background(),
		os.Interrupt, syscall.SIGTERM)
	defer cancel()

	go func() {
		<-ctx.Done()
		shutdownCtx, c2 := context.WithTimeout(context.Background(), 3*time.Second)
		defer c2()
		_ = httpSrv.Shutdown(shutdownCtx)
	}()

	fmt.Fprintf(os.Stderr,
		"polaris: webhook receiver listening on %s (%d project remote(s) mapped)\n",
		*listen, len(remoteMap))
	if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintf(os.Stderr, "polaris: server error: %v\n", err)
		return 1
	}
	return 0
}

// buildRemoteMap loads the registry and runs `git remote get-url origin`
// for each project to build a mapping from GitHub (owner request) substrings
// to project names. Projects whose working_dir is missing or whose
// remote can't be resolved are silently skipped.
func buildRemoteMap() map[string]string {
	configs, err := registry.Load()
	if err != nil {
		log.Warnf("webhook: load registry: %v", err)
		return nil
	}
	m := make(map[string]string, len(configs))
	for _, c := range configs {
		url := gitRemoteOrigin(c.WorkingDir)
		if url == "" {
			continue
		}
		// Extract (owner request) from common URL shapes:
		//   git@github.com:Owner/Repo.git
		//   https://github.com/Owner/Repo.git
		//   https://github.com/Owner/Repo
		slug := extractRepoSlug(url)
		if slug != "" {
			m[slug] = c.Name
		}
	}
	return m
}

// gitRemoteOrigin runs `git remote get-url origin` in dir and returns
// the trimmed output, or "" on any error.
func gitRemoteOrigin(dir string) string {
	cmd := exec.Command("git", "remote", "get-url", "origin")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// extractRepoSlug extracts (owner request) from a git remote URL.
// Handles SSH (git@github.com:O/R.git) and HTTPS (https://github.com/O/R).
func extractRepoSlug(url string) string {
	// HTTPS: https://github.com/Owner/Repo.git
	for _, prefix := range []string{"https://github.com/", "http://github.com/"} {
		if strings.HasPrefix(url, prefix) {
			slug := url[len(prefix):]
			slug = strings.TrimSuffix(slug, ".git")
			slug = strings.TrimSuffix(slug, "/")
			return slug
		}
	}
	// SSH: git@github.com:Owner/Repo.git
	if i := strings.Index(url, ":"); i >= 0 && !strings.Contains(url[:i], "/") {
		slug := url[i+1:]
		slug = strings.TrimSuffix(slug, ".git")
		return slug
	}
	return ""
}

// webhookHandler returns an http.HandlerFunc that verifies the GitHub
// HMAC-SHA256 signature, parses the event, and invalidates the cache
// for the matching project.
func webhookHandler(secret string, remoteMap map[string]string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20)) // 1 MiB cap
		if err != nil {
			http.Error(w, "bad request body", http.StatusBadRequest)
			return
		}

		// Verify HMAC-SHA256 signature.
		sigHeader := r.Header.Get("X-Hub-Signature-256")
		if !verifyHMAC(secret, body, sigHeader) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"invalid signature"}` + "\n"))
			return
		}

		// Parse just enough of the payload to get the repo full_name.
		eventType := r.Header.Get("X-GitHub-Event")
		repoName := extractRepoFullName(body)

		// Match against registered projects.
		projectName := ""
		if repoName != "" {
			projectName = remoteMap[repoName]
		}

		w.Header().Set("Content-Type", "application/json")
		if projectName == "" {
			// Valid signature but no matching project.
			_, _ = w.Write([]byte(`{"ok":true,"project":null}` + "\n"))
			if repoName != "" {
				log.Debugf("webhook: %s event for %s (no matching project)", eventType, repoName)
			}
			return
		}

		// Supported events that trigger cache invalidation.
		switch eventType {
		case "push", "pull_request", "check_suite", "check_run", "status":
			cache.Invalidate()
			log.Infof("webhook: %s event for %s", eventType, projectName)
		default:
			log.Debugf("webhook: ignoring %s event for %s", eventType, projectName)
		}

		resp, _ := json.Marshal(map[string]any{
			"ok":      true,
			"project": projectName,
			"event":   eventType,
		})
		_, _ = w.Write(append(resp, '\n'))
	}
}

// verifyHMAC checks that sigHeader is "sha256=<hex>" matching the
// HMAC-SHA256 of body with the given secret. Returns false if the
// header is missing or malformed.
func verifyHMAC(secret string, body []byte, sigHeader string) bool {
	const prefix = "sha256="
	if !strings.HasPrefix(sigHeader, prefix) {
		return false
	}
	sigHex := sigHeader[len(prefix):]
	sig, err := hex.DecodeString(sigHex)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	expected := mac.Sum(nil)
	return hmac.Equal(sig, expected)
}

// extractRepoFullName pulls repository.full_name from a GitHub webhook
// payload without fully unmarshalling the entire event.
func extractRepoFullName(body []byte) string {
	var payload struct {
		Repository struct {
			FullName string `json:"full_name"`
		} `json:"repository"`
	}
	if json.Unmarshal(body, &payload) != nil {
		return ""
	}
	return payload.Repository.FullName
}
