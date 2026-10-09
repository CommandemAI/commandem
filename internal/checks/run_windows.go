//go:build windows

package checks

import (
	"context"
	"fmt"

	"github.com/CommandemAI/commandem/internal/registry"
)

func Run(ctx context.Context, cfg registry.ProjectConfig) (*Report, error) {
	return nil, fmt.Errorf("run project check: shell and process-group cancellation: not supported on Windows yet")
}
