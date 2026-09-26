package experiment

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// HashResultSources records exact result bytes without interpreting their row
// schema. External validators can therefore retain provenance even when their
// native rows are not eligible for Commandem's binary inference.
func HashResultSources(root, project string, declaration Declaration) ([]Source, error) {
	sources := make([]Source, 0, len(declaration.Results))
	seen := map[string]bool{}
	for _, relative := range declaration.Results {
		path, err := experimentPath(root, relative)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", relative, err)
		}
		if seen[path] {
			return nil, fmt.Errorf("duplicate results file %q", relative)
		}
		seen[path] = true
		file, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		info, err := file.Stat()
		if err != nil {
			file.Close()
			return nil, err
		}
		if !info.Mode().IsRegular() || info.Size() > 32*1024*1024 {
			file.Close()
			return nil, fmt.Errorf("results must be regular files no larger than 32 MiB")
		}
		hash := sha256.New()
		scanner := bufio.NewScanner(io.TeeReader(file, hash))
		scanner.Buffer(make([]byte, 4096), 1024*1024)
		rows := 0
		for scanner.Scan() {
			rows++
		}
		scanErr := scanner.Err()
		file.Close()
		if scanErr != nil {
			return nil, scanErr
		}
		sources = append(sources, Source{Project: project, Path: filepath.ToSlash(relative), SHA256: hex.EncodeToString(hash.Sum(nil)), Rows: rows})
	}
	return sources, nil
}
