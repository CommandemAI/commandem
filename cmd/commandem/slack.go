package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/example-org/private-repo/internal/launchd"
	"github.com/example-org/private-repo/internal/snapshot"
)

// cmdSlack posts attention-bucket state changes to a Slack channel via
// Incoming Webhook. One-shot by default; --watch runs a continuous
// polling loop (same pattern as notify.go). --install/--uninstall
// manage a launchd agent for persistent delivery.
func cmdSlack(cmd *cobra.Command, _ []string) int {
	webhookURL, _ := cmd.Flags().GetString("webhook-url")
	watch, _ := cmd.Flags().GetBool("watch")
	intervalStr, _ := cmd.Flags().GetString("interval")
	install, _ := cmd.Flags().GetBool("install")
	uninstall, _ := cmd.Flags().GetBool("uninstall")
	test, _ := cmd.Flags().GetBool("test")

	interval, err := time.ParseDuration(intervalStr)
	if err != nil {
		interval = 30 * time.Second
	}

	url := resolveSlackWebhookURL(webhookURL)
	if url == "" && !uninstall {
		fmt.Fprintln(os.Stderr,
			"commandem: --webhook-url is required (or set via `polaris prefs set slack_webhook_url <URL>`).")
		return 2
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
	if install {
		bin, err := os.Executable()
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: cannot resolve own path: %v\n", err)
			return 1
		}
		extra := []string{"--webhook-url", url, "--watch", "--interval", interval.String()}
		if err := launchd.SlackInstall(bin, extra); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: slack launchd install failed: %v\n", err)
			return 1
		}
		plist, _ := launchd.SlackPlistPath()
		fmt.Printf("commandem: slack launchd agent installed (%s).\n", plist)
		fmt.Println("commandem: it starts at login and restarts if it exits.")
		fmt.Println("commandem: undo with `polaris slack --uninstall`.")
		return 0
	}

	if test {
		if err := slackPost(url, "Polaris: test notification"); err != nil {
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
		return runNotifyLoop(interval, snapshot.Fetch, sender)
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
	msg := fmt.Sprintf("Polaris: %d project(s) need attention:\n%s",
		len(attn), strings.Join(lines, "\n"))
	if err := slackPost(url, msg); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: slack post failed: %v\n", err)
		return 1
	}
	fmt.Printf("commandem: posted %d attention item(s) to Slack.\n", len(attn))
	return 0
}

// resolveSlackWebhookURL returns the webhook URL from the flag or from
// preferences. Flag takes precedence.
func resolveSlackWebhookURL(flagValue string) string {
	if flagValue != "" {
		return flagValue
	}
	return os.Getenv("POLARIS_SLACK_WEBHOOK_URL")
}

// slackFormatMessage builds the Slack message text for an attention
// enter event.
func slackFormatMessage(projectName, reason string) string {
	return fmt.Sprintf("Polaris: %s needs attention (%s)", projectName, reason)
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
