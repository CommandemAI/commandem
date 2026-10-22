package main

import (
	"errors"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/privacygate"
	"github.com/spf13/cobra"
)

var errChatPrivacyOverrideEntry = errors.New("project privacy override requires explicit owner start and chat-v1 on local stdio")

func validateChatPrivacyOverrideEntry(cmd *cobra.Command) error {
	enabled, _ := cmd.Flags().GetBool("authorize-project-privacy")
	client, _ := cmd.Flags().GetString("privacy-override-client")
	if !enabled && client == "" {
		return nil
	}
	mode, _ := cmd.Flags().GetString("transport")
	attach, _ := cmd.Flags().GetBool("transport-attach")
	if !enabled || client != privacygate.OverrideClientV1 || attach || mode != "stdio" {
		return errChatPrivacyOverrideEntry
	}
	return nil
}

// This is the sole production capture call: cmdChat invokes it once after
// resolving the retained project/workbench and selected Profile. Generic/HTTP,
// attachment and reconnect paths never call it. There is no enabling env var.
func captureChatPrivacyAuthorization(cmd *cobra.Command, provider string, opts agents.ChatOpts) (*privacygate.OverrideAuthorization, error) {
	if err := validateChatPrivacyOverrideEntry(cmd); err != nil {
		return nil, err
	}
	enabled, _ := cmd.Flags().GetBool("authorize-project-privacy")
	if !enabled {
		return nil, nil
	}
	client, _ := cmd.Flags().GetString("privacy-override-client")
	return privacygate.CaptureProjectOverride(privacygate.Request{Project: opts.Project, WorkingDir: opts.WorkingDir, Provider: provider, Account: opts.Account, PrivacyMode: opts.PrivacyMode, ProfileHome: opts.PrivacyProfileHome, RuntimeHome: opts.AgentHome, Unattended: opts.Unattended, OpaqueWorkspace: provider != "local"}, privacygate.OverrideCapture{ExplicitOwnerStart: true, Client: client})
}
