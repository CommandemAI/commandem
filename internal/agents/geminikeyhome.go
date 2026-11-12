package agents

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// geminiAuthBaseHome is the directory whose ".gemini" holds the user's own
// Gemini CLI state: an explicit profile home, else a caller-exported
// GEMINI_CLI_HOME, else the OS home.
func geminiAuthBaseHome(agentHome string) (string, error) {
	if agentHome != "" {
		return agentHome, nil
	}
	if h := os.Getenv("GEMINI_CLI_HOME"); h != "" {
		return h, nil
	}
	return os.UserHomeDir()
}

// geminiKeyAuthHome builds a throwaway GEMINI_CLI_HOME that selects the API
// key route without touching the user's own settings.
//
// Trigger: live test 2026-11-05 -- with GEMINI_API_KEY configured, runs still
// authenticated through the user's oauth-personal selection. Mechanism: the
// earlier channel, GEMINI_CLI_SYSTEM_SETTINGS_PATH, is ignored by Gemini CLI
// 0.66 unless the file's directory is root-owned, and Commandem never needs
// root; the headless path never used any override. The user-level
// settings.json inside GEMINI_CLI_HOME is a supported channel needing no
// privilege. The overlay holds a copy of the user's settings with only
// security.auth.selectedType forced to gemini-api-key, and symlinks every
// other entry of the real .gemini (sessions under tmp/, caches) so
// transcripts land in, and resume from, the real archive. The key is never
// written (the CLI reads it from the environment) and the user's own
// settings.json is only read.
func geminiKeyAuthHome(agentHome string) (string, func(), error) {
	return geminiKeyAuthHomeWith(agentHome, nil)
}

// geminiKeyAuthHomeWith is geminiKeyAuthHome plus a Persona delivery
// (personadelivery.go): the persona's files are written into the overlay, and
// the owner's own ~/.gemini/GEMINI.md, if any, is kept by prepending it to the
// persona text instead of being symlinked. The overlay root is 0700 and every
// file 0600; no credential file is ever copied (they stay symlinks to the real
// archive), and nothing here logs file contents. The caller removes the
// overlay when the turn ends.
func geminiKeyAuthHomeWith(agentHome string, personaFiles map[string][]byte) (string, func(), error) {
	base, err := geminiAuthBaseHome(agentHome)
	if err != nil {
		return "", func() {}, fmt.Errorf("Gemini API-key route home: %w", err)
	}
	real := filepath.Join(base, ".gemini")
	if err := os.MkdirAll(filepath.Join(real, "tmp"), 0o700); err != nil {
		return "", func() {}, fmt.Errorf("Gemini API-key route state directory: %w", err)
	}
	overlay, err := os.MkdirTemp("", "commandem-gemini-home")
	if err != nil {
		return "", func() {}, fmt.Errorf("Gemini API-key route: %w", err)
	}
	cleanup := func() { _ = os.RemoveAll(overlay) }
	fail := func(err error) (string, func(), error) {
		cleanup()
		return "", func() {}, fmt.Errorf("Gemini API-key route: %w", err)
	}
	dir := filepath.Join(overlay, ".gemini")
	if err := os.Mkdir(dir, 0o700); err != nil {
		return fail(err)
	}
	entries, err := os.ReadDir(real)
	if err != nil {
		return fail(err)
	}
	for _, e := range entries {
		if e.Name() == "settings.json" {
			continue
		}
		if _, replaced := personaFiles[filepath.ToSlash(filepath.Join(".gemini", e.Name()))]; replaced {
			continue
		}
		if err := os.Symlink(filepath.Join(real, e.Name()), filepath.Join(dir, e.Name())); err != nil {
			return fail(err)
		}
	}
	settings := map[string]any{}
	if b, err := os.ReadFile(filepath.Join(real, "settings.json")); err == nil {
		// Unparseable (e.g. commented) settings fall back to the override
		// alone rather than blocking the key route.
		if json.Unmarshal(b, &settings) != nil || settings == nil {
			settings = map[string]any{}
		}
	}
	delete(settings, "selectedAuthType")
	security, _ := settings["security"].(map[string]any)
	if security == nil {
		security = map[string]any{}
	}
	auth, _ := security["auth"].(map[string]any)
	if auth == nil {
		auth = map[string]any{}
	}
	auth["selectedType"] = "gemini-api-key"
	security["auth"] = auth
	settings["security"] = security
	out, err := json.Marshal(settings)
	if err != nil {
		return fail(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), out, 0o600); err != nil {
		return fail(err)
	}
	if err := os.Chmod(overlay, 0o700); err != nil {
		return fail(err)
	}
	for rel, data := range personaFiles {
		if !safeOverlayRel(rel) {
			return fail(fmt.Errorf("refusing persona overlay path %q", rel))
		}
		if rel == geminiPersonaFile {
			if own, err := os.ReadFile(filepath.Join(real, "GEMINI.md")); err == nil && len(strings.TrimSpace(string(own))) > 0 {
				data = append(append(append([]byte{}, own...), []byte("\n\n")...), data...)
			}
		}
		dst := filepath.Join(overlay, rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return fail(err)
		}
		if err := os.WriteFile(dst, data, 0o600); err != nil {
			return fail(err)
		}
	}
	return overlay, cleanup, nil
}

// withEnvVar returns env with key set to value, replacing any prior entry.
func withEnvVar(env []string, key, value string) []string {
	out := make([]string, 0, len(env)+1)
	for _, kv := range env {
		if !strings.HasPrefix(kv, key+"=") {
			out = append(out, kv)
		}
	}
	return append(out, key+"="+value)
}
