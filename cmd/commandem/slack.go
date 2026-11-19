package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/launchd"
	"github.com/CommandemAI/commandem/internal/provider"
	"github.com/CommandemAI/commandem/internal/snapshot"
	"github.com/CommandemAI/commandem/internal/support"
)

// cmdSlack posts attention-bucket state changes to a Slack channel via
// Incoming Webhook. One-shot by default; --watch runs a continuous
// polling loop (same pattern as notify.go). --install/--uninstall
// manage a launchd agent for persistent delivery.
func cmdSlack(cmd *cobra.Command, _ []string) int {
	webhookURL, _ := cmd.Flags().GetString("webhook-url")
	webhookFile, _ := cmd.Flags().GetString("webhook-file")
	watch, _ := cmd.Flags().GetBool("watch")
	intervalStr, _ := cmd.Flags().GetString("interval")
	install, _ := cmd.Flags().GetBool("install")
	uninstall, _ := cmd.Flags().GetBool("uninstall")
	test, _ := cmd.Flags().GetBool("test")

	interval, err := time.ParseDuration(intervalStr)
	if err != nil {
		interval = 30 * time.Second
	}
	if interval < 5*time.Second {
		interval = 5 * time.Second
	}

	if uninstall {
		if err := launchd.SlackUninstall(); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: slack launchd uninstall failed: %v\n", err)
			return 1
		}
		fmt.Println("commandem: slack launchd agent removed.")
		return 0
	}

	url, err := resolveSlackWebhookURL(webhookURL, webhookFile)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 2
	}
	if url == "" {
		fmt.Fprintln(os.Stderr,
			"commandem: a Slack webhook is required: --webhook-url, --webhook-file, "+
				"COMMANDEM_SLACK_WEBHOOK_URL, or `commandem prefs slack_webhook_url <https URL>`.")
		return 2
	}

	if install {
		bin, err := os.Executable()
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: cannot resolve own path: %v\n", err)
			return 1
		}
		extra, secretPath, err := slackInstallArgs(url, webhookFile, interval)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		if err := launchd.SlackInstall(bin, extra); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: slack launchd install failed: %v\n", err)
			return 1
		}
		plist, _ := launchd.SlackPlistPath()
		fmt.Printf("commandem: slack launchd agent installed (%s).\n", plist)
		fmt.Printf("commandem: the agent reads the webhook URL from %s; the URL is not in the agent definition.\n", secretPath)
		fmt.Println("commandem: it starts at login and restarts if it exits.")
		fmt.Println("commandem: undo with `commandem slack --uninstall`.")
		return 0
	}

	if test {
		if err := slackPost(url, "Commandem: test notification"); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: test message failed: %v\n", err)
			return 1
		}
		fmt.Println("commandem: test message sent successfully.")
		return 0
	}

	if watch {
		sender := func(project, reason string) error {
			msg := slackFormatMessage(project, reason)
			return slackPost(url, msg)
		}
		return runNotifyLoop(interval, snapshot.Fetch, sender, "slack")
	}

	// One-shot: post current attention bucket.
	ctx := context.Background()
	snap, err := snapshot.Fetch(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	state, _ := loadState()
	if state == nil {
		state = &State{Acked: map[string]AckEntry{}, Snoozed: map[string]SnoozeEntry{}}
	}
	attn := attentionSet(snap.Projects, state, time.Now())
	if len(attn) == 0 {
		fmt.Println("commandem: no projects in attention bucket. Nothing posted.")
		return 0
	}
	projects := projectMap(snap.Projects)
	var lines []string
	for name := range attn {
		reason := notifyReason(projects, name)
		lines = append(lines, fmt.Sprintf("  %s: %s", name, reason))
	}
	msg := fmt.Sprintf("Commandem: %d project(s) need attention:\n%s",
		len(attn), strings.Join(lines, "\n"))
	if err := slackPost(url, msg); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: slack post failed: %v\n", err)
		return 1
	}
	fmt.Printf("commandem: posted %d attention item(s) to Slack.\n", len(attn))
	return 0
}

// slackInstallArgs builds the installed job's arguments. The webhook URL is a
// bearer secret, and the plist / systemd unit is a 0644 file whose argv also
// shows in `ps`, so the job gets only a FILE PATH: the caller's own
// --webhook-file when given, else the URL written to the support dir's 0600
// secret file. Returns the args and that path.
func slackInstallArgs(url, webhookFile string, interval time.Duration) ([]string, string, error) {
	var path string
	if webhookFile != "" {
		abs, err := filepath.Abs(webhookFile)
		if err != nil {
			return nil, "", fmt.Errorf("resolve --webhook-file: %w", err)
		}
		path = abs
	} else {
		written, err := support.WriteSlackWebhookSecret(url)
		if err != nil {
			return nil, "", err
		}
		path = written
	}
	return []string{"--webhook-file", path, "--watch", "--interval", interval.String()}, path, nil
}

// resolveSlackWebhookURL returns the webhook URL from, in order:
// --webhook-url, --webhook-file, COMMANDEM_SLACK_WEBHOOK_URL, then the
// slack_webhook_url preference (a file:/keychain: reference). "" with a nil
// error means nothing is configured. Every source must yield an https URL,
// and no error message echoes the URL.
func resolveSlackWebhookURL(flagValue, fileFlag string) (string, error) {
	var raw string
	switch {
	case flagValue != "":
		raw = strings.TrimSpace(flagValue)
	case fileFlag != "":
		return support.ReadSlackWebhookFile(fileFlag)
	case os.Getenv("COMMANDEM_SLACK_WEBHOOK_URL") != "":
		raw = strings.TrimSpace(os.Getenv("COMMANDEM_SLACK_WEBHOOK_URL"))
	default:
		prefs, err := support.LoadPreferences()
		if err != nil || prefs.SlackWebhookURL == "" {
			return "", nil
		}
		return resolveSlackWebhookRef(prefs.SlackWebhookURL)
	}
	if err := support.ValidateSlackWebhookURL(raw); err != nil {
		return "", err
	}
	return raw, nil
}

// resolveSlackWebhookRef dereferences the slack_webhook_url preference.
func resolveSlackWebhookRef(ref string) (string, error) {
	if err := support.ValidateSecretRef("slack_webhook_url", ref); err != nil {
		return "", err
	}
	if path, ok := strings.CutPrefix(ref, "file:"); ok {
		return support.ReadSlackWebhookFile(path)
	}
	// keychain:<item>, read at request time by the provider registry's
	// credential resolver (never persisted; its errors never carry the secret).
	raw, err := provider.Credential(provider.Profile{CredentialRef: ref})
	if err != nil {
		return "", fmt.Errorf("slack_webhook_url: %w", err)
	}
	raw = strings.TrimSpace(raw)
	if err := support.ValidateSlackWebhookURL(raw); err != nil {
		return "", fmt.Errorf("slack_webhook_url: %w", err)
	}
	return raw, nil
}

// slackFormatMessage builds the Slack message text for an attention
// enter event.
func slackFormatMessage(projectName, reason string) string {
	return fmt.Sprintf("Commandem: %s needs attention (%s)", projectName, reason)
}

// slackPost sends a text message to a Slack Incoming Webhook URL.
// The payload is a simple JSON text field; no blocks for the MVP.
func slackPost(webhookURL, text string) error {
	body := fmt.Sprintf(`{"text":%q}`, text)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, webhookURL,
		strings.NewReader(body))
	if err != nil {
		return fmt.Errorf("build slack request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("slack webhook request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("slack webhook returned HTTP %d", resp.StatusCode)
	}
	return nil
}
