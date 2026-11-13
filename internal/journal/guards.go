package journal

import (
	"os"
	"path/filepath"
	"strings"
)

func harnessOrigin() bool {
	for _, k := range []string{"XCTestConfigurationFilePath", "COMMANDEM_SOAK", "COMMANDEM_LIVE_SNAPSHOT", "COMMANDEM_SNAPSHOT", "POLARIS_SNAPSHOT"} {
		if os.Getenv(k) != "" {
			return true
		}
	}
	return false
}
func defaultDir(dir string) bool {
	return protectedDefaultDir(dir)
}
func (j *Journal) guards() error {
	mode := strings.ToLower(os.Getenv("COMMANDEM_PRIVACY_MODE"))
	if os.Getenv("COMMANDEM_CHAT_INCOGNITO") == "1" || mode == "incognito" || mode == "strict" {
		return ErrSuppressedIncognito
	}
	if err := j.fs().guard(j.segmentPath()); err != nil {
		return err
	}
	// support's startup guard names the canonical namespace. Inspection may
	// select the legacy sibling; protect that alias without migrating it.
	parent := filepath.Dir(j.Dir)
	if filepath.Base(parent) == "polaris" {
		canonical := filepath.Join(filepath.Dir(parent), "commandem", filepath.Base(j.Dir), filepath.Base(j.segmentPath()))
		if err := j.fs().guard(canonical); err != nil {
			return err
		}
	}
	if harnessOrigin() {
		protected, known := protectedRootStatus(j.Dir)
		if protected || !known || j.fs().isDefault(j.Dir) {
			return ErrTestOrigin
		}
	}
	if j.Dir == "" || !filepath.IsAbs(j.Dir) {
		return ErrInvalidEvent
	}
	return nil
}
