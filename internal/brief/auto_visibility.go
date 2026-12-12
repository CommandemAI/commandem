package brief

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/ghurl"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

const (
	remoteVisibilityTTL     = 24 * time.Hour
	remoteVisibilityUnknown = "unverified_remote_visibility"
	remoteVisibilityPublic  = "public_remote"
)

var visibilitySlug = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*/[A-Za-z0-9_.-]+$`)

// autoRemoteSkip checks every effective fetch and push destination. Local and
// non-GitHub remotes have no visibility proof through this verifier.
func autoRemoteSkip(git, root string) string {
	remotes, code, err := guidanceGitRead(git, root, "remote")
	if err != nil || code != 0 {
		return remoteVisibilityUnknown
	}
	if len(strings.TrimSpace(string(remotes))) == 0 {
		return ""
	}
	gh, err := exec.LookPath("gh")
	if err != nil {
		return remoteVisibilityUnknown
	}
	seen := make(map[string]bool)
	for _, remote := range strings.Split(strings.TrimSpace(string(remotes)), "\n") {
		for _, flags := range [][]string{{"--all"}, {"--push", "--all"}} {
			args := append([]string{"remote", "get-url"}, flags...)
			urls, code, err := guidanceGitRead(git, root, append(args, "--", remote)...)
			if err != nil || code != 0 || len(strings.TrimSpace(string(urls))) == 0 {
				return remoteVisibilityUnknown
			}
			for _, url := range strings.Split(strings.TrimSpace(string(urls)), "\n") {
				slug := strings.ToLower(ghurl.Slug(url))
				if !visibilitySlug.MatchString(slug) {
					return remoteVisibilityUnknown
				}
				if seen[slug] {
					continue
				}
				seen[slug] = true
				switch cachedRemoteVisibility(gh, slug) {
				case "PRIVATE":
				case "PUBLIC":
					return remoteVisibilityPublic
				default:
					return remoteVisibilityUnknown
				}
			}
		}
	}
	return ""
}

func cachedRemoteVisibility(gh, slug string) string {
	path := support.Path("brief-visibility", fmt.Sprintf("%x", sha256.Sum256([]byte(slug))))
	if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
		age := time.Since(info.ModTime())
		if age >= 0 && age < remoteVisibilityTTL {
			if data, err := os.ReadFile(path); err == nil {
				switch string(data) {
				case "PRIVATE", "PUBLIC", "UNKNOWN":
					return string(data)
				}
			}
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, gh, "repo", "view", slug, "--json", "visibility")
	cmd.Env = append(os.Environ(), "GH_HOST=github.com", "GH_PROMPT_DISABLED=1")
	var output guidanceGitBuffer
	cmd.Stdout = &output
	var result struct {
		Visibility string `json:"visibility"`
	}
	visibility := "UNKNOWN"
	if err := cmd.Run(); err == nil && !output.invalid && json.Unmarshal(output.Bytes(), &result) == nil {
		switch result.Visibility {
		case "PRIVATE", "PUBLIC":
			visibility = result.Visibility
		}
	}
	_ = store.WriteAtomic(path, []byte(visibility), 0600)
	return visibility
}
