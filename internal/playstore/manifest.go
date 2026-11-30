package playstore

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// ManifestSchema is the manifest.json schema version. Fields are only added.
const ManifestSchema = 1

// Entry is one screenshot in manifest.json.
type Entry struct {
	File   string `json:"file"`
	Set    string `json:"set"`
	Theme  string `json:"theme"`
	Screen string `json:"screen"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Ratio  string `json:"ratio"`
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
}

// SetReport is the per-set rule verdict stored beside the entries.
type SetReport struct {
	Set        string   `json:"set"`
	ImageType  string   `json:"image_type,omitempty"`
	Count      int      `json:"count"`
	OK         bool     `json:"ok"`
	Rule       string   `json:"rule"`
	Violations []string `json:"violations,omitempty"`
}

// Manifest describes one capture run.
type Manifest struct {
	Schema      int         `json:"schema"`
	GeneratedAt string      `json:"generated_at"`
	AppVersion  string      `json:"app_version"`
	GitCommit   string      `json:"git_commit"`
	RulesSource string      `json:"rules_source"`
	OK          bool        `json:"ok"`
	Entries     []Entry     `json:"entries"`
	Sets        []SetReport `json:"sets"`
}

// Meta is the build facts a capture records.
type Meta struct {
	AppVersion string
	GitCommit  string
	Now        time.Time
}

var fileRe = regexp.MustCompile(`^(\d+)-([a-z0-9]+)-(dark|light)\.png$`)

// BuildManifest measures every <root>/<set>/NN-<screen>-<theme>.png and
// checks each set against its rule. Unknown folders are ignored.
func BuildManifest(root string, meta Meta) (Manifest, error) {
	m := Manifest{Schema: ManifestSchema, AppVersion: meta.AppVersion, GitCommit: meta.GitCommit,
		RulesSource: RulesSource, OK: true, Entries: []Entry{}, Sets: []SetReport{}}
	now := meta.Now
	if now.IsZero() {
		now = time.Now()
	}
	m.GeneratedAt = now.UTC().Format(time.RFC3339)
	for _, set := range SetNames() {
		dir := filepath.Join(root, set)
		names, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		var files []string
		for _, n := range names {
			if !n.IsDir() && strings.HasSuffix(n.Name(), ".png") {
				files = append(files, n.Name())
			}
		}
		sort.Strings(files)
		var imgs []Image
		for _, f := range files {
			im, err := InspectPNG(filepath.Join(dir, f))
			if err != nil {
				return m, err
			}
			rel := set + "/" + f
			im.File = rel
			imgs = append(imgs, im)
			e := Entry{File: rel, Set: set, Width: im.Width, Height: im.Height,
				Ratio: RatioString(im.Width, im.Height), Bytes: im.Bytes, SHA256: im.SHA256}
			if sm := fileRe.FindStringSubmatch(f); sm != nil {
				e.Screen, e.Theme = sm[2], sm[3]
			}
			m.Entries = append(m.Entries, e)
		}
		rule, _ := RuleFor(set)
		viol := Check(set, imgs)
		m.Sets = append(m.Sets, SetReport{Set: set, ImageType: rule.ImageType, Count: len(imgs),
			OK: len(viol) == 0, Rule: rule.Summary, Violations: viol})
		if len(viol) > 0 {
			m.OK = false
		}
	}
	if len(m.Entries) == 0 {
		return m, fmt.Errorf("no screenshots under %s (expected <set>/NN-<screen>-<dark|light>.png for: %s)", root, strings.Join(SetNames(), ", "))
	}
	return m, nil
}

// LoadManifest reads a manifest.json.
func LoadManifest(path string) (Manifest, error) {
	var m Manifest
	b, err := os.ReadFile(path)
	if err != nil {
		return m, err
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return m, fmt.Errorf("%s: %w", path, err)
	}
	return m, nil
}

// NewestManifest finds the newest <root>/*/manifest.json (folder names are
// dated, so lexical order is chronological).
func NewestManifest(root string) (string, Manifest, error) {
	ents, err := os.ReadDir(root)
	if err != nil {
		return "", Manifest{}, err
	}
	var dirs []string
	for _, e := range ents {
		if e.IsDir() {
			if _, err := os.Stat(filepath.Join(root, e.Name(), "manifest.json")); err == nil {
				dirs = append(dirs, e.Name())
			}
		}
	}
	if len(dirs) == 0 {
		return "", Manifest{}, errors.New("no manifest.json under " + root)
	}
	sort.Strings(dirs)
	p := filepath.Join(root, dirs[len(dirs)-1], "manifest.json")
	m, err := LoadManifest(p)
	return p, m, err
}
