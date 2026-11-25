package permissionhook

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestArgsPreservesLiteralOwnerlessOptions(t *testing.T) {
	root := t.TempDir()
	exe := filepath.Join(root, "app's commandem")
	socket := filepath.Join(root, "gate socket")
	dir := filepath.Join(root, "project dir")
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
	legacy := quote(exe) + " __chat-permission-hook --sock " + quote(socket)
	oldArgs := []string{exe, "__chat-permission-hook", "--sock", socket}
	if got := Args(legacy); !reflect.DeepEqual(got, oldArgs) {
		t.Fatalf("legacy argv = %q, want %q", got, oldArgs)
	}

	ownerless := legacy + " --posture 'acceptEdits' --dir " + quote(dir) + " --project 'Example Project' --private"
	want := append(oldArgs, "--posture", "acceptEdits", "--dir", dir, "--project", "Example Project", "--private")
	if got := Args(ownerless); !reflect.DeepEqual(got, want) {
		t.Fatalf("ownerless argv = %q, want %q", got, want)
	}
	for _, invalid := range []string{legacy + " --posture 'full'", ownerless + " --extra 'unexpected'"} {
		if got := Args(invalid); got != nil {
			t.Errorf("accepted unsupported command: %q", got)
		}
	}
}
