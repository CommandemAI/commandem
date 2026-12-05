package main

// `commandem org` is the Mac client of the shared board (PREVIEW): it
// creates or joins an organization on a team server, admits and removes
// members, and publishes this Mac's project boards encrypted. Verbs are thin;
// the logic lives in internal/teamclient, internal/teamkeys and
// internal/teamboard. After one browser confirmation of this Mac's device,
// every request is device-signed; no token or cookie is kept on disk.

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/teamclient"
	"github.com/spf13/cobra"
)

// orgReadOnlyVerbs run inside an unattended agent run or a plugin; every
// other org verb changes membership, keys or what leaves this Mac and is
// refused there.
var orgReadOnlyVerbs = map[string]bool{"status": true, "ls": true, "board": true, "push": true, "pull": true}

func orgEnv(cmd *cobra.Command) *teamclient.Env {
	env := &teamclient.Env{Store: teamclient.NewStore(support.Dir())}
	env.Notice = func(msg string) { fmt.Fprintln(os.Stderr, msg) }
	noBrowser, _ := cmd.Flags().GetBool("no-browser")
	if !noBrowser && os.Getenv("COMMANDEM_ORG_NO_BROWSER") != "1" {
		env.Browser = openInBrowser
	}
	if v := os.Getenv("COMMANDEM_ORG_POLL"); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			env.Poll = d
		}
	}
	if orgTrustedRootsPEM != "" {
		// Only a test build (a build overlay replaces org_roots.go) gets here.
		pool, _ := x509.SystemCertPool()
		if pool == nil {
			pool = x509.NewCertPool()
		}
		pool.AppendCertsFromPEM([]byte(orgTrustedRootsPEM))
		env.HTTP = &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}}
	}
	if w, _ := cmd.Flags().GetDuration("wait"); w > 0 {
		env.Wait = w
	}
	return env
}

func orgFail(err error) int {
	fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
	return 1
}

func orgUsage(format string, a ...any) int {
	fmt.Fprintf(os.Stderr, "commandem: "+format+"\n", a...)
	return 2
}

func orgJSON(v any) int {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return orgFail(err)
	}
	return 0
}

func orgConfirm(cmd *cobra.Command, what string) bool {
	if yes, _ := cmd.Flags().GetBool("yes"); yes {
		return true
	}
	if jsonOut, _ := cmd.Flags().GetBool("json"); jsonOut {
		fmt.Fprintln(os.Stderr, "commandem: --json needs --yes for this verb")
		return false
	}
	fmt.Fprintf(os.Stderr, "%s Type yes to continue: ", what)
	line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	return strings.EqualFold(strings.TrimSpace(line), "yes")
}

