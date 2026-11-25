package main

// `commandem link` -- account device linking, the Mac's local side.
//
// With the optional Commandem account, a phone signed in to the same account
// can ask this Mac to link it with no code: the phone presents a short
// signed assertion from the account service and proves it holds its device
// key, and the Mac shows ONE confirm card. This verb is how the app (and a
// terminal) reads that setting and answers the card. The Mac stays the
// authority: linking is a local setting that is off by default, code pairing
// is unchanged, and nothing here sends policy, rules or approvals anywhere.
// Logic lives in internal/devicelink; this file only maps flags to it.
//
//	commandem link [status] [--json]
//	commandem link pending [--json]
//	commandem link allow <request id> [--scope read|dispatch] [--json]
//	commandem link deny <request id> [--json]
//	commandem link config [--enable|--disable] [--service-url U --account-id A --mac-device-id D | --sign-out]
//	commandem link keygen --account-id A [--name N] [--role mac|phone] [--json]

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/devicelink"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

const linkKeyFile = "account-link-key"

func newLinker() *devicelink.Linker {
	return &devicelink.Linker{Path: func(n string) string { return support.Path(n) }, Keys: devicelink.HTTPKeys(devicelink.StrictClient(), time.Now)}
}

func linkFail(format string, a ...any) int {
	fmt.Fprintf(os.Stderr, "commandem: "+format+"\n", a...)
	return 1
}

func linkPrint(jsonOut bool, key string, value any, text string) int {
	if jsonOut {
		b, _ := json.MarshalIndent(map[string]any{key: value}, "", "  ")
		fmt.Println(string(b))
		return 0
	}
	fmt.Println(text)
	return 0
}

