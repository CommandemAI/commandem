//go:build windows

package webverify

import (
	"context"
	"fmt"
)

func inspectChrome(ctx context.Context, chrome, raw, shot string, opts Options) ([]Diagnostic, int, bool, error) {
	return nil, 0, false, fmt.Errorf("browser verify: Chrome debugging pipe and process-group cleanup: not supported on Windows yet")
}
