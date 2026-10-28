package support

import (
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestAutoResumeAfterLimitDefaultAndSerialization(t *testing.T) {
	for _, tc := range []struct {
		name    string
		input   string
		want    bool
		present bool
	}{
		{"inherited_on", `{}`, true, false},
		{"explicit_on", `{"auto_resume_after_limit":true}`, true, true},
		{"explicit_off", `{"auto_resume_after_limit":false}`, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var p Preferences
			if err := json.Unmarshal([]byte(tc.input), &p); err != nil {
				t.Fatal(err)
			}
			if p.AutoResumeAfterLimitEnabled() != tc.want {
				t.Fatal("effective value changed")
			}
			raw, err := json.Marshal(p)
			if err != nil {
				t.Fatal(err)
			}
			var wire map[string]json.RawMessage
			if err := json.Unmarshal(raw, &wire); err != nil {
				t.Fatal(err)
			}
			v, found := wire["auto_resume_after_limit"]
			if found != tc.present {
				t.Fatalf("wire presence = %t, want %t", found, tc.present)
			}
			if found && string(v) != strconv.FormatBool(tc.want) {
				t.Fatal("explicit boolean was lost from JSON")
			}
		})
	}
	for _, draft := range []string{`auto_resume_after_limit = "false"`, `auto_resume_after_limit = 0`} {
		if err := ValidatePreferencesTOML([]byte(draft)); !errors.Is(err, ErrPreferencesTOMLValues) {
			t.Fatalf("non-boolean preference not rejected by the real validator: %v", err)
		}
	}
}

func TestAutoResumeAfterLimitTOMLFalseAndClearPreserveUnrelatedSettings(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("POLARIS_HOME", "")
	const original = "schema_version = 1\n# preserved setting\nfuture_setting = \"fixture\"\n\n[future]\nkeep = 7\n"
	path := SettingsPath()
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, enabled := range []bool{false, true, false} {
		value := enabled
		if err := MutatePreferences(func(p *Preferences) error { p.AutoResumeAfterLimit = &value; return nil }); err != nil {
			t.Fatal(err)
		}
		loaded, err := LoadPreferences()
		if err != nil {
			t.Fatal(err)
		}
		if loaded.AutoResumeAfterLimit == nil || *loaded.AutoResumeAfterLimit != enabled || loaded.AutoResumeAfterLimitEnabled() != enabled {
			t.Fatal("TOML erased explicit preference")
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		wantLine := "auto_resume_after_limit = false\n"
		if enabled {
			wantLine = "auto_resume_after_limit = true\n"
		}
		if strings.Count(string(raw), wantLine) != 1 {
			t.Fatal("explicit literal missing")
		}
		if strings.Replace(string(raw), wantLine, "", 1) != original {
			t.Fatal("unrelated settings changed")
		}
	}
	if err := MutatePreferences(func(p *Preferences) error { p.AutoResumeAfterLimit = nil; return nil }); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadPreferences()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.AutoResumeAfterLimit != nil || !loaded.AutoResumeAfterLimitEnabled() {
		t.Fatal("clear did not restore inherited on")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != original {
		t.Fatal("clear did not remove only the selected key")
	}
}

func TestAutoResumeAfterLimitUnsupportedKeyClearRefusesWithoutWrite(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("POLARIS_HOME", "")
	const original = "schema_version = 1\n\"auto_resume_after_limit\" = false\nfuture_setting = 7\n"
	path := SettingsPath()
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	err := MutatePreferences(func(p *Preferences) error { p.AutoResumeAfterLimit = nil; return nil })
	if err == nil || !strings.Contains(err.Error(), "refusing to update auto_resume_after_limit") {
		t.Fatalf("unsupported spelling must not report a successful clear: %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != original {
		t.Fatal("refused clear modified settings")
	}
}
