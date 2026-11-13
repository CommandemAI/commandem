package gitbin

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/support"
)

func TestPathIsAbsoluteAndNeverInsideTheSupportDir(t *testing.T) {
	p, err := Path()
	if err != nil {
		t.Skip(err)
	}
	if !filepath.IsAbs(p) {
		t.Fatalf("not absolute: %s", p)
	}
	if sup := support.Dir(); sup != "" && strings.HasPrefix(p, sup) {
		t.Fatalf("git resolved inside the support dir (a script an agent can rewrite): %s", p)
	}
}
