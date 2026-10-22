//go:build darwin || linux

package agents

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/privacygate"
)

// Reflection is a baseline adapter only: this file builds against the shipped
// engine before ChatOpts has an admission seam. Missing fields leave baseline
// behavior intact; the actual owner entry, gate and fake command still run.
func runtimeOverrideFixture(t *testing.T, policy string, capture bool) (ChatOpts, string) {
	t.Helper()
	opts, _, _, _ := privacyChatFixture(t, policy)
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	root, err := filepath.EvalSymlinks(opts.WorkingDir)
	if err != nil {
		t.Fatal(err)
	}
	opts.WorkingDir = root
	settings := "[privacy]\nproject_override_schema = 1\n[[privacy.project_overrides]]\nproject_name = \"privacy-chat-fixture\"\ncanonical_root = " + `"` + root + `"` + "\nallow_sensitive_review = true\nallow_classified_posture = true\n"
	if err := os.WriteFile(filepath.Join(os.Getenv("COMMANDEM_HOME"), "settings.toml"), []byte(settings), 0600); err != nil {
		t.Fatal(err)
	}
	if capture {
		a, err := privacygate.CaptureProjectOverride(privacygate.Request{Project: opts.Project, WorkingDir: root, Provider: "claude", Account: opts.Account, PrivacyMode: opts.PrivacyMode, OpaqueWorkspace: true}, privacygate.OverrideCapture{ExplicitOwnerStart: true, Client: privacygate.OverrideClientV1})
		if err != nil || a == nil {
			t.Fatalf("INVALID capture: %v", err)
		}
		v := reflect.ValueOf(&opts).Elem()
		for name, value := range map[string]any{"PrivacyAuthorization": a, "PrivacyProfileHome": opts.AgentHome, "PrivacyOverrideOrigin": "owner_start"} {
			f := v.FieldByName(name)
			if f.IsValid() {
				f.Set(reflect.ValueOf(value))
			}
		}
	}
	return opts, filepath.Join(os.Getenv("COMMANDEM_HOME"), "privacy_override_authorizations.jsonl")
}

type runtimeOverrideAgent struct {
	fakeAgent
	t          *testing.T
	output     *bytes.Buffer
	audit      string
	requireUse bool
}

func (*runtimeOverrideAgent) Name() string { return "claude" }
func (f *runtimeOverrideAgent) Command(ctx context.Context, wd, resume, prompt, model, mode, effort string) *exec.Cmd {
	f.commands++
	if f.requireUse {
		data, err := os.ReadFile(f.audit)
		if err != nil || !bytes.Contains(data, []byte("occurrence_id")) {
			f.t.Error("DURABLE_BEFORE_PROVIDER: missing actual checked audit")
		}
		if !bytes.Contains(f.output.Bytes(), []byte(`"privacy_override"`)) {
			f.t.Error("DISCLOSURE_BEFORE_PROVIDER: missing actual wire notice")
		}
	}
	return exec.CommandContext(ctx, "/usr/bin/printf", "%s", "MSG\nDONE\n")
}

func TestPrivacyOverrideRuntimeOwnerTurnAndOriginOpposites(t *testing.T) {
	for _, tc := range []struct {
		name, origin   string
		capture, allow bool
	}{
		{"owner", "owner", true, true}, {"missing", "", true, false}, {"remote", "remote", true, false}, {"automatic", "automatic", true, false}, {"forged_start", "owner_start", true, false}, {"legacy_no_capture", "owner", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts, audit := runtimeOverrideFixture(t, "categories = [\"customer_data\"]\n", tc.capture)
			var out bytes.Buffer
			agent := &runtimeOverrideAgent{t: t, output: &out, audit: audit, requireUse: tc.allow}
			input, _ := json.Marshal(map[string]string{"text": "same synthetic request", "privacy_origin": tc.origin, "privacy_message_id": "message-fixture"})
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			err := ChatViaAgent(ctx, agent, opts, bytes.NewReader(append(input, '\n')), &out)
			if err != nil || ctx.Err() != nil {
				t.Fatalf("INVALID natural proxy completion: %v", err)
			}
			if (agent.commands == 1) != tc.allow {
				t.Errorf("OWNER_TURN_ADMISSION: allow=%v actual provider commands=%d", tc.allow, agent.commands)
			}
			var uses int
			for _, event := range privacyChatWire(t, out.Bytes()) {
				if raw := event["privacy_override"]; raw != nil {
					uses++
					var d struct {
						Phase        string   `json:"phase"`
						OccurrenceID string   `json:"occurrence_id"`
						MessageIDs   []string `json:"message_ids"`
					}
					if json.Unmarshal(raw, &d) != nil || d.Phase != "turn" || len(d.OccurrenceID) != 64 || len(d.MessageIDs) != 1 || d.MessageIDs[0] != "message-fixture" || privacyChatString(t, event, "user_message_id") != "message-fixture" {
						t.Error("closed turn disclosure lost occurrence or message identity")
					}
				}
			}
			if (uses == 1) != tc.allow {
				t.Errorf("PER_USE_NOTICE: allow=%v notices=%d", tc.allow, uses)
			}
			data, _ := os.ReadFile(audit)
			if !tc.allow && len(data) > 0 {
				t.Error("non-owner input must not create an override authorization record")
			}
		})
	}
}

func TestPrivacyOverrideRuntimeStartupBeforeActualFakeProvider(t *testing.T) {
	for _, tc := range []struct {
		name, policy   string
		capture, allow bool
	}{
		{"ordinary", "categories = [\"customer_data\"]\n", true, true},
		{"classified", "classification = \"restricted\"\n", true, true},
		{"legacy", "classification = \"restricted\"\n", false, false},
		{"healthy", "classification = \"internal\"\n", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts, audit := runtimeOverrideFixture(t, tc.policy, tc.capture)
			marker := os.Getenv("COMMANDEM_TEST_PRIVACY_CHAT_MARKER")
			var out bytes.Buffer
			input := &privacyChatInput{}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			err := Chat(ctx, opts, input, &out)
			if ctx.Err() != nil {
				t.Fatal("INVALID fake process deadline")
			}
			_, started := os.Stat(marker)
			if (err == nil) != tc.allow || (started == nil) != tc.allow {
				t.Errorf("OWNER_START_ADMISSION: allow=%v error=%v provider=%v", tc.allow, err, started == nil)
			}
			if tc.capture && tc.allow {
				data, _ := os.ReadFile(audit)
				if !bytes.Contains(data, []byte("occurrence_id")) || !strings.Contains(out.String(), `"privacy_override"`) {
					t.Error("startup requires durable audit and per-use wire disclosure")
				}
			}
		})
	}
}

func TestPrivacyOverrideRuntimeOwnerCannotLiftCredentials(t *testing.T) {
	opts, audit := runtimeOverrideFixture(t, "categories = [\"customer_data\"]\n", true)
	var out bytes.Buffer
	agent := &runtimeOverrideAgent{t: t, output: &out, audit: audit}
	input, _ := json.Marshal(map[string]string{"text": "token=AKIA" + strings.Repeat("7", 16), "privacy_origin": "owner", "privacy_message_id": "credential-control"})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := ChatViaAgent(ctx, agent, opts, bytes.NewReader(append(input, '\n')), &out); err != nil || ctx.Err() != nil {
		t.Fatalf("INVALID proxy completion: %v", err)
	}
	if agent.commands != 0 || strings.Contains(out.String(), `"privacy_override"`) {
		t.Error("credential refusal was lifted by owner origin")
	}
}
