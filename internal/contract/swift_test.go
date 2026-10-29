package contract

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type SwiftGood struct {
	ID string `json:"id"`
	OK *bool  `json:"ok,omitempty"`
}
type SwiftMap struct {
	Value map[string]string `json:"value"`
}
type SwiftFloat struct {
	Value float64 `json:"value"`
}
type SwiftUnsigned struct {
	Value uint `json:"value"`
}
type SwiftInterface struct {
	Value any `json:"value"`
}
type SwiftBadTag struct {
	Value string `json:"value,string"`
}
type SwiftMissingTag struct{ Value string }
type SwiftKeyword struct {
	Value string `json:"class"`
}
type SwiftCollision struct {
	A string `json:"some_id"`
	B string `json:"someId"`
}
type SwiftEmbedded struct{ SwiftGood }
type SwiftRecursive struct {
	Next []SwiftRecursive `json:"next"`
}
type SwiftRequiredPointer struct {
	Value *bool `json:"value"`
}
type SwiftNestedSlice struct {
	Value [][]SwiftGood `json:"value"`
}
type SwiftMarshal struct {
	Value string `json:"value"`
}

func (SwiftMarshal) MarshalJSON() ([]byte, error) { return []byte(`{}`), nil }

// SwiftWireDefaultGood exercises wire:"default" -- the tolerant-decode
// escape hatch for a field an OLDER producer never sends (CLAUDE.md
// "Contract resilience": additive-only, decoders degrade rather than
// blank; Mission: m-6719091c). Covers both Swift types that legitimately
// need it (Int64, String); Bool is covered by swiftDefaultLiteral's own
// switch but has no real-world user yet.
type SwiftWireDefaultGood struct {
	Count  int    `json:"count,omitempty" wire:"default"`
	Oldest string `json:"oldest,omitempty" wire:"default"`
}

// SwiftWireDefaultMissingOmitempty: wire:"default" without the json tag's
// own ",omitempty" is refused -- a field claiming to tolerate absence on
// the wire must also be genuinely absentable by its own tag.
type SwiftWireDefaultMissingOmitempty struct {
	Count int `json:"count" wire:"default"`
}

// SwiftWireDefaultBadValue: any wire tag value other than "default" is
// refused outright (unrecognized, not silently ignored).
type SwiftWireDefaultBadValue struct {
	Count int `json:"count,omitempty" wire:"maybe"`
}

// SwiftWireDefaultUnsupportedType: wire:"default" is refused for a kind
// with no honest zero-value default (a nested struct) -- it must not
// guess a default for a type where that would risk hiding real data loss.
type SwiftWireDefaultUnsupportedType struct {
	Value SwiftGood `json:"value,omitempty" wire:"default"`
}

