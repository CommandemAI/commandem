// Package scaffold fetches a GitHub repo (or a subdirectory) as a project
// TEMPLATE -- degit-style: it downloads the tarball snapshot (NO git history)
// and extracts it, so `commandem new <name> --template owner/repo` starts a fresh
// project from an open-source starter. Public repos need no auth; a token
// authorizes private ones. Stdlib only (net/http + archive/tar + compress/gzip).
package scaffold

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// Spec identifies a GitHub template: owner/repo, an optional subdirectory, and
// an optional ref (branch/tag/sha; empty = default branch).
type Spec struct {
	Owner, Repo, Subdir, Ref string
}

func (s Spec) String() string {
	out := s.Owner + "/" + s.Repo
	if s.Subdir != "" {
		out += "/" + s.Subdir
	}
	if s.Ref != "" {
		out += "@" + s.Ref
	}
	return out
}

// ParseGitHubSpec parses "owner/repo", "owner/repo/sub/dir" (each with an
// optional "@ref"), or a github.com URL (including .../tree/<ref>/<subdir>). It
// returns ok=false when s is NOT a GitHub spec -- a bare word with no slash,
// like a builtin template name -- so `--template` can accept both.
func ParseGitHubSpec(s string) (Spec, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Spec{}, false
	}
	for _, p := range []string{"https://github.com/", "http://github.com/", "github.com/", "git@github.com:"} {
		if i := strings.Index(s, p); i >= 0 {
			s = s[i+len(p):]
			break
		}
	}
	s = strings.TrimSuffix(s, ".git")
	ref := ""
	if at := strings.LastIndexByte(s, '@'); at > 0 {
		ref, s = s[at+1:], s[:at]
	}
	parts := strings.Split(strings.Trim(s, "/"), "/")
	if len(parts) < 2 || parts[0] == "" || parts[1] == "" {
		return Spec{}, false
	}
	sp := Spec{Owner: parts[0], Repo: parts[1], Ref: ref}
	if len(parts) > 2 {
		rest := parts[2:]
		if rest[0] == "tree" && len(rest) >= 2 { // a github URL's /tree/<ref>/<subdir>
			sp.Ref = rest[1]
			if len(rest) > 2 {
				sp.Subdir = strings.Join(rest[2:], "/")
			}
		} else {
			sp.Subdir = strings.Join(rest, "/")
		}
	}
	return sp, true
}

// tarballURL builds the GitHub tarball endpoint (overridable in tests). An empty
// ref resolves to the default branch.
var tarballURL = func(sp Spec) string {
	return fmt.Sprintf("https://api.github.com/repos/%s/%s/tarball/%s", sp.Owner, sp.Repo, sp.Ref)
}

// Fetch downloads the template snapshot and extracts it into destDir (which must
// exist). With Subdir set, only that subtree is extracted, re-rooted to destDir.
// token (optional) authorizes a private repo. No .git is written (degit-style).
func Fetch(ctx context.Context, sp Spec, destDir, token string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, tarballURL(sp), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("github: template %s not found (status %d) -- check owner/repo[/subdir][@ref]", sp, resp.StatusCode)
	}
	return extractTarball(resp.Body, destDir, sp.Subdir)
}

// extractTarball writes the gzip'd tar into destDir, stripping GitHub's
// "<owner>-<repo>-<sha>/" top prefix, optionally filtering to subdir, and
// guarding against path traversal (a malicious template can't escape destDir).
func extractTarball(r io.Reader, destDir, subdir string) error {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	subdir = strings.Trim(subdir, "/")
	wrote := 0
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		// Strip the top-level "<owner>-<repo>-<sha>/" prefix.
		i := strings.IndexByte(hdr.Name, '/')
		if i < 0 {
			continue // the top dir itself
		}
		name := hdr.Name[i+1:]
		if subdir != "" { // keep only entries under subdir, re-rooted
			if name == subdir {
				continue
			}
			pfx := subdir + "/"
			if !strings.HasPrefix(name, pfx) {
				continue
			}
			name = strings.TrimPrefix(name, pfx)
		}
		if name == "" {
			continue
		}
		target := filepath.Join(destDir, filepath.FromSlash(name))
		if !within(destDir, target) {
			return fmt.Errorf("template contains an unsafe path: %q", hdr.Name)
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			mode := os.FileMode(hdr.Mode).Perm()
			if mode == 0 {
				mode = 0o644
			}
			f, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
			if err != nil {
				return err
			}
			// 64 MB per file cap -- a template file is never legitimately larger.
			if _, err := io.Copy(f, io.LimitReader(tr, 64<<20)); err != nil {
				f.Close()
				return err
			}
			f.Close()
			wrote++
		default:
			// Skip symlinks / devices / etc. -- avoids symlink-escape attacks and
			// they don't matter for a project template.
		}
	}
	if wrote == 0 {
		if subdir != "" {
			return fmt.Errorf("subdir %q not found in the template (or it has no files)", subdir)
		}
		return fmt.Errorf("template contained no files")
	}
	return nil
}

func within(base, target string) bool {
	rel, err := filepath.Rel(base, target)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// Starter is a curated GitHub template alias -- a friendly name for a verified
// open-source starter (official framework example subdirs). `--template
// <owner/repo>` accepts ANY repo; these are just conveniences surfaced in
// `commandem new --list`.
type Starter struct{ Alias, Spec, Desc string }

// Starters are verified to exist (official framework examples).
var Starters = []Starter{
	{"astro", "withastro/astro/examples/basics", "Astro static site (starter)"},
	{"astro-blog", "withastro/astro/examples/blog", "Astro blog"},
	{"astro-portfolio", "withastro/astro/examples/portfolio", "Astro portfolio site"},
	{"next", "vercel/next.js/examples/hello-world", "Next.js app (starter)"},
	{"next-blog", "vercel/next.js/examples/blog-starter", "Next.js blog with Markdown"},
}

// StarterSpec resolves a curated alias to its owner/repo/subdir spec.
func StarterSpec(alias string) (string, bool) {
	for _, s := range Starters {
		if s.Alias == alias {
			return s.Spec, true
		}
	}
	return "", false
}
