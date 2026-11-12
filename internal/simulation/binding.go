// Package simulation restricts executable resolution for explicitly admitted
// private simulator runs. It grants no permissions and leaves normal runs alone.
package simulation

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type Artifact struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}
type Binding struct {
	SchemaVersion int                 `json:"schema_version"`
	App           Artifact            `json:"app"`
	Simulators    map[string]Artifact `json:"simulators"`
}

var providers = []string{"claude", "codex", "gemini"}

func digestOK(value string) bool {
	b, err := hex.DecodeString(value)
	return err == nil && len(b) == sha256.Size && strings.ToLower(value) == value
}
func private(info os.FileInfo, mode os.FileMode) bool {
	return info.Mode().Perm() == mode && info.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) == 0 && owned(info)
}
func physical(root string) bool {
	p, err := filepath.EvalSymlinks(root)
	return err == nil && p == root && filepath.IsAbs(root) && filepath.Clean(root) == root
}
func readFile(path string, maximum int64, mode os.FileMode) ([]byte, error) {
	before, err := os.Lstat(path)
	if err != nil || !before.Mode().IsRegular() || !private(before, mode) || !singleLink(before) || before.Size() <= 0 || before.Size() > maximum {
		return nil, errors.New("simulation file refused")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.New("simulation file unavailable")
	}
	defer f.Close()
	current, err := f.Stat()
	if err != nil || !os.SameFile(before, current) {
		return nil, errors.New("simulation file changed")
	}
	data, err := io.ReadAll(io.LimitReader(f, maximum+1))
	if err != nil || int64(len(data)) != before.Size() {
		return nil, errors.New("simulation file read refused")
	}
	return data, nil
}
func artifact(root string, a Artifact, prefix string, maximum int64) (string, error) {
	if !strings.HasPrefix(a.Path, prefix) || !digestOK(a.SHA256) || strings.Contains(a.Path, "\\") {
		return "", errors.New("simulation artifact binding refused")
	}
	for _, part := range strings.Split(a.Path, "/") {
		if part == "" || part == "." || part == ".." {
			return "", errors.New("simulation artifact path refused")
		}
	}
	path := filepath.Join(root, filepath.FromSlash(a.Path))
	if !physical(path) {
		return "", errors.New("simulation artifact physical path refused")
	}
	for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
		info, err := os.Lstat(dir)
		if err != nil || !info.IsDir() || !private(info, 0700) {
			return "", errors.New("simulation artifact directory refused")
		}
		if dir == root {
			break
		}
	}
	before, err := os.Lstat(path)
	if err != nil || !before.Mode().IsRegular() || !private(before, 0700) || !singleLink(before) || before.Size() <= 0 || before.Size() > maximum {
		return "", errors.New("simulation executable refused")
	}
	f, err := os.Open(path)
	if err != nil {
		return "", errors.New("simulation executable unavailable")
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !os.SameFile(st, before) {
		return "", errors.New("simulation executable identity changed")
	}
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, maximum+1))
	if err != nil || n != before.Size() || hex.EncodeToString(h.Sum(nil)) != a.SHA256 {
		return "", errors.New("simulation executable digest changed")
	}
	return path, nil
}

// Resolve returns enabled even on refusal, so callers MUST NOT search installed
// binaries. The binding is re-read at resolution, not cached from app startup.
func Resolve(provider string) (path string, enabled bool, err error) {
	mode, present := os.LookupEnv("COMMANDEM_SEEDED_DEMO_SIMULATION")
	pin, hasPin := os.LookupEnv("COMMANDEM_SEEDED_DEMO_SIMULATION_SHA256")
	if !present && !hasPin {
		return "", false, nil
	}
	enabled = true
	if mode != "1" || !digestOK(pin) {
		return "", true, errors.New("simulation opt-in binding refused")
	}
	root := os.Getenv("COMMANDEM_SEEDED_DEMO_ROOT")
	if !physical(root) {
		return "", true, errors.New("simulation root refused")
	}
	info, e := os.Lstat(root)
	if e != nil || !info.IsDir() || !private(info, 0700) {
		return "", true, errors.New("simulation private root refused")
	}
	data, e := readFile(filepath.Join(root, "SIMULATION.json"), 65536, 0600)
	if e != nil {
		return "", true, e
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != pin {
		return "", true, errors.New("simulation manifest digest changed")
	}
	var b Binding
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if d.Decode(&b) != nil || b.SchemaVersion != 1 || len(b.Simulators) != 3 {
		return "", true, errors.New("simulation manifest schema refused")
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return "", true, errors.New("simulation manifest trailing data refused")
	}
	if _, e = artifact(root, b.App, "application/", 512*1024*1024); e != nil {
		return "", true, e
	}
	selected := ""
	for _, name := range providers {
		a, ok := b.Simulators[name]
		if !ok || a.Path != "simulators/"+name {
			return "", true, errors.New("simulation roster refused")
		}
		p, e := artifact(root, a, "simulators/", 1024*1024)
		if e != nil {
			return "", true, e
		}
		if os.Getenv("COMMANDEM_"+strings.ToUpper(name)+"_BIN") != p {
			return "", true, errors.New("simulation override differs from binding")
		}
		if provider == name {
			selected = p
		}
	}
	if selected == "" {
		return "", true, errors.New("simulation provider refused")
	}
	return selected, true, nil
}
