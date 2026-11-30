package playstore

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"
)

// Play Console listing limits (Main store listing page): title 30, short
// description 80, full description 4000 characters; icon 512x512 PNG up to
// 1 MB; feature graphic 1024x500 PNG or JPEG up to 15 MB.
const (
	maxTitle  = 30
	maxShort  = 80
	maxFull   = 4000
	iconSide  = 512
	maxIcon   = 1 << 20
	featureW  = 1024
	featureH  = 500
	maxFeatur = 15 << 20
)

// Contact is the app's public contact block (edits.details).
type Contact struct {
	Website string `toml:"website"`
	Email   string `toml:"email"`
	Phone   string `toml:"phone"`
}

// Listing is one language's store text (edits.listings).
type Listing struct {
	Title            string `toml:"title"`
	ShortDescription string `toml:"short_description"`
	FullDescription  string `toml:"full_description"`
	Video            string `toml:"video"`
}

// Source is the checked-in listing: app.toml plus listing.<lang>.toml files
// and the two fixed graphics.
type Source struct {
	Dir             string
	Package         string
	DefaultLanguage string
	Contact         Contact
	Listings        map[string]Listing
	IconPath        string
	FeaturePath     string
}

type appFile struct {
	Package         string  `toml:"package"`
	DefaultLanguage string  `toml:"default_language"`
	Contact         Contact `toml:"contact"`
	Graphics        struct {
		Icon           string `toml:"icon"`
		FeatureGraphic string `toml:"feature_graphic"`
	} `toml:"graphics"`
}

// LoadSource reads and validates a listing source directory.
func LoadSource(dir string) (Source, error) {
	var af appFile
	if _, err := toml.DecodeFile(filepath.Join(dir, "app.toml"), &af); err != nil {
		return Source{}, fmt.Errorf("listing source %s: %w", dir, err)
	}
	s := Source{Dir: dir, Package: af.Package, DefaultLanguage: af.DefaultLanguage, Contact: af.Contact, Listings: map[string]Listing{}}
	if s.Package == "" || s.DefaultLanguage == "" {
		return s, fmt.Errorf("%s/app.toml needs package and default_language", dir)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "listing.*.toml"))
	for _, f := range files {
		lang := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(f), "listing."), ".toml")
		var l Listing
		if _, err := toml.DecodeFile(f, &l); err != nil {
			return s, fmt.Errorf("%s: %w", f, err)
		}
		for _, c := range []struct {
			name, v string
			max     int
		}{{"title", l.Title, maxTitle}, {"short_description", l.ShortDescription, maxShort}, {"full_description", l.FullDescription, maxFull}} {
			if strings.TrimSpace(c.v) == "" {
				return s, fmt.Errorf("%s: %s is required", filepath.Base(f), c.name)
			}
			if n := len([]rune(c.v)); n > c.max {
				return s, fmt.Errorf("%s: %s is %d characters, Play allows at most %d", filepath.Base(f), c.name, n, c.max)
			}
		}
		s.Listings[lang] = l
	}
	if _, ok := s.Listings[s.DefaultLanguage]; !ok {
		return s, fmt.Errorf("no listing.%s.toml for the default language", s.DefaultLanguage)
	}
	if af.Graphics.Icon != "" {
		s.IconPath = filepath.Join(dir, af.Graphics.Icon)
		im, err := InspectPNG(s.IconPath)
		if err != nil {
			return s, err
		}
		if im.Width != iconSide || im.Height != iconSide {
			return s, fmt.Errorf("icon is %dx%d, Play needs %dx%d", im.Width, im.Height, iconSide, iconSide)
		}
		if im.Bytes > maxIcon {
			return s, fmt.Errorf("icon is %d bytes, Play allows 1 MB", im.Bytes)
		}
	}
	if af.Graphics.FeatureGraphic != "" {
		s.FeaturePath = filepath.Join(dir, af.Graphics.FeatureGraphic)
		im, err := InspectPNG(s.FeaturePath)
		if err != nil {
			return s, err
		}
		if im.Width != featureW || im.Height != featureH {
			return s, fmt.Errorf("feature graphic is %dx%d, Play needs %dx%d", im.Width, im.Height, featureW, featureH)
		}
		if im.HasAlpha {
			return s, fmt.Errorf("feature graphic has an alpha channel; Play needs 24-bit")
		}
		if im.Bytes > maxFeatur {
			return s, fmt.Errorf("feature graphic is %d bytes, Play allows 15 MB", im.Bytes)
		}
	}
	return s, nil
}

// LocalImage is a file to upload and its hash.
type LocalImage struct {
	Path   string
	SHA256 string
}

// Local is everything the checked-in sources say the listing images are.
type Local struct {
	// Images maps an AppImageType to its ordered files.
	Images map[string][]LocalImage
	// NoAPISets are captured sets the API has no image type for (foldable).
	NoAPISets      []string
	ManifestSHA256 string
	ManifestPath   string
}

// CollectLocal joins the capture manifest with the source graphics. It
// refuses a manifest that failed Play's rules and any file that changed
// after the manifest was written.
func CollectLocal(src Source, manifestPath string) (Local, error) {
	l := Local{Images: map[string][]LocalImage{}, ManifestPath: manifestPath}
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		return l, err
	}
	sum := sha256.Sum256(raw)
	l.ManifestSHA256 = hex.EncodeToString(sum[:])
	m, err := LoadManifest(manifestPath)
	if err != nil {
		return l, err
	}
	if !m.OK {
		return l, fmt.Errorf("%s failed Play's per-set rule checks; fix the capture first (commandem store screenshots <dir>)", manifestPath)
	}
	types := map[string]string{}
	for _, s := range m.Sets {
		types[s.Set] = s.ImageType
	}
	skipped := map[string]bool{}
	for _, e := range m.Entries {
		p := filepath.Join(filepath.Dir(manifestPath), filepath.FromSlash(e.File))
		im, err := InspectPNG(p)
		if err != nil {
			return l, err
		}
		if im.SHA256 != e.SHA256 {
			return l, fmt.Errorf("%s changed since the manifest was written; re-run commandem store screenshots --apply", e.File)
		}
		typ := types[e.Set]
		if typ == "" {
			skipped[e.Set] = true
			continue
		}
		l.Images[typ] = append(l.Images[typ], LocalImage{Path: p, SHA256: e.SHA256})
	}
	for s := range skipped {
		l.NoAPISets = append(l.NoAPISets, s)
	}
	sort.Strings(l.NoAPISets)
	for typ, path := range map[string]string{"icon": src.IconPath, "featureGraphic": src.FeaturePath} {
		if path == "" {
			continue
		}
		im, err := InspectPNG(path)
		if err != nil {
			return l, err
		}
		l.Images[typ] = []LocalImage{{Path: path, SHA256: im.SHA256}}
	}
	return l, nil
}
