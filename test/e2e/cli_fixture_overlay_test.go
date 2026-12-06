package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// Build a separate test CLI. TestMain removes its artifacts with the stock CLI.
func buildCLIFixtureOverlay(name, path string, transform func(string) (string, error)) (string, error) {
	dir := filepath.Join(filepath.Dir(binPath), name)
	if err := os.Mkdir(dir, 0o700); err != nil {
		return "", err
	}
	overlayPath, err := writeCLIFixtureOverlay(dir, path, transform)
	if err != nil {
		return "", err
	}
	binary := filepath.Join(dir, filepath.Base(binPath))
	cmd := exec.Command("go", "build", "-p", "2", "-overlay", overlayPath, "-o", binary, "github.com/CommandemAI/commandem/cmd/commandem")
	if output, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("build %s: %w\n%s", name, err, output)
	}
	return binary, nil
}

func writeCLIFixtureOverlay(dir, path string, transform func(string) (string, error)) (string, error) {
	source, err := filepath.Abs(filepath.Join("..", "..", path))
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(source)
	if err != nil {
		return "", err
	}
	replacement, err := transform(string(data))
	if err != nil {
		return "", err
	}
	fixture := filepath.Join(dir, filepath.Base(source))
	if err := os.WriteFile(fixture, []byte(replacement), 0o600); err != nil {
		return "", err
	}
	replacements := map[string]string{source: fixture}
	if err := addPhaseTraceOverlay(dir, replacements); err != nil {
		return "", err
	}
	overlay, err := json.Marshal(map[string]map[string]string{"Replace": replacements})
	if err != nil {
		return "", err
	}
	overlayPath := filepath.Join(dir, "overlay.json")
	if err := os.WriteFile(overlayPath, overlay, 0o600); err != nil {
		return "", err
	}
	return overlayPath, nil
}
