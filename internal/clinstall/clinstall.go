// Package clinstall puts the packaged app's embedded CLI on the user's PATH
// as a symlink, like an editor's "Install 'code' command in PATH". It never
// needs root: the target is always a directory the user can already write.
//
// The decision logic is pure (ChooseTarget, Classify, Resolve); the file
// operations take explicit directories so tests never touch the real HOME.
package clinstall

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// LinkName is the command name placed on PATH.
const LinkName = "commandem"

// Target is where the link should go.
type Target struct {
	Dir       string `json:"dir"`
	OnPath    bool   `json:"on_path"`
	Created   bool   `json:"created,omitempty"` // dir did not exist and will be created
	ShellLine string `json:"shell_line,omitempty"`
}

// Candidates returns the preferred directories, in order.
func Candidates(home string) []string {
	return []string{"/opt/homebrew/bin", "/usr/local/bin", filepath.Join(home, ".local", "bin")}
}

// ChooseTarget picks the first candidate that is on pathDirs and writable,
// else ~/.local/bin (reported as off PATH with the line to add to ~/.zshrc).
// writable is injected so the rule is testable.
func ChooseTarget(pathDirs []string, home string, writable func(dir string) bool) Target {
	onPath := map[string]bool{}
	for _, d := range pathDirs {
		onPath[filepath.Clean(d)] = true
	}
	for _, c := range Candidates(home) {
		if onPath[c] && writable(c) {
			return Target{Dir: c, OnPath: true}
		}
	}
	local := filepath.Join(home, ".local", "bin")
	t := Target{Dir: local, OnPath: onPath[local]}
	if !t.OnPath {
		t.ShellLine = `export PATH="$HOME/.local/bin:$PATH"`
	}
	return t
}

// State of whatever occupies <dir>/commandem.
type Existing int

const (
	Absent  Existing = iota // nothing there
	OwnLink                 // symlink into a Commandem bundle (replaceable)
	Foreign                 // anything else: never touched
)

// IsBundleHelper reports whether p names Contents/Helpers/commandem inside an
// .app bundle.
func IsBundleHelper(p string) bool {
	p = filepath.Clean(p)
	if filepath.Base(p) != LinkName {
		return false
	}
	helpers := filepath.Dir(p)
	contents := filepath.Dir(helpers)
	app := filepath.Dir(contents)
	return filepath.Base(helpers) == "Helpers" && filepath.Base(contents) == "Contents" &&
		strings.HasSuffix(app, ".app")
}

// Classify inspects path without following it.
func Classify(path string) (Existing, string, error) {
	fi, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return Absent, "", nil
	}
	if err != nil {
		return Foreign, "", err
	}
	if fi.Mode()&os.ModeSymlink == 0 {
		return Foreign, "", nil
	}
	dest, err := os.Readlink(path)
	if err != nil {
		return Foreign, "", err
	}
	if !filepath.IsAbs(dest) {
		dest = filepath.Join(filepath.Dir(path), dest)
	}
	if IsBundleHelper(dest) {
		return OwnLink, dest, nil
	}
	return Foreign, dest, nil
}

