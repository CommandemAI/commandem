package registry

import (
	"os"
	"path/filepath"
	"testing"
)

func writeCredentialManifest(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ManifestName), []byte("name = \"CredManifest\"\ncheck_command = \"true\"\n"+body), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestManifestCredentialsTableIsAdditiveAndValidated(t *testing.T) {
	cfg, err := LoadManifest(writeCredentialManifest(t, ""))
	if err != nil || len(cfg.Credentials.Env) != 0 {
		t.Fatalf("manifest without [credentials] must load unchanged: %v", err)
	}
	cfg, err = LoadManifest(writeCredentialManifest(t, "[credentials]\nenv = [\"API_KEY=my.route\", \"DEPLOY_TOKEN=deploy\"]\n"))
	if err != nil || len(cfg.Credentials.Env) != 2 || cfg.Credentials.Env[0] != "API_KEY=my.route" {
		t.Fatalf("valid [credentials] not loaded: %+v %v", cfg.Credentials, err)
	}
	for _, bad := range []string{"PATH=route", "lower=route", "A=one\", \"A=two", "NOEQUALS"} {
		if _, err := LoadManifest(writeCredentialManifest(t, "[credentials]\nenv = [\""+bad+"\"]\n")); err == nil {
			t.Fatalf("invalid entry %q loaded", bad)
		}
	}
	if err := ValidateManifestTOML([]byte("name = \"X\"\ncheck_command = \"true\"\n[credentials]\nenv = [\"PATH=route\"]\n"), t.TempDir()); err == nil {
		t.Fatal("manifest validator accepted a reserved variable")
	}
}
