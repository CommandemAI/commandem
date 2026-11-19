package instructions

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/ghurl"
	"github.com/CommandemAI/commandem/internal/gitbin"
)

func gitOut(dir string, args ...string) (string, bool) {
	bin, err := gitbin.Path()
	if err != nil {
		bin = "git"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	var out bytes.Buffer
	cmd.Stdout = &out
	if cmd.Run() != nil {
		return "", false
	}
	return strings.TrimSpace(out.String()), true
}

var noreplyRE = regexp.MustCompile(`(?i)^(?:\d+\+)?([^@]+)@users\.noreply\.github\.com$`)

// ownerIdentity is the configured git email plus extras, and the GitHub login
// a noreply email implies.
func ownerIdentity(dir string, extra []string) (emails map[string]bool, logins map[string]bool) {
	emails, logins = map[string]bool{}, map[string]bool{}
	add := func(e string) {
		e = strings.ToLower(strings.TrimSpace(e))
		if e == "" {
			return
		}
		emails[e] = true
		if m := noreplyRE.FindStringSubmatch(e); m != nil {
			logins[strings.ToLower(m[1])] = true
		}
	}
	if e, ok := gitOut(dir, "config", "user.email"); ok {
		add(e)
	}
	for _, e := range extra {
		add(e)
	}
	return
}

// commitEvidence reads the last commit touching rel, if any is inside the window.
func commitEvidence(dir, rel string, from, to time.Time, emails map[string]bool) *CommitInfo {
	out, ok := gitOut(dir, "log", "-1", "--format=%H%x00%ae%x00%ce%x00%ct", "--", rel)
	if !ok || out == "" {
		return nil
	}
	parts := strings.Split(out, "\x00")
	if len(parts) != 4 {
		return nil
	}
	secs, err := strconv.ParseInt(parts[3], 10, 64)
	if err != nil {
		return nil
	}
	c := &CommitInfo{Hash: parts[0], Author: parts[1], Committer: parts[2], When: time.Unix(secs, 0)}
	c.InWindow = !c.When.Before(from.Truncate(time.Second)) && !c.When.After(to.Add(time.Second))
	st, _ := gitOut(dir, "status", "--porcelain", "--", rel)
	c.CleanTree = st == ""
	c.Owner = emails[strings.ToLower(c.Author)]
	return c
}

var lockfiles = []string{"package-lock.json", "pnpm-lock.yaml", "yarn.lock", "uv.lock", "poetry.lock", "Cargo.lock", "go.sum", "Gemfile.lock"}
var depDirs = []string{"node_modules", ".venv", "vendor"}

// depEvidence lists lockfiles and dependency directories modified in the window.
func depEvidence(dir string, from, to time.Time) []string {
	in := func(fi os.FileInfo) bool {
		return !fi.ModTime().Before(from) && !fi.ModTime().After(to.Add(time.Second))
	}
	var out []string
	for _, n := range lockfiles {
		if fi, err := os.Lstat(filepath.Join(dir, n)); err == nil && in(fi) {
			out = append(out, n+" updated")
		}
	}
	for _, n := range depDirs {
		if fi, err := os.Lstat(filepath.Join(dir, n)); err == nil && fi.IsDir() && in(fi) {
			out = append(out, n+"/ updated")
		}
	}
	return out
}

// freshThirdPartyClone applies spec rule 4: the .git directory was created
// within 24 h before Commandem first saw the project and its origin belongs to
// someone other than the owner. Without a known owner login it answers no,
// never guessing.
func freshThirdPartyClone(dir string, firstSeen time.Time, logins map[string]bool) (bool, string) {
	fi, err := os.Lstat(filepath.Join(dir, ".git"))
	if err != nil || len(logins) == 0 {
		return false, ""
	}
	born := birthTime(fi)
	if born.After(firstSeen.Add(time.Minute)) || firstSeen.Sub(born) > 24*time.Hour {
		return false, ""
	}
	remote, ok := gitOut(dir, "config", "--get", "remote.origin.url")
	if !ok {
		return false, ""
	}
	slug := ghurl.Slug(remote)
	if slug == "" {
		return false, ""
	}
	if logins[strings.ToLower(strings.SplitN(slug, "/", 2)[0])] {
		return false, ""
	}
	return true, "github.com/" + slug
}

func noteFresh(project, name, src string) string {
	return fmt.Sprintf("%s was cloned from %s. Its %s is from that repository, not from you.", project, src, name)
}
