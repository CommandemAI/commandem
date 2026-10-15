package experiment

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

const IndexSchemaVersion = 1

type Cell struct {
	ID            string  `json:"id"`
	RunID         string  `json:"run_id,omitempty"`
	Unit          string  `json:"unit,omitempty"`
	PairID        string  `json:"pair_id,omitempty"`
	Arm           string  `json:"arm,omitempty"`
	Model         string  `json:"model,omitempty"`
	Status        string  `json:"status,omitempty"`
	Value         *int    `json:"value,omitempty"`
	CostUSD       float64 `json:"cost_usd,omitempty"`
	Source        string  `json:"source"`
	OpenReplay    string  `json:"open_replay,omitempty"`
	CompareReplay string  `json:"compare_replay,omitempty"`
	Archived      string  `json:"archived,omitempty"`
}

type Suite struct {
	Declaration
	Report             *Report                `json:"report,omitempty"`
	Reproducibility    *ReproducibilityReport `json:"reproducibility,omitempty"`
	Sources            []Source               `json:"source_hashes"`
	ReportError        string                 `json:"report_error,omitempty"`
	ProtocolHashActual string                 `json:"protocol_hash_actual,omitempty"`
	Drift              bool                   `json:"drift"`
	Claim              string                 `json:"claim"`
	Cells              []Cell                 `json:"cells"`
	CostUSD            float64                `json:"cost_usd"`
	LastUpdated        string                 `json:"last_updated,omitempty"`
}

type Index struct {
	SchemaVersion int       `json:"schema_version"`
	GeneratedAt   time.Time `json:"generated_at"`
	Suites        []Suite   `json:"suites"`
}

// List builds the read-only Experiments index. resolvableRunIDs is the durable
// run/receipt identity set supplied by the CLI; cells outside that set remain
// honest archive links instead of pretending Replay can open them.
func List(manifest string, resolvableRunIDs map[string]bool) (Index, error) {
	var config struct {
		Experiments []Declaration `toml:"experiment"`
	}
	if _, err := toml.DecodeFile(manifest, &config); err != nil {
		return Index{}, err
	}
	root, err := filepath.EvalSymlinks(filepath.Dir(manifest))
	if err != nil {
		return Index{}, err
	}
	index := Index{SchemaVersion: IndexSchemaVersion, GeneratedAt: time.Now().UTC(), Suites: []Suite{}}
	seen := map[string]bool{}
	for _, declaration := range config.Experiments {
		if declaration.Name == "" || seen[declaration.Name] {
			return Index{}, fmt.Errorf("empty or duplicate experiment name %q", declaration.Name)
		}
		seen[declaration.Name] = true
		if declaration.LifecycleOnly {
			continue
		}
		suite := Suite{Declaration: declaration, Cells: []Cell{}, Sources: []Source{}, Claim: "descriptive"}
		// Lifecycle money is advisory metadata. Invalid values must not make
		// the legacy statistical index impossible to encode; lifecycle rows
		// retain the corresponding findings and nullable projections.
		suite.CapUSD = lifecycleMoney(declaration.CapUSD)
		suite.SpendUSD = lifecycleMoney(declaration.SpendUSD)
		reproducibility := CheckReproducibility(root, declaration)
		suite.Reproducibility = &reproducibility
		if sources, sourceErr := HashResultSources(root, "", declaration); sourceErr == nil {
			suite.Sources = sources
		} else {
			suite.ReportError = sourceErr.Error()
		}
		if declaration.UnitKind == "" {
			suite.UnitKind = "task"
		}
		actual, hashErr := ComputeProtocolHash(root, declaration)
		if hashErr != nil {
			suite.ReportError = hashErr.Error()
		} else {
			suite.ProtocolHashActual = actual
			suite.Drift = declaration.ProtocolHash != "" && declaration.ProtocolHash != actual
		}
		if declaration.Paired && declaration.ProtocolHash != "" && !suite.Drift && hashErr == nil {
			suite.Claim = "measured"
		}
		if len(declaration.Results) > 0 {
			if report, reportErr := Ingest(root, declaration); reportErr == nil {
				suite.Report = &report
			} else if suite.ReportError == "" {
				// External validators may use their native result schema. Their
				// cells and source hashes still belong in the index, but Commandem
				// does not silently reinterpret their statistics.
				suite.ReportError = reportErr.Error()
			}
		}
		cells, cost, updated, cellErr := indexCells(root, declaration, resolvableRunIDs)
		if cellErr != nil && suite.ReportError == "" {
			suite.ReportError = cellErr.Error()
		}
		suite.Cells, suite.CostUSD = cells, cost
		if !updated.IsZero() {
			suite.LastUpdated = updated.UTC().Format(time.RFC3339)
		}
		index.Suites = append(index.Suites, suite)
	}
	sort.Slice(index.Suites, func(i, j int) bool { return index.Suites[i].Name < index.Suites[j].Name })
	return index, nil
}

