package agents

import (
	"errors"
	"reflect"
	"testing"

	"github.com/CommandemAI/commandem/internal/acpagent"
)

func TestReadCustomACPModels(t *testing.T) {
	for _, tc := range []struct {
		name    string
		payload string
		models  []string
		current string
	}{
		{"reported", `{"availableModels":[{"modelId":"provider/fast","name":"Fast"},{"modelId":"provider/deep"}],"currentModelId":"provider/deep"}`, []string{"provider/fast", "provider/deep"}, "provider/deep"},
		{"empty", `{"availableModels":[]}`, []string{}, ""},
		{"absent", "", nil, ""},
		{"duplicate", `{"availableModels":[{"modelId":"fast"},{"modelId":"fast"}]}`, nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("COMMANDEM_CUSTOM_ACP_CATALOG", tc.payload)
			profile := customACPFixture(t, acpagent.SandboxNone)
			got, err := ReadCustomACPModels(t.Context(), profile, "", "")
			if tc.models == nil {
				if err == nil {
					t.Fatalf("accepted invalid catalog: %+v", got)
				}
				return
			}
			if err != nil || !reflect.DeepEqual(got.Models, tc.models) || got.Current != tc.current {
				t.Fatalf("catalog = %+v, error = %v", got, err)
			}
			if tc.name == "reported" && !reflect.DeepEqual(got.ModelLabels, map[string]string{"provider/fast": "Fast"}) {
				t.Fatalf("labels = %v", got.ModelLabels)
			}
		})
	}
}

func TestReadNamedCopilotModelsUsesSelectedHome(t *testing.T) {
	profile := customACPFixture(t, acpagent.SandboxNone)
	profile.Name = "copilot"
	home := t.TempDir()
	t.Setenv("COMMANDEM_CUSTOM_ACP_COPILOT_CATALOG_HOME", home)
	t.Setenv("COMMANDEM_CUSTOM_ACP_CATALOG", `{"availableModels":[{"modelId":"account-model"}]}`)
	t.Setenv("GH_TOKEN", "ambient-fixture")
	previous := copilotTokenForAccount
	copilotTokenForAccount = func(account string) (string, error) {
		if account != "work" {
			return "", errors.New("wrong account")
		}
		return copilotCredentialCanary, nil
	}
	t.Cleanup(func() { copilotTokenForAccount = previous })
	got, err := ReadCustomACPModels(t.Context(), profile, "work", home)
	if err != nil || !reflect.DeepEqual(got.Models, []string{"account-model"}) {
		t.Fatalf("named catalog not delivered: %+v, %v", got, err)
	}
}
