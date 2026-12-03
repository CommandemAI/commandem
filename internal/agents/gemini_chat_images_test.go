package agents

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The fake Gemini checks the proven wire shape: the staged private directory
// is added with --include-directories, and the -p prompt carries an absolute
// "@<dir>/<hash>.png" reference per image, ahead of the user's text. It logs
// path and bytes so the test can compare them with what the composer sent.
func TestGeminiHeadlessImagePeer(t *testing.T) {
	logPath := os.Getenv("COMMANDEM_TEST_GEMINI_IMAGE_ARGV")
	if logPath == "" {
		return
	}
	var args []string
	for i, arg := range os.Args {
		if arg == "--" {
			args = os.Args[i+1:]
			break
		}
	}
	var include, prompt string
	for i, arg := range args {
		switch {
		case arg == "--include-directories" && i+1 < len(args):
			include = args[i+1]
		case arg == "-p" && i+1 < len(args):
			prompt = args[i+1]
		}
	}
	refs := 0
	for _, field := range strings.Fields(prompt) {
		path, ok := strings.CutPrefix(field, "@")
		if !ok {
			continue
		}
		data, err := os.ReadFile(path)
		fi, statErr := os.Stat(path)
		if err != nil || statErr != nil || !filepath.IsAbs(path) || filepath.Dir(path) != include ||
			!strings.HasSuffix(path, ".png") || fi.Mode().Perm() != 0600 {
			os.Exit(22)
		}
		file, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			os.Exit(23)
		}
		_ = json.NewEncoder(file).Encode([]string{path, base64.StdEncoding.EncodeToString(data), prompt})
		_ = file.Close()
		refs++
	}
	if include == "" || refs == 0 {
		os.Exit(24)
	}
	_, _ = os.Stdout.WriteString(`{"type":"init","session_id":"gem-image-thread"}` + "\n")
	_, _ = os.Stdout.WriteString(`{"type":"result","status":"success"}` + "\n")
	os.Exit(0)
}

func TestGeminiHeadlessImagesReachCLI(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "state"))
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	logPath := filepath.Join(home, "image-argv")
	t.Setenv("COMMANDEM_TEST_GEMINI_IMAGE_ARGV", logPath)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	wrapper := filepath.Join(home, "gemini")
	body := "#!/bin/sh\nexec '" + strings.ReplaceAll(exe, "'", "'\\''") + "' -test.run=^TestGeminiHeadlessImagePeer$ -- \"$@\"\n"
	if err := os.WriteFile(wrapper, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_GEMINI_BIN", wrapper)
	one := codexImageFixture(t, color.NRGBA{R: 255, A: 255})
	two := codexImageFixture(t, color.NRGBA{G: 255, A: 255})
	var input bytes.Buffer
	for _, turn := range []userTurn{{Images: []string{one}}, {Text: "compare these", Images: []string{two, one}}} {
		if err := json.NewEncoder(&input).Encode(turn); err != nil {
			t.Fatal(err)
		}
	}
	var out strings.Builder
	if err := ChatViaAgent(t.Context(), geminiAgent{}, ChatOpts{Project: "fixture", WorkingDir: t.TempDir()}, &input, &out); err != nil {
		t.Fatal(err)
	}
	got, err := os.Open(logPath)
	if err != nil {
		t.Fatalf("fake Gemini never received image refs: %v; events=%s", err, out.String())
	}
	defer got.Close()
	dec := json.NewDecoder(got)
	for i, want := range []string{one, two, one} {
		var rec []string
		if err := dec.Decode(&rec); err != nil || len(rec) != 3 || rec[1] != want {
			t.Fatalf("image %d was not passed to Gemini intact: %v", i, err)
		}
		if _, err := os.Stat(rec[0]); !os.IsNotExist(err) {
			t.Fatalf("temporary image survived its provider turn: %v", err)
		}
		if i == 2 && !strings.HasSuffix(rec[2], "\n\ncompare these") {
			t.Fatalf("user text did not follow the image refs: %q", rec[2])
		}
	}
	if strings.Count(out.String(), `"event":"result"`) != 2 || !strings.Contains(out.String(), `"images"`) {
		t.Fatalf("want negotiated images and two successful turns: %s", out.String())
	}
}

func TestGeminiImageRefusalsDoNotSpawn(t *testing.T) {
	for _, tc := range []struct {
		name, text, data string
		watched          bool
	}{
		{name: "plain invalid", text: "never send this alone", data: "not base64"},
		{name: "watched invalid", text: "never send this alone", data: "not base64", watched: true},
		{name: "private prompt", text: "token=AKIA" + strings.Repeat("8", 16)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts, root, _, _ := privacyChatFixture(t, "classification = \"internal\"\n")
			marker := filepath.Join(root, "spawned")
			bin := filepath.Join(root, "gemini")
			t.Setenv("COMMANDEM_TEST_GEMINI_SPAWNED", marker)
			t.Setenv("COMMANDEM_AGENT_RUN", "")
			body := "#!/bin/sh\nprintf 'spawned' > \"$COMMANDEM_TEST_GEMINI_SPAWNED\"\nexit 1\n"
			if err := os.WriteFile(bin, []byte(body), 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("COMMANDEM_GEMINI_BIN", bin)
			opts.InteractiveApproval = tc.watched
			opts.Mode = "default"
			data := tc.data
			if data == "" {
				data = codexImageFixture(t, color.NRGBA{R: 255, A: 255})
			}
			var input, out bytes.Buffer
			if err := json.NewEncoder(&input).Encode(userTurn{Text: tc.text, Images: []string{data}}); err != nil {
				t.Fatal(err)
			}
			if err := ChatViaAgent(t.Context(), geminiAgent{}, opts, &input, &out); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(marker); !os.IsNotExist(err) {
				t.Fatalf("refused turn started a provider: %v", err)
			}
			if !strings.Contains(out.String(), `"error_class":"blocked_send"`) {
				t.Fatalf("refused turn had no blocked-send result: %s", out.String())
			}
			if tc.watched && strings.Contains(out.String(), `"images"`) {
				t.Fatalf("watched Gemini route advertised images: %s", out.String())
			}
		})
	}
}
