package linux

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func TestPackageConfig(t *testing.T) {
	var config struct {
		Name     string
		Arch     string
		Platform string
		Version  string
		Contents []struct {
			Src, Dst string
			Expand   bool
		}
	}
	file, err := os.Open("nfpm.yaml")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := yaml.NewDecoder(file).Decode(&config); err != nil {
		t.Fatal(err)
	}
	if config.Name != "commandem" || config.Platform != "linux" ||
		config.Arch != "${GOARCH}" || config.Version != "${LINUX_VERSION}" {
		t.Fatalf("incorrect nFPM package identity or build metadata")
	}

	want := map[string]string{
		"/usr/bin/commandem":                               "${LINUX_BIN_DIR}/commandem",
		"/usr/bin/commandem-server":                        "${LINUX_BIN_DIR}/commandem-server",
		"/usr/lib/systemd/system/commandem-server.service": "packaging/linux/commandem-server.service",
		"/usr/lib/systemd/user/commandem-server.service":   "packaging/linux/commandem-server-user.service",
	}
	seen := make(map[string]bool)
	for _, entry := range config.Contents {
		if !filepath.IsAbs(entry.Dst) || seen[entry.Dst] {
			t.Errorf("invalid or duplicate package destination %q", entry.Dst)
		}
		seen[entry.Dst] = true
		if src, ok := want[entry.Dst]; ok && entry.Src != src {
			t.Errorf("%s source = %q, want %q", entry.Dst, entry.Src, src)
		}
		if strings.HasPrefix(entry.Src, "${LINUX_BIN_DIR}/") {
			if !entry.Expand {
				t.Errorf("%s needs nFPM environment expansion", entry.Dst)
			}
		} else if _, err := os.Stat(filepath.Join("../..", entry.Src)); err != nil {
			t.Error(err)
		}
	}
	for dst := range want {
		if !seen[dst] {
			t.Errorf("missing package destination %s", dst)
		}
	}
}

func TestServiceUnits(t *testing.T) {
	for _, unit := range []struct {
		file, target string
		dynamicUser  bool
	}{
		{"commandem-server.service", "multi-user.target", true},
		{"commandem-server-user.service", "default.target", false},
	} {
		t.Run(unit.file, func(t *testing.T) {
			settings := readUnit(t, unit.file)
			for key, value := range map[string]string{
				"Service.NoNewPrivileges": "yes",
				"Service.ProtectSystem":   "strict",
				"Service.PrivateTmp":      "yes",
				"Service.UMask":           "0077",
				"Install.WantedBy":        unit.target,
			} {
				if got := settings[key]; got != value {
					t.Errorf("%s = %q, want %q", key, got, value)
				}
			}
			command := settings["Service.ExecStart"]
			if !strings.HasPrefix(command, "/usr/bin/commandem-server ") ||
				!strings.Contains(command, "127.0.0.1:7380") {
				t.Errorf("unexpected ExecStart %q", command)
			}
			if unit.dynamicUser {
				// The system unit must drop every capability and hide /home.
				if got, ok := settings["Service.CapabilityBoundingSet"]; !ok || got != "" {
					t.Errorf("CapabilityBoundingSet = %q (present %v), want empty", got, ok)
				}
				if got := settings["Service.ProtectHome"]; got != "yes" {
					t.Errorf("ProtectHome = %q, want yes", got)
				}
			}
			if settings["Service.User"] != "" ||
				(settings["Service.DynamicUser"] == "yes") != unit.dynamicUser {
				t.Error("incorrect unprivileged service identity")
			}
		})
	}
}

func readUnit(t *testing.T, path string) map[string]string {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	settings := make(map[string]string)
	var section string
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		switch {
		case line == "", strings.HasPrefix(line, "#"), strings.HasPrefix(line, ";"):
			continue
		case strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]"):
			section = line[1 : len(line)-1]
		default:
			key, value, ok := strings.Cut(line, "=")
			if !ok || section == "" || key == "" {
				t.Fatalf("invalid systemd setting %q", line)
			}
			settings[section+"."+key] = value
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	return settings
}
