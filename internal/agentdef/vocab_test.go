package agentdef

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
)

func TestAgentDefinitionVocabMatchesContract(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "contract", "vocab.json"))
	if err != nil {
		t.Fatal(err)
	}
	var vocab map[string]json.RawMessage
	if err := json.Unmarshal(data, &vocab); err != nil {
		t.Fatal(err)
	}
	families := map[string][]string{
		"agentdef_engines":          stringsOf(Engines()),
		"agentdef_permission_modes": stringsOf(PermissionModes()),
		"agentdef_property_kinds":   stringsOf(PropertyKinds()),
		"agentdef_artifact_kinds":   stringsOf(ArtifactKinds()),
		"agentdef_compile_targets":  stringsOf(CompileTargets()),
		"agentdef_mapping_classes":  stringsOf(MappingClasses()),
		"agentdef_persona_roles":    stringsOf(PersonaRoles()),
	}
	for family, got := range families {
		t.Run(family, func(t *testing.T) {
			var want []string
			if err := json.Unmarshal(vocab[family], &want); err != nil {
				t.Fatal(err)
			}
			sort.Strings(got)
			sort.Strings(want)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("wire vocabulary drift: go=%v contract=%v", got, want)
			}
		})
	}
}
func stringsOf[T ~string](values []T) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		out = append(out, string(v))
	}
	return out
}
