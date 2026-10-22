//go:build darwin || linux

package support

import (
	"errors"
	"os"
	"testing"
)

func TestProjectPrivacyReaderCanonicalRootCannotContainNUL(t *testing.T) {
	path, root := privacySettingsFixture(t)
	if err := os.WriteFile(path, []byte("[privacy]\nproject_override_schema=1\n"+privacyRecord("Fixture", root)), 0600); err != nil {
		t.Fatal(err)
	}
	t.Run("healthy", func(t *testing.T) {
		got, err := ReadProjectPrivacyOverride("Fixture", root)
		if err != nil || got.Binding != PrivacyOverrideExact {
			t.Fatalf("healthy exact tuple refused: %+v %v", got, err)
		}
	})
	t.Run("invalid_root", func(t *testing.T) {
		got, err := ReadProjectPrivacyOverride("Fixture", root+"\x00")
		var cause *PrivacyOverrideReadError
		if !errors.As(err, &cause) || cause.Cause != PrivacyReadIdentity || got != (ProjectPrivacyOverride{}) {
			t.Fatalf("ROOT_SHAPE_EXPECTATION invalid canonical root was not a closed identity error: %+v %v", got, err)
		}
	})
}