func cmdOrg(cmd *cobra.Command, args []string) int {
	if len(args) == 0 {
		return orgUsage("usage: commandem org status|ls|enroll|create|join|admit|remove|rotate|rewrap|recover|share|unshare|spend|push|pull|board (see `commandem org --help`)")
	}
	verb, rest := args[0], args[1:]
	if !orgReadOnlyVerbs[verb] && (os.Getenv("COMMANDEM_AGENT_RUN") == "1" || os.Getenv("COMMANDEM_PLUGIN") == "1") {
		fmt.Fprintf(os.Stderr, "commandem: org %s changes membership, keys or what leaves this Mac; it is refused inside an unattended agent run or a plugin.\n", verb)
		return 1
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	env := orgEnv(cmd)
	jsonOut, _ := cmd.Flags().GetBool("json")
	str := func(name string) string { v, _ := cmd.Flags().GetString(name); return v }
	switch verb {
	case "status":
		return orgStatus(env, jsonOut)
	case "ls":
		views, err := env.Orgs()
		if err != nil {
			return orgFail(err)
		}
		if jsonOut {
			return orgJSON(teamclient.WorkspacesResult{Orgs: views})
		}
		if len(views) == 0 {
			fmt.Println("No organizations on this Mac. Create one with `commandem org create <name> --server <url> --email <you>`.")
		}
		for _, v := range views {
			printOrgLine(v)
		}
		return 0
	case "enroll":
		if len(rest) != 1 {
			return orgUsage("usage: commandem org enroll <server> --email <you>")
		}
		res, err := env.Enroll(ctx, rest[0], str("email"))
		if err != nil {
			return orgFail(err)
		}
		if jsonOut {
			return orgJSON(map[string]any{"device": map[string]any{"server": res.Server, "email": res.Email, "device": res.Device,
				"fingerprint": res.Fingerprint, "confirmed": res.Confirmed}})
		}
		fmt.Printf("This Mac's device is confirmed on %s as %s.\nDevice fingerprint: %s\nNext: read the fingerprint to the organization's owner over a channel the server does not control. They run `commandem org admit <org> %s --fingerprint <it>`; after that you run `commandem org join`.\n", res.Server, res.Email, res.Fingerprint, res.Email)
		return 0
	case "create":
		if len(rest) != 1 {
			return orgUsage("usage: commandem org create <name> --server <url> --email <you>")
		}
		return orgCreate(ctx, env, cmd, rest[0], jsonOut)
	case "join":
		if len(rest) != 1 {
			return orgUsage("usage: commandem org join <name> --server <url> --workspace <id> --root-fingerprint <fingerprint>")
		}
		w, err := env.Join(ctx, rest[0], str("server"), str("workspace"), str("root-fingerprint"))
		if err != nil {
			return orgFail(err)
		}
		if jsonOut {
			return orgJSON(teamclient.WorkspaceResult{Org: w.View()})
		}
		fmt.Printf("Joined %s. Run `commandem org pull %s` to read the shared board.\n", rest[0], rest[0])
		return 0
	case "admit":
		if len(rest) != 2 {
			return orgUsage("usage: commandem org admit <org> <email> --fingerprint <device fingerprint>")
		}
		res, err := env.Admit(ctx, rest[0], rest[1], str("fingerprint"))
		if err != nil {
			return orgFail(err)
		}
		if jsonOut {
			return orgJSON(map[string]any{"admit": map[string]any{"email": res.Email, "devices": res.Devices, "already": res.Already}})
		}
		fmt.Printf("Admitted %s (%d device). They can now join with:\n  commandem org join %s --server <server> --workspace <id> --root-fingerprint <root fingerprint>\nGive them the workspace id and root fingerprint from `commandem org status` over a channel the server does not control.\n", res.Email, len(res.Devices), rest[0])
		return 0
	case "remove":
		if len(rest) != 2 {
			return orgUsage("usage: commandem org remove <org> <email> [--yes] [--no-rotate]")
		}
		if !orgConfirm(cmd, fmt.Sprintf("Remove %s from %s? Their boards are kept, frozen and read-only.", rest[1], rest[0])) {
			fmt.Fprintln(os.Stderr, "commandem: not removed.")
			return 1
		}
		noRotate, _ := cmd.Flags().GetBool("no-rotate")
		res, err := env.RemoveAndRotate(ctx, rest[0], rest[1], !noRotate)
		if err != nil {
			return orgFail(err)
		}
		if jsonOut {
			return orgJSON(map[string]any{"remove": map[string]any{"email": res.Email, "devices": res.Devices, "frozen_boards": res.FrozenBoards,
				"freezes_pending": res.FreezesPending, "rotation_pending": res.RotationPending, "rotated": res.Rotated, "epoch": res.RotatedEpoch}})
		}
		fmt.Print(orgRemoveSummary(res, rest[0]))
		return 0
	case "rotate":
		if len(rest) != 1 {
			return orgUsage("usage: commandem org rotate <org> [--yes]")
		}
		if !orgConfirm(cmd, fmt.Sprintf("Start a new key epoch for %s? Remaining devices re-publish under it.", rest[0])) {
			fmt.Fprintln(os.Stderr, "commandem: not rotated.")
			return 1
		}
		res, err := env.Rotate(ctx, rest[0])
		if err != nil {
			return orgFail(err)
		}
		if jsonOut {
			return orgJSON(map[string]any{"rotate": map[string]any{"epoch": res.Epoch, "devices": res.Devices}})
		}
		fmt.Printf("Rotated %s to epoch %d for %d device(s).\n", rest[0], res.Epoch, res.Devices)
		return 0
	case "rewrap":
		if len(rest) != 1 {
			return orgUsage("usage: commandem org rewrap <org>")
		}
		res, err := env.Rewrap(ctx, rest[0])
		if err != nil {
			return orgFail(err)
		}
		if jsonOut {
			devs := res.Devices
			if devs == nil {
				devs = []string{}
			}
			recips := res.Recipients
			if recips == nil {
				recips = []teamclient.RewrapRecipient{}
			}
			out := make([]map[string]string, 0, len(recips))
			for _, r := range recips {
				out = append(out, map[string]string{"email": r.Email, "device": r.Device, "fingerprint": r.Fingerprint})
			}
			return orgJSON(map[string]any{"rewrap": map[string]any{"devices": devs, "recipients": out}})
		}
		if len(res.Devices) == 0 {
			fmt.Printf("No device of %s is waiting for the workspace key.\n", rest[0])
			return 0
		}
		for _, r := range res.Recipients {
			fmt.Printf("  %s  device %s  fingerprint %s\n", r.Email, r.Device, r.Fingerprint)
		}
		fmt.Printf("Wrapped the workspace key for %d device(s). Each one runs `commandem org pull %s` to read the shared board.\n", len(res.Devices), rest[0])
		return 0
	case "recover":
		if len(rest) != 1 {
			return orgUsage("usage: commandem org recover <name> --server <url> --workspace <id> --code-stdin")
		}
		return orgRecover(ctx, env, cmd, rest[0], jsonOut)
	case "share", "unshare", "spend":
		return orgShareVerbs(ctx, env, cmd, verb, rest, jsonOut)
	case "push":
		return orgPush(ctx, env, cmd, rest, jsonOut)
	case "pull":
		if len(rest) != 1 {
			return orgUsage("usage: commandem org pull <org>")
		}
		res, err := env.Pull(ctx, rest[0])
		if err != nil {
			return orgFail(err)
		}
		if jsonOut {
			notes := res.Notes
			if notes == nil {
				notes = []string{}
			}
			return orgJSON(map[string]any{"org": res.View, "boards": res.Boards, "notes": notes})
		}
		fmt.Printf("Pulled %d board(s) for %s.\n", len(res.Boards), rest[0])
		for _, n := range res.Notes {
			fmt.Fprintf(os.Stderr, "commandem: note: %s\n", n)
		}
		return 0
	case "board":
		if len(rest) != 1 {
			return orgUsage("usage: commandem org board <org>")
		}
		view, boards, err := env.CachedBoards(rest[0])
		if err != nil {
			return orgFail(err)
		}
		if jsonOut {
			if boards == nil {
				boards = []teamclient.BoardView{}
			}
			return orgJSON(map[string]any{"org": view, "boards": boards})
		}
		printOrgLine(view)
		for _, b := range boards {
			state := ""
			if b.FrozenAt != "" {
				state = " (frozen)"
			}
			fmt.Printf("  %s  seq %d  %d mission(s)%s\n", b.Subject, b.Seq, len(b.Board.Missions), state)
		}
		return 0
	}
	return orgUsage("unknown org verb %q (status|ls|enroll|create|join|admit|remove|rotate|rewrap|recover|share|unshare|spend|push|pull|board)", verb)
}

func printOrgLine(v teamclient.WorkspaceView) {
	fmt.Printf("%s  %s  workspace %s  root %s\n", v.Label, v.Role, v.Workspace, v.Fingerprint)
	if v.RotationPendingSince != "" {
		fmt.Printf("  rotation pending since %s\n", v.RotationPendingSince)
	}
}

func orgStatus(env *teamclient.Env, jsonOut bool) int {
	cfg, err := env.Store.LoadConfig()
	if err != nil {
		return orgFail(err)
	}
	views, err := env.Orgs()
	if err != nil {
		return orgFail(err)
	}
	type serverRow struct {
		Server    string `json:"server"`
		Email     string `json:"email"`
		Confirmed bool   `json:"confirmed"`
	}
	servers := []serverRow{}
	for _, s := range sortedOrgKeys(cfg.Servers) {
		e := cfg.Servers[s]
		servers = append(servers, serverRow{s, e.Email, e.ConfirmedAt != ""})
	}
	dev := map[string]string{}
	if d, _, err := env.Store.Device(false); err == nil {
		dev["device"] = d.ID()
		dev["fingerprint"] = d.Public().Fingerprint()
	}
	if jsonOut {
		return orgJSON(map[string]any{"device": dev, "servers": servers, "orgs": views})
	}
	if dev["device"] == "" {
		fmt.Println("This Mac has no org device yet. `commandem org enroll <server> --email <you>` makes one.")
	} else {
		fmt.Printf("Device %s\nFingerprint %s\n", dev["device"], dev["fingerprint"])
	}
	for _, s := range servers {
		state := "waiting for the browser confirmation"
		if s.Confirmed {
			state = "confirmed"
		}
		fmt.Printf("Server %s as %s: %s\n", s.Server, s.Email, state)
	}
	for _, v := range views {
		printOrgLine(v)
	}
	return 0
}

func sortedOrgKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

func orgServerArg(env *teamclient.Env, cmd *cobra.Command) (string, error) {
	if s, _ := cmd.Flags().GetString("server"); s != "" {
		return s, nil
	}
	cfg, err := env.Store.LoadConfig()
	if err != nil {
		return "", err
	}
	if len(cfg.Servers) == 1 {
		for s := range cfg.Servers {
			return s, nil
		}
	}
	return "", errors.New("pass --server <url> (the team server address)")
}

func orgCreate(ctx context.Context, env *teamclient.Env, cmd *cobra.Command, name string, jsonOut bool) int {
	server, err := orgServerArg(env, cmd)
	if err != nil {
		return orgFail(err)
	}
	email, _ := cmd.Flags().GetString("email")
	if email == "" {
		if cfg, err := env.Store.LoadConfig(); err == nil {
			if s, ok := cfg.Servers[strings.TrimRight(server, "/")]; ok {
				email = s.Email
			}
		}
	}
	recFile, _ := cmd.Flags().GetString("recovery-file")
	consent, _ := cmd.Flags().GetBool("show-recovery-code")
	interactive := stdinIsInteractive() && isTerminal(os.Stdout)
	if recFile != "" && consent {
		return orgUsage("pass --recovery-file or --show-recovery-code, not both")
	}
	if recFile == "" && !consent {
		if !interactive || jsonOut {
			fmt.Fprintf(os.Stderr, "commandem: %s\n", recoveryRefusal)
			return 2
		}
		fmt.Fprint(os.Stderr, "The recovery code will be shown once on this screen. Type show to allow that (anything else cancels and creates nothing): ")
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		if !strings.EqualFold(strings.TrimSpace(line), "show") {
			fmt.Fprintf(os.Stderr, "commandem: %s\n", recoveryRefusal)
			return 2
		}
		consent = true
	}
	var reserved *os.File
	if recFile != "" {
		f, err := reserveRecoveryFile(recFile)
		if err != nil {
			return orgFail(err)
		}
		reserved = f
	}
	res, err := env.Create(ctx, name, server, email)
	if err != nil {
		if reserved != nil {
			reserved.Close()
			os.Remove(recFile)
		}
		return orgFail(err)
	}
	view := teamclient.WorkspaceView{SchemaVersion: 1, Workspace: res.Workspace, Server: res.Server,
		Label: res.Label, Role: "owner", Fingerprint: res.Fingerprint}
	if reserved != nil {
		if err := fillRecoveryFile(reserved, res.RecoveryCode); err != nil {
			return orgFail(errors.New(recoveryStorageFailed(res.Workspace, err)))
		}
	}
	if jsonOut {
		out := map[string]any{"org": view}
		if recFile != "" {
			out["recovery_file"] = recFile
		} else {
			out["recovery_code"] = res.RecoveryCode // explicit consent: stdout, once
		}
		return orgJSON(out)
	}
	fmt.Printf("Created %s on %s.\nWorkspace id:     %s\nRoot fingerprint: %s\n\n", res.Label, res.Server, res.Workspace, res.Fingerprint)
	switch {
	case recFile != "":
		fmt.Printf("Recovery code written to %s (mode 0600).\n%s\nMove it into a password manager, then delete the file.\n", recFile, recoveryAdvice)
	case interactive:
		if !showRecoveryOnce(os.Stdout, bufio.NewReader(os.Stdin), res.RecoveryCode) {
			fmt.Fprintln(os.Stderr, "commandem: the recovery code was shown but not confirmed as stored; it cannot be shown again.")
			return 1
		}
		fmt.Println("Recovery code cleared from the screen.")
	default:
		fmt.Printf("Recovery code (shown once):\n\n  %s\n\n%s\n", res.RecoveryCode, recoveryAdvice)
	}
	return 0
}

func orgRecover(ctx context.Context, env *teamclient.Env, cmd *cobra.Command, name string, jsonOut bool) int {
	server, err := orgServerArg(env, cmd)
	if err != nil {
		return orgFail(err)
	}
	ws, _ := cmd.Flags().GetString("workspace")
	code := ""
	if stdin, _ := cmd.Flags().GetBool("code-stdin"); stdin {
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		code = strings.TrimSpace(line)
	}
	res, err := env.Recover(ctx, name, server, ws, code)
	if err != nil {
		return orgFail(err)
	}
	if jsonOut {
		return orgJSON(map[string]any{"org": teamclient.WorkspaceView{SchemaVersion: 1, Workspace: res.Workspace, Server: server, Label: res.Label,
			Role: "owner", Fingerprint: res.Fingerprint}, "key_pending": res.KeyPending})
	}
	fmt.Printf("Recovered the root key for %s on this Mac.\n", name)
	if res.KeyPending {
		fmt.Printf("This Mac does not hold the workspace key yet: a member device that holds it must run `commandem org rewrap %s`, then run `commandem org pull %s` here. Admit, remove and rotate refuse until then.\n", name, name)
	}
	return 0
}

// orgRemoveSummary is what `org remove` prints. A skipped rotation is a
// warning: until a new key epoch starts, the removed member's device can
// still read whatever is published under the current key.
func orgRemoveSummary(res *teamclient.RemoveResult, org string) string {
	if res.Rotated {
		return fmt.Sprintf("Removed %s and rotated %s to key epoch %d. Nothing published from now on is readable to them.\n", res.Email, org, res.RotatedEpoch)
	}
	return fmt.Sprintf("Removed %s.\nWarning: the key was not rotated (--no-rotate). Until you run `commandem org rotate %s`, their device can still read what is published under the current key.\n", res.Email, org)
}
