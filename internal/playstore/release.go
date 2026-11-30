package playstore

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/CommandemAI/commandem/internal/playstore/aab"
)

// ReleaseTracks are the only tracks this tool will touch. production and
// beta (open testing) reach the public and stay a human click in Play Console.
var ReleaseTracks = []string{"internal", "alpha"}

// MaxNotesRunes is Play's per-language release-notes limit.
const MaxNotesRunes = 500

// AppConfig is the part of store/play/app.toml the release verb needs.
type AppConfig struct {
	Package         string
	UploadKeySHA256 string
}

// LoadAppConfig reads package and upload_key_sha256 from <dir>/app.toml.
func LoadAppConfig(dir string) (AppConfig, error) {
	var af struct {
		Package         string `toml:"package"`
		UploadKeySHA256 string `toml:"upload_key_sha256"`
	}
	p := dir + "/app.toml"
	if _, err := toml.DecodeFile(p, &af); err != nil {
		return AppConfig{}, fmt.Errorf("listing source %s: %w", p, err)
	}
	return AppConfig{Package: af.Package, UploadKeySHA256: af.UploadKeySHA256}, nil
}

// CheckTrack refuses every track but the allowed two.
func CheckTrack(track string) error {
	for _, t := range ReleaseTracks {
		if t == track {
			return nil
		}
	}
	return fmt.Errorf("track %q is refused: this verb only releases to %s. production and open testing (beta) reach the public, so promote those yourself in Play Console", track, strings.Join(ReleaseTracks, " or "))
}

// ReleaseRequest is one release attempt.
type ReleaseRequest struct {
	BundlePath string
	Track      string
	Notes      string // en-US release notes; empty means none
	// ExpectedKeySHA256 is the upload key fingerprint from app.toml.
	ExpectedKeySHA256 string
	Execute           bool
	// Confirm is asked once, after every check passed and before the first
	// mutating call. Nil means yes.
	Confirm func(ReleasePlan) bool
}

// ReleasePlan is what a release would do, or did.
type ReleasePlan struct {
	Package         string   `json:"package"`
	Track           string   `json:"track"`
	Bundle          aab.Info `json:"bundle"`
	ExpectedKey     string   `json:"expected_upload_key_sha256"`
	KeyMatches      bool     `json:"signing_key_matches"`
	Tracks          []Track  `json:"tracks"`
	MaxVersionCode  int64    `json:"max_version_code_on_play"`
	WillDo          []string `json:"would"`
	Notes           string   `json:"-"`
	EditID          string   `json:"edit_id,omitempty"`
	Committed       bool     `json:"committed"`
	UploadedVersion int64    `json:"uploaded_version_code,omitempty"`
}

// PlanRelease runs every check, and with Execute makes the release. Order:
// local checks first (track, bundle, fingerprint), then one throwaway edit to
// read the tracks. A dry run deletes that edit; so does any failure.
func PlanRelease(c *Client, req ReleaseRequest) (ReleasePlan, error) {
	plan := ReleasePlan{Package: c.Package, Track: req.Track, ExpectedKey: req.ExpectedKeySHA256, Notes: req.Notes}
	if err := CheckTrack(req.Track); err != nil {
		return plan, err
	}
	if n := len([]rune(req.Notes)); n > MaxNotesRunes {
		return plan, fmt.Errorf("release notes are %d characters, Play allows at most %d", n, MaxNotesRunes)
	}
	info, err := aab.ReadFile(req.BundlePath)
	if err != nil {
		return plan, fmt.Errorf("%s: %w", req.BundlePath, err)
	}
	plan.Bundle = info
	if info.Package != "" && info.Package != c.Package {
		return plan, fmt.Errorf("bundle is for package %s but the release targets %s", info.Package, c.Package)
	}
	if aab.NormalizeFingerprint(req.ExpectedKeySHA256) == "" {
		return plan, errors.New("no expected upload key: set upload_key_sha256 in store/play/app.toml so a wrongly signed bundle is caught before it leaves this machine")
	}
	if aab.NormalizeFingerprint(info.SigningSHA256) != aab.NormalizeFingerprint(req.ExpectedKeySHA256) {
		return plan, fmt.Errorf("signing key mismatch: the bundle is signed with SHA-256 %s but app.toml expects %s; Play would reject it or, worse, the wrong key was used", info.SigningSHA256, req.ExpectedKeySHA256)
	}
	plan.KeyMatches = true

	edit, err := c.InsertEdit()
	if err != nil {
		return plan, fmt.Errorf("edits.insert: %w", err)
	}
	plan.EditID = edit
	defer func() {
		if !plan.Committed {
			_ = c.DeleteEdit(edit)
		}
	}()
	tracks, err := c.ListTracks(edit)
	if err != nil {
		return plan, fmt.Errorf("edits.tracks.list: %w", err)
	}
	sort.Slice(tracks, func(i, j int) bool { return tracks[i].Track < tracks[j].Track })
	plan.Tracks = tracks
	for _, t := range tracks {
		for _, n := range t.Codes() {
			if n > plan.MaxVersionCode {
				plan.MaxVersionCode = n
			}
		}
	}
	if info.VersionCode <= plan.MaxVersionCode {
		return plan, fmt.Errorf("versionCode %d is not higher than %d already on Play; Play rejects a reused or lower code, so bump versionCode and rebuild", info.VersionCode, plan.MaxVersionCode)
	}
	plan.WillDo = []string{
		fmt.Sprintf("upload %s (versionCode %d, versionName %s)", baseName(req.BundlePath), info.VersionCode, info.VersionName),
		fmt.Sprintf("set the %s track to one completed release of [%d]; no other track changes", req.Track, info.VersionCode),
		"commit the edit",
	}
	if !req.Execute {
		return plan, nil
	}
	if req.Confirm != nil && !req.Confirm(plan) {
		return plan, errors.New("declined; nothing changed on Play")
	}
	up, err := c.UploadBundle(edit, req.BundlePath)
	if err != nil {
		return plan, fmt.Errorf("bundles.upload: %w", err)
	}
	plan.UploadedVersion = up.VersionCode
	if up.VersionCode != info.VersionCode {
		return plan, fmt.Errorf("Play reports versionCode %d for the upload but the bundle declares %d; edit discarded", up.VersionCode, info.VersionCode)
	}
	rel := TrackRelease{VersionCodes: []string{strconv.FormatInt(info.VersionCode, 10)}, Status: "completed"}
	if req.Notes != "" {
		rel.ReleaseNotes = []LocalizedText{{Language: "en-US", Text: req.Notes}}
	}
	if err := c.UpdateTrack(edit, Track{Track: req.Track, Releases: []TrackRelease{rel}}); err != nil {
		return plan, fmt.Errorf("tracks.update: %w", err)
	}
	if err := c.Commit(edit); err != nil {
		return plan, fmt.Errorf("edits.commit: %w", err)
	}
	plan.Committed = true
	return plan, nil
}

func baseName(p string) string {
	if i := strings.LastIndexAny(p, `/\`); i >= 0 {
		return p[i+1:]
	}
	return p
}

// ReadNotes reads release notes from a file.
func ReadNotes(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(b)), nil
}
