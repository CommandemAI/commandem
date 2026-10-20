// Package participation resolves explicit copied configuration for offline
// training inputs. It performs no file discovery, graph filtering or training.
package participation

import (
	"errors"

	"github.com/BurntSushi/toml"
)

type Snapshot struct {
	SettingsTOML string    `json:"settings_toml"`
	Projects     []Project `json:"projects"`
}

type Project struct {
	Name         string   `json:"name"`
	Tags         []string `json:"tags"`
	Group        string   `json:"group"`
	ManifestTOML string   `json:"manifest_toml"`
}

const maxTOMLBytes = 64 << 10

func invalid() error { return errors.New("invalid frozen participation config") }

func globalConfig(source string) ([]string, []string, error) {
	if len(source) > maxTOMLBytes {
		return nil, nil, invalid()
	}
	var config struct {
		Matrix struct {
			Include []string `toml:"include"`
			Exclude []string `toml:"exclude"`
		} `toml:"matrix"`
	}
	metadata, err := toml.Decode(source, &config)
	if err != nil || unknownMatrixKeys(metadata) || len(config.Matrix.Include)+len(config.Matrix.Exclude) > 256 {
		return nil, nil, invalid()
	}
	return config.Matrix.Include, config.Matrix.Exclude, nil
}

func projectConfig(source string) (*bool, error) {
	if len(source) > maxTOMLBytes {
		return nil, invalid()
	}
	var config struct {
		Matrix struct {
			Participate *bool `toml:"participate"`
		} `toml:"matrix"`
	}
	metadata, err := toml.Decode(source, &config)
	if err != nil || unknownMatrixKeys(metadata) {
		return nil, invalid()
	}
	return config.Matrix.Participate, nil
}

func unknownMatrixKeys(metadata toml.MetaData) bool {
	for _, key := range metadata.Undecoded() {
		if len(key) > 0 && key[0] == "matrix" {
			return true
		}
	}
	return false
}
