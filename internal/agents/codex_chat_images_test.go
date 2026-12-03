package agents

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const codexImageThread = "owned-image-thread"

func codexImageFixture(t *testing.T, shade color.NRGBA) string {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	img.SetNRGBA(0, 0, shade)
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(b.Bytes())
}

func TestCodexExecImagePeer(t *testing.T) {
	logPath := os.Getenv("COMMANDEM_TEST_CODEX_IMAGE_ARGV")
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
	if len(args) == 0 || args[0] != "exec" {
		os.Exit(21)
	}
	resume := len(args) > 1 && args[1] == "resume"
	var images []string
	var promptArgs []string
	for i, arg := range args {
		if path, ok := strings.CutPrefix(arg, "--image="); ok {
			data, err := os.ReadFile(path)
			fi, statErr := os.Stat(path)
			if err != nil || statErr != nil || !filepath.IsAbs(path) || fi.Mode().Perm() != 0600 || len(data) < 8 {
				os.Exit(22)
			}
			file, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
			if err != nil {
				os.Exit(23)
			}
			_ = json.NewEncoder(file).Encode([]string{path, base64.StdEncoding.EncodeToString(data)})
			_ = file.Close()
			images = append(images, path)
		}
		if arg == "--" {
			promptArgs = args[i+1:]
			break
		}
	}
	if (!resume && (len(images) != 1 || len(promptArgs) != 1 || promptArgs[0] != "")) ||
		(resume && (len(images) != 2 || len(promptArgs) != 2 || promptArgs[0] != codexImageThread || promptArgs[1] != "--compare these")) {
		os.Exit(24)
	}
	_, _ = os.Stdout.WriteString(`{"type":"thread.started","thread_id":"owned-image-thread"}` + "\n")
	_, _ = os.Stdout.WriteString(`{"type":"turn.completed","usage":{"input_tokens":3,"output_tokens":1}}` + "\n")
	os.Exit(0)
}

func TestCodexExecFreshAndResumedImages(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "state"))
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	logPath := filepath.Join(home, "image-argv")
	t.Setenv("COMMANDEM_TEST_CODEX_IMAGE_ARGV", logPath)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	wrapper := filepath.Join(home, "codex")
	body := "#!/bin/sh\nexec '" + strings.ReplaceAll(exe, "'", "'\\''") + "' -test.run=^TestCodexExecImagePeer$ -- \"$@\"\n"
	if err := os.WriteFile(wrapper, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CODEX_BIN", wrapper)
	one := codexImageFixture(t, color.NRGBA{R: 255, A: 255})
	two := codexImageFixture(t, color.NRGBA{G: 255, A: 255})
	var input bytes.Buffer
	for _, turn := range []userTurn{{Images: []string{one}}, {Text: "--compare these", Images: []string{two, one}}} {
		if err := json.NewEncoder(&input).Encode(turn); err != nil {
			t.Fatal(err)
		}
	}
	var out strings.Builder
	if err := ChatViaAgent(t.Context(), codexAgent{}, ChatOpts{Project: "fixture", WorkingDir: t.TempDir()}, &input, &out); err != nil {
		t.Fatal(err)
	}
	got, err := os.Open(logPath)
	if err != nil {
		t.Fatalf("fake Codex never received image args: %v; events=%s", err, out.String())
	}
	defer got.Close()
	dec := json.NewDecoder(got)
	for _, want := range []string{one, two, one} {
		var pair []string
		if err := dec.Decode(&pair); err != nil || len(pair) != 2 || pair[1] != want {
			t.Fatalf("image was not passed to Codex intact: %v", err)
		}
		if _, err := os.Stat(pair[0]); !os.IsNotExist(err) {
			t.Fatalf("temporary image survived its provider turn: %v", err)
		}
	}
	if strings.Count(out.String(), `"event":"result"`) != 2 || !strings.Contains(out.String(), `"images"`) {
		t.Fatalf("want negotiated images and two successful turns: %s", out.String())
	}
}

func TestCodexWatchedTurnStartImages(t *testing.T) {
	codexApprovalFixture(t)
	img := codexImageFixture(t, color.NRGBA{B: 255, A: 255})
	t.Setenv("COMMANDEM_TEST_WATCHED_IMAGE", img)
	pathLog := filepath.Join(t.TempDir(), "watched-image")
	t.Setenv("COMMANDEM_TEST_WATCHED_IMAGE_PATH", pathLog)
	var in bytes.Buffer
	if err := json.NewEncoder(&in).Encode(userTurn{Text: "summary-only", Images: []string{img}}); err != nil {
		t.Fatal(err)
	}
	// An explicit steering request with an image must retain its full payload
	// as the next turn, even when the previous watched turn is in flight.
	if err := json.NewEncoder(&in).Encode(struct {
		Type string `json:"type"`
		userTurn
	}{Type: "steer", userTurn: userTurn{ID: "queued-image", Text: "summary-only", Images: []string{img}}}); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := ChatViaAgent(t.Context(), codexAgent{}, ChatOpts{
		Project: "watched-image", WorkingDir: t.TempDir(), InteractiveApproval: true, Mode: "default",
	}, &in, &out); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(pathLog)
	paths := strings.Fields(string(data))
	if err != nil || len(paths) != 2 || strings.Count(out.String(), `"event":"result"`) != 2 ||
		!strings.Contains(out.String(), `"images"`) || !strings.Contains(out.String(), `"approvals"`) {
		t.Fatalf("watched peer did not receive localImage with approvals and unchanged sandbox: %v; events=%s", err, out.String())
	}
	for _, path := range paths {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("temporary watched image survived its provider turn: %v", err)
		}
	}
}

func TestCodexImageRefusalsDoNotSpawn(t *testing.T) {
	for _, tc := range []struct {
		name, text, data string
		watched          bool
	}{
		{name: "plain invalid", text: "never send this alone", data: "not base64"},
		{name: "watched invalid", text: "never send this alone", data: "not base64", watched: true},
		{name: "private prompt", text: "token=AKIA" + strings.Repeat("8", 16), watched: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts, root, _, _ := privacyChatFixture(t, "classification = \"internal\"\n")
			marker := filepath.Join(root, "spawned")
			bin := filepath.Join(root, "codex")
			t.Setenv("COMMANDEM_TEST_CODEX_SPAWNED", marker)
			t.Setenv("COMMANDEM_AGENT_RUN", "")
			body := "#!/bin/sh\nprintf 'spawned' > \"$COMMANDEM_TEST_CODEX_SPAWNED\"\nexit 1\n"
			if err := os.WriteFile(bin, []byte(body), 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("COMMANDEM_CODEX_BIN", bin)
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
			if err := ChatViaAgent(t.Context(), codexAgent{}, opts, &input, &out); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(marker); !os.IsNotExist(err) {
				t.Fatalf("refused turn started a provider: %v", err)
			}
			if !strings.Contains(out.String(), `"error_class":"blocked_send"`) {
				t.Fatal("refused turn had no blocked-send result")
			}
		})
	}
}