// ComputeProtocolHash binds the declared executor scripts and result sources
// in manifest order. The path name is included so swapping equal files cannot
// preserve the revision accidentally.
func ComputeProtocolHash(root string, declaration Declaration) (string, error) {
	paths := append(append([]string{}, declaration.Scripts...), declaration.Results...)
	if len(paths) == 0 {
		return "", nil
	}
	hash := sha256.New()
	for _, relative := range paths {
		path, err := experimentPath(root, relative)
		if err != nil {
			return "", fmt.Errorf("protocol source %q: %w", relative, err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return "", fmt.Errorf("protocol source %q: %w", relative, err)
		}
		hash.Write([]byte(relative))
		hash.Write([]byte{0})
		hash.Write(data)
		hash.Write([]byte{0})
	}
	return "sha256:" + hex.EncodeToString(hash.Sum(nil)), nil
}

func experimentPath(root, relative string) (string, error) {
	if relative == "" || filepath.IsAbs(relative) {
		return "", fmt.Errorf("path must be project-relative")
	}
	cleanRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	path, err := filepath.EvalSymlinks(filepath.Join(cleanRoot, filepath.Clean(relative)))
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(cleanRoot, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path escapes the project")
	}
	return path, nil
}

func indexCells(root string, declaration Declaration, resolvable map[string]bool) ([]Cell, float64, time.Time, error) {
	cells := []Cell{}
	var cost float64
	var updated time.Time
	for _, relative := range declaration.Results {
		path, err := experimentPath(root, relative)
		if err != nil {
			return cells, cost, updated, err
		}
		file, err := os.Open(path)
		if err != nil {
			return cells, cost, updated, err
		}
		if info, statErr := file.Stat(); statErr != nil {
			file.Close()
			return cells, cost, updated, statErr
		} else {
			if !info.Mode().IsRegular() || info.Size() > 32*1024*1024 {
				file.Close()
				return cells, cost, updated, fmt.Errorf("results must be regular files no larger than 32 MiB")
			}
			if info.ModTime().After(updated) {
				updated = info.ModTime()
			}
		}
		scanner := bufio.NewScanner(file)
		scanner.Buffer(make([]byte, 4096), 1024*1024)
		line := 0
		for scanner.Scan() {
			line++
			var raw map[string]any
			if json.Unmarshal(scanner.Bytes(), &raw) != nil {
				continue
			}
			arm, _ := raw["arm"].(string)
			if arm == "" { // metadata/header row, not an experimental cell
				continue
			}
			runID, _ := raw["run_id"].(string)
			id, _ := raw["id"].(string)
			if id == "" {
				id = runID
			}
			if id == "" {
				id = fmt.Sprintf("%s:%d", relative, line)
			}
			cell := Cell{ID: id, RunID: runID, Arm: arm, Source: relative}
			cell.Unit, _ = raw["unit"].(string)
			cell.PairID, _ = raw["pair_id"].(string)
			cell.Model, _ = raw["model"].(string)
			cell.Status, _ = raw["status"].(string)
			if value, ok := raw["value"].(float64); ok {
				integer := int(value)
				cell.Value = &integer
			}
			if value, ok := raw["cost_usd"].(float64); ok {
				cell.CostUSD = value
				cost += value
			}
			if runID != "" && resolvable[runID] {
				cell.OpenReplay = "commandem://replay/" + runID
			} else {
				cell.Archived = fmt.Sprintf("%s#L%d", relative, line)
			}
			cells = append(cells, cell)
		}
		scanErr := scanner.Err()
		file.Close()
		if scanErr != nil {
			return cells, cost, updated, scanErr
		}
	}
	if declaration.Paired {
		pairs := map[string][]int{}
		for i, cell := range cells {
			if cell.PairID != "" && cell.Model != "" && cell.OpenReplay != "" {
				pairs[cell.Model+"\x00"+cell.PairID] = append(pairs[cell.Model+"\x00"+cell.PairID], i)
			}
		}
		for _, indexes := range pairs {
			if len(indexes) != 2 {
				continue
			}
			left, right := indexes[0], indexes[1]
			cells[left].CompareReplay = "commandem://replay/" + cells[left].RunID + "?compare=" + cells[right].RunID
		}
	}
	return cells, cost, updated, nil
}
