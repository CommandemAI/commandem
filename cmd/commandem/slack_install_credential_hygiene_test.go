//go:build darwin

package main

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/CommandemAI/commandem/internal/launchd"
	"github.com/CommandemAI/commandem/internal/support"
)

const slackInstallCredentialCanary = "SLACK_INSTALL_CREDENTIAL_CANARY"

type slackInstallCredentialWitness struct {
	arguments             []string
	credentialPresent     bool
	credentialArgument    bool
	credentialOccurrences int
}

// The observer decodes the real artifact independently of the shared service
// renderer. Malformed or missing argv is calibration-invalid, never clean.
func observeSlackInstallCredential(raw []byte, credential string) (slackInstallCredentialWitness, error) {
	var witness slackInstallCredentialWitness
	decoder := xml.NewDecoder(bytes.NewReader(raw))
	found := false
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			if !found || len(witness.arguments) < 2 {
				return witness, errors.New("Slack artifact omitted installed arguments")
			}
			break
		}
		if err != nil {
			return witness, errors.New("Slack artifact is not valid XML")
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Local != "key" {
			continue
		}
		var key string
		if decoder.DecodeElement(&key, &start) != nil {
			return witness, errors.New("Slack artifact key is not readable")
		}
		if key != "ProgramArguments" {
			continue
		}
		if found {
			return witness, errors.New("Slack artifact duplicated installed arguments")
		}
		for {
			token, err = decoder.Token()
			if err != nil {
				return witness, errors.New("Slack artifact argument array is missing")
			}
			if text, ok := token.(xml.CharData); ok && strings.TrimSpace(string(text)) == "" {
				continue
			}
			break
		}
		arrayStart, ok := token.(xml.StartElement)
		if !ok || arrayStart.Name.Local != "array" {
			return witness, errors.New("Slack artifact arguments are not an array")
		}
		var array struct {
			Values []string `xml:"string"`
		}
		if decoder.DecodeElement(&array, &arrayStart) != nil {
			return witness, errors.New("Slack artifact arguments are not readable")
		}
		witness.arguments, found = array.Values, true
	}
	witness.credentialOccurrences = bytes.Count(raw, []byte(credential))
	for _, argument := range witness.arguments {
		if argument == credential {
			witness.credentialArgument = true
		}
	}
	witness.credentialPresent = witness.credentialOccurrences > 0 || witness.credentialArgument
	return witness, nil
}

func TestSlackInstallCredentialObserverControls(t *testing.T) {
	credential := "https://hooks.example.invalid/services/" + slackInstallCredentialCanary
	cases := []struct {
		name       string
		raw        string
		credential bool
		invalid    bool
	}{
		{"reference", `<plist><dict><key>ProgramArguments</key><array><string>/bin/commandem</string><string>slack</string><string>--webhook-url-file</string><string>/fixture/credential-reference</string></array></dict></plist>`, false, false},
		{"credential", `<plist><dict><key>ProgramArguments</key><array><string>/bin/commandem</string><string>slack</string><string>--webhook-url</string><string>` + credential + `</string></array></dict></plist>`, true, false},
		{"malformed", `<plist><dict><key>ProgramArguments</key><array>`, false, true},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			observed, err := observeSlackInstallCredential([]byte(test.raw), credential)
			if (err != nil) != test.invalid || err == nil && observed.credentialPresent != test.credential {
				t.Fatal("C2: installation credential observer did not discriminate its registered control")
			}
		})
	}
}

type slackInstallDenyHTTP struct{ calls atomic.Int32 }

func (transport *slackInstallDenyHTTP) RoundTrip(*http.Request) (*http.Response, error) {
	transport.calls.Add(1)
	return nil, errors.New("Slack installation fixture forbids HTTP transport")
}