func TestSwiftSelectedGraph(t *testing.T) {
	ids := []string{"project_news", "project_news_unavailable"}
	a, err := GenerateSwiftFiles(ids)
	if err != nil {
		t.Fatal(err)
	}
	b, err := GenerateSwiftFiles([]string{ids[1], ids[0]})
	if err != nil || !reflect.DeepEqual(a, b) {
		t.Fatalf("not deterministic: %v", err)
	}
	if len(a) != 2 {
		t.Fatal(len(a))
	}
	news := string(a["ProjectNews.g.swift"])
	for _, s := range []string{"public struct ProjectNewsResponse: Decodable, Equatable", "public struct ProjectNewsEvent: Decodable, Equatable", "public let refreshMs: Int64", "public let events: [ProjectNewsEvent]?", "events = try values.decode([ProjectNewsEvent]?.self, forKey: .events)", "values.contains(.ok) ? try values.decode(Bool.self, forKey: .ok) : nil", "values.contains(.url) ? try values.decode(String.self, forKey: .url) : nil", `case snapshotId = "snapshot_id"`, "public let observedAt: String",
		// wire:"default" (Mission: m-6719091c, coordinator follow-up): an
		// OLDER Go producer never sends group_count/group_oldest_ts/
		// stale_runs_dropped at all, so the PROPERTY stays non-optional
		// (callers never see Int64?/String?) while the DECODE tolerates
		// absence, defaulting to each type's honest "nothing to report"
		// zero value -- never throwing/blanking the whole response.
		"public let groupCount: Int64", "public let groupOldestTs: String", "public let staleRunsDropped: Int64",
		"values.contains(.groupCount) ? try values.decode(Int64.self, forKey: .groupCount) : 0",
		`values.contains(.groupOldestTs) ? try values.decode(String.self, forKey: .groupOldestTs) : ""`,
		"values.contains(.staleRunsDropped) ? try values.decode(Int64.self, forKey: .staleRunsDropped) : 0",
	} {
		if !strings.Contains(news, s) {
			t.Errorf("missing %q", s)
		}
	}
	if strings.Contains(news, "Identifiable") || strings.Contains(news, "decodeIfPresent") || strings.Contains(news, "Date") {
		t.Fatal("loosened decoding or business identity")
	}
	one, err := GenerateSwiftFiles(ids[:1])
	if err != nil || len(one) != 1 {
		t.Fatalf("single selection: %v", err)
	}
}
func TestSwiftSelectionRefusesWithoutOutput(t *testing.T) {
	for _, ids := range [][]string{nil, {}, {""}, {"unknown"}, {"status"}, {"project_news", "project_news"}, {"project_news", "status"}, {"project_news", ""}} {
		t.Run(strings.Join(ids, "+"), func(t *testing.T) {
			out, err := GenerateSwiftFiles(ids)
			if err == nil || out != nil {
				t.Fatalf("must refuse atomically: %v %v", out, err)
			}
		})
	}
}
func TestSwiftUnsupportedGraphsRefuseWithoutOutput(t *testing.T) {
	healthy := PayloadSpec{ID: "healthy", Type: reflect.TypeOf(SwiftGood{})}
	out, err := generateSwiftSpecs([]PayloadSpec{healthy})
	if err != nil || len(out) != 1 {
		t.Fatalf("healthy: %v", err)
	}
	for _, v := range []any{SwiftMap{}, SwiftFloat{}, SwiftUnsigned{}, SwiftInterface{}, SwiftBadTag{}, SwiftMissingTag{}, SwiftCollision{}, SwiftEmbedded{}, SwiftRecursive{}, SwiftRequiredPointer{}, SwiftNestedSlice{}, SwiftMarshal{}, SwiftWireDefaultMissingOmitempty{}, SwiftWireDefaultBadValue{}, SwiftWireDefaultUnsupportedType{}} {
		typ := reflect.TypeOf(v)
		t.Run(typ.Name(), func(t *testing.T) {
			out, err := generateSwiftSpecs([]PayloadSpec{healthy, {ID: "unsupported", Type: typ}})
			if err == nil || out != nil {
				t.Fatalf("unsupported graph accepted/partial: %v %v", out, err)
			}
		})
	}
	out, err = generateSwiftSpecs([]PayloadSpec{healthy, {ID: "other", Type: healthy.Type}})
	if err == nil || out != nil {
		t.Fatal("shared named graph silently duplicated")
	}
}

// Compare the exact selected set, including extras: a stale generated type may
// compile successfully but no longer represent the selected graph.
func swiftDirectoryMatches(dir string, want map[string][]byte) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	if len(entries) != len(want) {
		return os.ErrInvalid
	}
	for _, entry := range entries {
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return err
		}
		if expected, ok := want[entry.Name()]; !ok || !bytes.Equal(data, expected) {
			return os.ErrInvalid
		}
	}
	return nil
}
func TestContractSwiftNewsInSync(t *testing.T) {
	files, err := GenerateSwiftFiles([]string{"project_news", "project_news_unavailable", "agent_catalog"})
	if err != nil {
		t.Fatal(err)
	}
	if err := swiftDirectoryMatches(filepath.Join("..", "..", "contract", "gen", "swift"), files); err != nil {
		t.Fatal("selected Swift drift; run make generate-contract-swift-news:", err)
	}
}
func TestSwiftDriftDiscriminates(t *testing.T) {
	files, err := GenerateSwiftFiles([]string{"project_news", "project_news_unavailable", "agent_catalog"})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := swiftDirectoryMatches(dir, files); err != nil {
		t.Fatal(err)
	}
	for _, mutant := range []struct {
		name, before, after string
	}{
		{"ProjectNews.g.swift", "refresh_ms", "mutant_ms"},
		{"AgentCatalog.g.swift", "discover_cmd", "mutant_cmd"},
	} {
		p := filepath.Join(dir, mutant.name)
		bad := bytes.Replace(files[mutant.name], []byte(mutant.before), []byte(mutant.after), 1)
		if bytes.Equal(bad, files[mutant.name]) {
			t.Fatalf("mutant not delivered: %s", mutant.name)
		}
		if err := os.WriteFile(p, bad, 0600); err != nil {
			t.Fatal(err)
		}
		if swiftDirectoryMatches(dir, files) == nil {
			t.Fatalf("mutant not rejected: %s", mutant.name)
		}
		if err := os.WriteFile(p, files[mutant.name], 0600); err != nil {
			t.Fatal(err)
		}
		if swiftDirectoryMatches(dir, files) != nil {
			t.Fatalf("restored output rejected: %s", mutant.name)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "Extra.swift"), []byte("// stale"), 0600); err != nil {
		t.Fatal(err)
	}
	if swiftDirectoryMatches(dir, files) == nil {
		t.Fatal("extra output not rejected")
	}
}