// Install links <dir>/commandem to source. It replaces only a link into a
// Commandem bundle and refuses everything else.
func Install(dir, source string) (string, error) {
	if !filepath.IsAbs(source) || !IsBundleHelper(source) {
		return "", fmt.Errorf("%s is not inside a Commandem app bundle (Contents/Helpers/commandem); run this from the packaged app", source)
	}
	if _, err := os.Stat(source); err != nil {
		return "", fmt.Errorf("embedded CLI missing: %w", err)
	}
	link := filepath.Join(dir, LinkName)
	kind, dest, err := Classify(link)
	if err != nil {
		return "", err
	}
	switch kind {
	case Foreign:
		what := "a file"
		if dest != "" {
			what = "a link to " + dest
		}
		return "", fmt.Errorf("%s already exists and is %s that Commandem did not create; leaving it alone. Remove it yourself if you want the app's link there", link, what)
	case OwnLink:
		if err := os.Remove(link); err != nil {
			return "", err
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if err := os.Symlink(source, link); err != nil {
		return "", err
	}
	return link, nil
}

// Uninstall removes <dir>/commandem only if it links into a Commandem bundle.
func Uninstall(dir string) (removed bool, err error) {
	link := filepath.Join(dir, LinkName)
	kind, _, err := Classify(link)
	if err != nil {
		return false, err
	}
	switch kind {
	case Absent:
		return false, nil
	case Foreign:
		return false, fmt.Errorf("%s is not a link into a Commandem app; leaving it alone", link)
	}
	return true, os.Remove(link)
}

// Status values.
const (
	StateNotInstalled = "not_installed"
	StateInstalled    = "installed"
	StateShadowed     = "shadowed"
)

// Status is the user-visible state.
type Status struct {
	State  string `json:"state"`
	Path   string `json:"path,omitempty"`   // our link, when installed
	Shadow string `json:"shadow,omitempty"` // the other commandem that wins on PATH
	OnPath bool   `json:"on_path"`          // our link's directory is on PATH
	Detail string `json:"detail"`

	// Drift fields (additive; see Assess). Filled by `setup cli --status`.
	Drift          string `json:"drift,omitempty"`           // "" | not_bundled | older_build | missing
	Advice         string `json:"advice,omitempty"`          // one plain sentence when Drift is set
	Bundled        string `json:"bundled,omitempty"`         // the app's own commandem
	BundledVersion string `json:"bundled_version,omitempty"` // its build
	Active         string `json:"active,omitempty"`          // the commandem that wins on PATH, symlinks resolved
	ActiveVersion  string `json:"active_version,omitempty"`  // its build, when readable
}

// Resolve computes the state from PATH dirs and the directories where our link
// might live. Pure apart from Lstat/Stat of the named files.
func Resolve(pathDirs, linkDirs []string) Status {
	var own string
	for _, d := range linkDirs {
		if k, _, _ := Classify(filepath.Join(d, LinkName)); k == OwnLink {
			own = filepath.Join(d, LinkName)
			break
		}
	}
	first := ""
	for _, d := range pathDirs {
		p := filepath.Join(d, LinkName)
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			first = p
			break
		}
	}
	if own == "" {
		d := "The command-line tool is not installed."
		if first != "" {
			d = "No app link; a commandem at " + first + " is on PATH."
		}
		return Status{State: StateNotInstalled, Shadow: "", Detail: d}
	}
	ownDir := filepath.Dir(own)
	onPath := false
	for _, d := range pathDirs {
		if filepath.Clean(d) == ownDir {
			onPath = true
		}
	}
	if first != "" && filepath.Clean(first) != own {
		return Status{State: StateShadowed, Path: own, Shadow: first, OnPath: onPath,
			Detail: "Installed at " + own + ", but " + first + " comes first on PATH."}
	}
	d := "Installed at " + own + "."
	if !onPath {
		d += " " + ownDir + " is not on PATH; add: export PATH=\"$HOME/.local/bin:$PATH\""
	}
	return Status{State: StateInstalled, Path: own, OnPath: onPath, Detail: d}
}

// LoginPath reads PATH from a login shell, bounded by timeout. COMMANDEM_LOGIN_PATH
// overrides it (tests).
func LoginPath(ctx context.Context, timeout time.Duration) []string {
	if v, ok := os.LookupEnv("COMMANDEM_LOGIN_PATH"); ok {
		return splitPath(v)
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/zsh"
	}
	out, err := exec.CommandContext(ctx, shell, "-lic", "echo __CMDM_PATH__$PATH").Output()
	if err == nil {
		for _, line := range strings.Split(string(out), "\n") {
			if i := strings.Index(line, "__CMDM_PATH__"); i >= 0 {
				return splitPath(line[i+len("__CMDM_PATH__"):])
			}
		}
	}
	return splitPath(os.Getenv("PATH"))
}

func splitPath(s string) []string {
	var out []string
	for _, d := range strings.Split(strings.TrimSpace(s), ":") {
		if d != "" {
			out = append(out, filepath.Clean(d))
		}
	}
	return out
}

// Writable reports whether the user can create files in dir (or, if it does
// not exist, whether it is under a writable parent for ~/.local/bin).
func Writable(dir string) bool {
	fi, err := os.Stat(dir)
	if err != nil || !fi.IsDir() {
		return false
	}
	f, err := os.CreateTemp(dir, ".commandem-w-*")
	if err != nil {
		return false
	}
	name := f.Name()
	f.Close()
	os.Remove(name)
	return true
}