func TestSlackInstallDoesNotPersistWebhookCredential(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal("calibration: private Slack fixture HOME could not be canonicalized")
	}
	supportDir := filepath.Join(home, "support")
	privateBin := filepath.Join(home, "bin")
	if os.Mkdir(supportDir, 0700) != nil || os.Mkdir(privateBin, 0700) != nil {
		t.Fatal("calibration: private Slack fixture directories could not be created")
	}
	managerLog := filepath.Join(home, "fake-manager-calls")
	manager := `#!/bin/sh
umask 077
case "$1" in load|unload) ;; *) exit 91;; esac
[ "$#" -eq 2 ] || exit 92
case "$2" in "$SLACK_HYGIENE_OWN_HOME"/Library/LaunchAgents/*.plist) ;; *) exit 93;; esac
printf '%s %s\n' "$1" "$2" >> "$SLACK_HYGIENE_MANAGER_CALLS"
exit 0
`
	if os.WriteFile(filepath.Join(privateBin, "launchctl"), []byte(manager), 0700) != nil {
		t.Fatal("calibration: owned fake launchctl could not be installed")
	}
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", supportDir)
	t.Setenv("POLARIS_HOME", "")
	t.Setenv("COMMANDEM_NO_DOTENV", "1")
	t.Setenv("COMMANDEM_NO_ROADMAP_AUTOSYNC", "1")
	t.Setenv("COMMANDEM_HOOK_DRYRUN", "1")
	t.Setenv("COMMANDEM_SLACK_WEBHOOK_URL", "")
	t.Setenv("PATH", privateBin)
	t.Setenv("SLACK_HYGIENE_OWN_HOME", home)
	t.Setenv("SLACK_HYGIENE_MANAGER_CALLS", managerLog)
	transport := &slackInstallDenyHTTP{}
	previousClient := http.DefaultClient
	http.DefaultClient = &http.Client{Transport: transport}
	t.Cleanup(func() { http.DefaultClient = previousClient })
	credential := "https://hooks.example.invalid/services/" + slackInstallCredentialCanary
	code, output := execVerb(t, "slack", "--install", "--webhook-url", credential, "--interval", "7s")
	if transport.calls.Load() != 0 {
		t.Fatal("calibration: Slack installation attempted forbidden HTTP transport")
	}
	if code != 0 || strings.Contains(output, slackInstallCredentialCanary) {
		t.Fatal("calibration: actual Slack install handler failed or exposed fixture credential in diagnostics")
	}
	path, err := launchd.SlackPlistPath()
	if err != nil || filepath.Dir(path) != filepath.Join(home, "Library", "LaunchAgents") {
		t.Fatal("calibration: actual Slack service artifact escaped private HOME")
	}
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) > 64*1024 {
		t.Fatal("calibration: actual Slack service artifact is missing or oversized")
	}
	observed, err := observeSlackInstallCredential(raw, credential)
	secretPath := support.SlackWebhookSecretPath()
	executable, executableErr := os.Executable()
	wantArguments := []string{executable, "slack", "--webhook-file", secretPath, "--watch", "--interval", "7s"}
	if err != nil || executableErr != nil || !slices.Equal(observed.arguments, wantArguments) {
		t.Fatal("calibration: actual Slack artifact omitted its requested watcher semantics")
	}
	secretInfo, err := os.Lstat(secretPath)
	if err != nil || !secretInfo.Mode().IsRegular() || secretInfo.Mode().Perm() != 0600 || secretInfo.Size() > 4096 || filepath.Dir(secretPath) != supportDir {
		t.Fatal("calibration: Slack credential storage is not a private regular file inside fixture support")
	}
	secretBytes, err := os.ReadFile(secretPath)
	if err != nil || strings.TrimSpace(string(secretBytes)) != credential {
		t.Fatal("calibration: installed credential reference does not preserve the supplied webhook")
	}
	calls, err := os.ReadFile(managerLog)
	legacyPath := filepath.Join(filepath.Dir(path), "com.scarcrux.polaris.slack.plist")
	wantCalls := "unload " + legacyPath + "\nunload " + path + "\nload " + path + "\n"
	if err != nil || string(calls) != wantCalls {
		t.Fatal("calibration: actual Slack installer did not reach exactly the owned fake-manager calls")
	}
	t.Logf("C1/C3 installed artifact witness: actualHandler=true fakeManagerCalls=3 httpCalls=0 credentialArgument=%t credentialOccurrences=%d", observed.credentialArgument, observed.credentialOccurrences)
	if observed.credentialPresent {
		t.Fatal("C1: Slack installer persisted the synthetic webhook credential in service arguments or artifact")
	}
}
