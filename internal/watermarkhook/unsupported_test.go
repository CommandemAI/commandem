//go:build !darwin

package watermarkhook

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type forbiddenReader struct{}

func (forbiddenReader) Read([]byte) (int, error) { panic("WATERMARK_UNSUPPORTED_READ_INPUT") }

var _ io.Reader = forbiddenReader{}

func TestNonDarwinWatermarkHookIsUnavailableAndInert(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "uncreated-project")
	for _, s := range []Status{Inspect(root)} {
		if s.State != "unavailable" || s.Mode != "off" || !strings.Contains(s.Reason, "macOS") {
			t.Fatal("WATERMARK_UNSUPPORTED_PLATFORM_ADVERTISED_READY")
		}
	}
	if s, err := Bind(root, filepath.Join(base, "bundle"), filepath.Join(base, "python")); !errors.Is(err, ErrUnavailable) || s.State != "unavailable" {
		t.Fatal("WATERMARK_UNSUPPORTED_BIND_NOT_REFUSED")
	}
	if _, err := SetMode(root, "check"); !errors.Is(err, ErrUnavailable) {
		t.Fatal("WATERMARK_UNSUPPORTED_MODE_NOT_REFUSED")
	}
	if command, err := Spawn(root, filepath.Join(base, "commandem")); command != "" || err != nil {
		t.Fatal("WATERMARK_UNSUPPORTED_DEFAULT_CHAT_NOT_INERT")
	}
	result := Handle(context.Background(), root, "unread-config", "unread-generation", forbiddenReader{})
	if result.ExitCode == 0 || result.Stdout != "" || !strings.Contains(result.Stderr, "macOS") {
		t.Fatal("WATERMARK_UNSUPPORTED_RECEIVER_NOT_REFUSED")
	}
	entries, err := os.ReadDir(base)
	if err != nil || len(entries) != 0 {
		t.Fatal("WATERMARK_UNSUPPORTED_CREATED_STATE")
	}
}
