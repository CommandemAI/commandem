//go:build darwin

package watermarkhook

import (
	"os"
	"path/filepath"
	"testing"
)

func corruptBinding(t *testing.T, f ownedFixture) string {
	t.Helper()
	if _, err := Bind(f.root, f.bundle, f.python); err != nil {
		t.Fatal("INSTRUMENT_INVALID: bind")
	}
	_, _, path, err := readConfig(f.root)
	if err != nil {
		t.Fatal("INSTRUMENT_INVALID: config")
	}
	if os.WriteFile(path, []byte("{not json"), 0600) != nil {
		t.Fatal("INSTRUMENT_INVALID: corrupt write")
	}
	return path
}

func TestCorruptBindingDegradesToOffAndIsQuarantined(t *testing.T) {
	f := fixture(t)
	path := corruptBinding(t, f)
	command, err := Spawn(f.root, filepath.Join(f.root, "commandem-fixture"))
	if err != nil || command != "" {
		t.Fatalf("WATERMARK_CORRUPT_BLOCKS_CHAT: spawn must degrade to no hook, got %q %v", command, err)
	}
	if _, err := os.Lstat(path + ".corrupt"); err != nil {
		t.Fatal("WATERMARK_CORRUPT_NOT_QUARANTINED")
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatal("WATERMARK_CORRUPT_LEFT_IN_PLACE")
	}
}

func TestOffRecoversCorruptBinding(t *testing.T) {
	f := fixture(t)
	path := corruptBinding(t, f)
	st, err := SetMode(f.root, "off")
	if err != nil || st.Mode != "off" {
		t.Fatalf("WATERMARK_OFF_NEEDS_VALID_CONFIG: %v %+v", err, st)
	}
	if _, err := os.Lstat(path + ".corrupt"); err != nil {
		t.Fatal("WATERMARK_CORRUPT_NOT_QUARANTINED")
	}
}

func TestBindReplacesCorruptBinding(t *testing.T) {
	f := fixture(t)
	path := corruptBinding(t, f)
	if st, err := Bind(f.root, f.bundle, f.python); err != nil || st.State != "ready" {
		t.Fatalf("WATERMARK_REBIND_NEEDS_VALID_CONFIG: %v %+v", err, st)
	}
	if _, err := os.Lstat(path + ".corrupt"); err != nil {
		t.Fatal("WATERMARK_CORRUPT_NOT_QUARANTINED")
	}
}

func TestCheckModeStillRefusesCorruptBinding(t *testing.T) {
	f := fixture(t)
	corruptBinding(t, f)
	if _, err := SetMode(f.root, "check"); err == nil {
		t.Fatal("WATERMARK_CHECK_ARMED_FROM_CORRUPT")
	}
}
