package registry

import (
	"bytes"
	"errors"
	"os"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/CommandemAI/commandem/internal/store"
)

// AppendTerminalScript previews or appends just one script block under the
// same lock and schema guard as the other manifest writers.
func AppendTerminalScript(root string, script Script, apply bool) (string, error) {
	path := ManifestPath(root)
	if apply {
		release, err := LockRoadmap(root)
		if err != nil {
			return "", err
		}
		defer release()
	}
	current, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	if err = checkManifestWritable(path, current); err != nil {
		return "", err
	}
	config, err := LoadManifest(root)
	if err != nil {
		return "", err
	}
	for _, row := range config.Scripts {
		if strings.EqualFold(row.Name, script.Name) {
			return "", errors.New("a project script with that name already exists")
		}
	}
	var block bytes.Buffer
	body := struct {
		Scripts []struct {
			Name    string `toml:"name"`
			Command string `toml:"command"`
		} `toml:"script"`
	}{}
	body.Scripts = append(body.Scripts, struct {
		Name    string `toml:"name"`
		Command string `toml:"command"`
	}{script.Name, script.Command})
	if err = toml.NewEncoder(&block).Encode(body); err != nil {
		return "", err
	}
	addition := "\n" + block.String()
	if len(current) > 0 && current[len(current)-1] != '\n' {
		addition = "\n" + addition
	}
	next := append(append([]byte(nil), current...), addition...)
	if err = ValidateManifestTOML(next, root); err != nil {
		return "", err
	}
	if apply {
		info, err := os.Lstat(path)
		if err != nil {
			return "", err
		}
		if !info.Mode().IsRegular() {
			return "", errors.New("project manifest must be a regular file")
		}
		if err = store.WriteAtomic(path, next, info.Mode().Perm()); err != nil {
			return "", err
		}
	}
	return addition, nil
}
