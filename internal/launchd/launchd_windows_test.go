//go:build windows

package launchd

import (
	"strings"
	"testing"
)

func TestWindowsServicesReturnUnsupported(t *testing.T) {
	for _, spec := range []agentSpec{daemonSpec(), runnerSpec(nil)} {
		if err := installSpec(spec, `C:\commandem.exe`); err == nil || !strings.Contains(err.Error(), "not supported on Windows yet") {
			t.Fatalf("install %s: %v", spec.Label, err)
		}
		if err := uninstallFor(spec.Label); err == nil {
			t.Fatalf("uninstall %s reported success", spec.Label)
		}
		if loaded, pid, err := statusForLabel(spec.Label); loaded || pid != 0 || err == nil {
			t.Fatalf("status = %v, %d, %v", loaded, pid, err)
		}
		if path, err := servicePathFor(spec.Label); path != "" || err == nil {
			t.Fatalf("service path = %q, %v", path, err)
		}
	}
	if path, err := LogPath(); path != "" || err == nil {
		t.Fatalf("log path = %q, %v", path, err)
	}
}