func cmdLink(cmd *cobra.Command, args []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	action := "status"
	if len(args) > 0 {
		action, args = args[0], args[1:]
	}
	l := newLinker()
	if support.Path("x") == "" {
		return linkFail("no support directory")
	}
	switch action {
	case "status":
		cfg := l.LoadConfig()
		return linkPrint(jsonOut, "link", map[string]any{"schema_version": devicelink.Schema, "enabled": cfg.Enabled,
			"signed_in": cfg.SignedIn(), "service_url": cfg.ServiceURL, "account_id": cfg.AccountID, "mac_device_id": cfg.MacDeviceID},
			fmt.Sprintf("account linking: enabled=%v signed-in=%v", cfg.Enabled, cfg.SignedIn()))
	case "pending":
		out := []map[string]any{}
		for _, r := range l.Pending() {
			out = append(out, map[string]any{"id": r.ID, "name": r.Name, "fingerprint": r.Fingerprint, "thumbprint": r.Thumbprint, "name_altered": r.NameAltered,
				"created_at": time.Unix(r.CreatedAt, 0).UTC().Format(time.RFC3339), "expires_in_seconds": int((5*time.Minute - time.Since(time.Unix(r.CreatedAt, 0))).Seconds())})
		}
		text := fmt.Sprintf("%d link request(s) waiting", len(out))
		for _, r := range out {
			text += fmt.Sprintf("\n  %s  %s  key %s", r["id"], r["name"], r["fingerprint"])
		}
		return linkPrint(jsonOut, "requests", out, text)
	case "allow", "deny":
		if refuseUnattended("link " + action) {
			return 2
		}
		if len(args) != 1 {
			return linkFail("link %s needs one request id (see `commandem link pending`)", action)
		}
		scope, _ := cmd.Flags().GetString("scope")
		r, err := l.Decide(args[0], action == "allow", scope)
		if err != nil {
			return linkFail("%v", err)
		}
		return linkPrint(jsonOut, "request", map[string]any{"id": r.ID, "name": r.Name, "status": r.Status, "scope": r.Scope, "fingerprint": r.Fingerprint},
			fmt.Sprintf("%s: %s (%s)", r.Status, r.Name, r.Fingerprint))
	case "config":
		if refuseUnattended("link config") {
			return 2
		}
		cfg := l.LoadConfig()
		on, off := linkFlag(cmd, "enable"), linkFlag(cmd, "disable")
		if on && off {
			return linkFail("--enable and --disable are exclusive")
		}
		if on || off {
			cfg.Enabled = on
		}
		if linkFlag(cmd, "sign-out") {
			cfg.ServiceURL, cfg.AccountID, cfg.MacDeviceID = "", "", ""
		}
		for flag, dst := range map[string]*string{"service-url": &cfg.ServiceURL, "account-id": &cfg.AccountID, "mac-device-id": &cfg.MacDeviceID} {
			if v, _ := cmd.Flags().GetString(flag); v != "" {
				*dst = v
			}
		}
		if err := l.SaveConfig(cfg); err != nil {
			return linkFail("%v", err)
		}
		return linkPrint(jsonOut, "link", map[string]any{"schema_version": devicelink.Schema, "enabled": cfg.Enabled, "signed_in": cfg.SignedIn()},
			fmt.Sprintf("account linking: enabled=%v signed-in=%v", cfg.Enabled, cfg.SignedIn()))
	case "keygen":
		if refuseUnattended("link keygen") {
			return 2
		}
		accountID, _ := cmd.Flags().GetString("account-id")
		name, _ := cmd.Flags().GetString("name")
		role, _ := cmd.Flags().GetString("role")
		if accountID == "" {
			return linkFail("link keygen needs --account-id")
		}
		if role == "" {
			role = devicelink.RoleMac
		}
		if name == "" {
			name, _ = os.Hostname()
		}
		name, err := devicelink.CleanName(name)
		if err != nil {
			return linkFail("%v", err)
		}
		priv, err := loadOrMakeLinkKey()
		if err != nil {
			return linkFail("%v", err)
		}
		enc := base64.RawURLEncoding
		pub := priv.Public().(ed25519.PublicKey)
		proof := ed25519.Sign(priv, devicelink.RegisterMessage(accountID, role, name))
		return linkPrint(jsonOut, "key", map[string]any{"schema_version": devicelink.Schema, "role": role, "name": name,
			"public_key": enc.EncodeToString(pub), "proof": enc.EncodeToString(proof), "thumbprint": devicelink.Thumbprint(pub)},
			"key "+devicelink.Fingerprint(devicelink.Thumbprint(pub)))
	}
	return linkFail("unknown link action %q (status, pending, allow, deny, config, keygen)", action)
}

func linkFlag(cmd *cobra.Command, name string) bool { v, _ := cmd.Flags().GetBool(name); return v }

// refuseUnattended refuses verbs that change who may reach this Mac when run
// inside an unattended agent or a plugin.
func refuseUnattended(verb string) bool {
	if os.Getenv("COMMANDEM_AGENT_RUN") == "1" || os.Getenv("COMMANDEM_PLUGIN") == "1" {
		fmt.Fprintf(os.Stderr, "commandem: %s changes who can reach this Mac and is refused inside an unattended agent run or a plugin\n", verb)
		return true
	}
	return false
}

// loadOrMakeLinkKey returns this Mac's account-link key, creating it on
// first use. It identifies the Mac to the account service; it never leaves
// this support directory.
func loadOrMakeLinkKey() (ed25519.PrivateKey, error) {
	path := support.Path(linkKeyFile)
	if data, err := os.ReadFile(path); err == nil {
		if raw, derr := base64.RawURLEncoding.DecodeString(string(data)); derr == nil && len(raw) == ed25519.SeedSize {
			return ed25519.NewKeyFromSeed(raw), nil
		}
		return nil, fmt.Errorf("%s is not a valid key; move it away to make a new one", path)
	}
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	if err := store.WriteAtomic(path, []byte(base64.RawURLEncoding.EncodeToString(priv.Seed())), 0o600); err != nil {
		return nil, err
	}
	return priv, nil
}
