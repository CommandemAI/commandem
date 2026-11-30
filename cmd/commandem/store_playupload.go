package main

import (
	"bufio"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/playstore"
	"github.com/CommandemAI/commandem/internal/store"
)

// playKeychainService is the macOS Keychain generic-password service that
// holds the Play service-account key (the minified JSON as the password,
// account "default"). Store it with:
//
//	security add-generic-password -s commandem-play-service-account -a default -U -w "$(jq -c . key.json)"
const (
	playKeychainService = "commandem-play-service-account"
	playKeychainAccount = "default"
	playAPIBaseEnv      = "COMMANDEM_PLAY_API_BASE" // test seam: points the API (not the token URI) at a fake
)

type playUploadOpts struct {
	ManifestArg string
	SourceDir   string
	Package     string
	KeyFile     string
	Service     string
	Execute     bool
	Yes         bool
	JSON        bool
	ReceiptDir  string
}

func storePlayUpload(cmd *cobra.Command, args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: store play-upload <manifest.json|capture-dir> [--package ID] [--source DIR] [--key-file F] [--execute]")
		return 2
	}
	o := playUploadOpts{ManifestArg: args[0], ReceiptDir: filepath.Join(storeAssetsRoot(), "receipts")}
	o.SourceDir, _ = cmd.Flags().GetString("source")
	o.Package, _ = cmd.Flags().GetString("package")
	o.KeyFile, _ = cmd.Flags().GetString("key-file")
	o.Service, _ = cmd.Flags().GetString("keychain-service")
	o.Execute, _ = cmd.Flags().GetBool("execute")
	o.Yes, _ = cmd.Flags().GetBool("yes")
	o.JSON, _ = cmd.Flags().GetBool("json")
	return runPlayUpload(o, os.Stdin, os.Stdout, os.Stderr)
}

// readPlayKey loads the service account from a 0600 file or the Keychain.
func readPlayKey(o playUploadOpts) (playstore.ServiceAccount, error) {
	if o.KeyFile != "" {
		return playstore.LoadServiceAccountFile(o.KeyFile)
	}
	svc := o.Service
	if svc == "" {
		svc = playKeychainService
	}
	out, err := exec.Command("security", "find-generic-password", "-s", svc, "-a", playKeychainAccount, "-w").Output()
	if err != nil {
		return playstore.ServiceAccount{}, fmt.Errorf("no Play service-account key: pass --key-file (mode 0600) or store it in the Keychain as service %q account %q (see store_playupload.go)", svc, playKeychainAccount)
	}
	s := strings.TrimSpace(string(out))
	// `security -w` hex-encodes a password that contains newlines.
	if b, derr := hex.DecodeString(s); derr == nil && len(b) > 0 && b[0] == '{' {
		s = string(b)
	}
	return playstore.ParseServiceAccount([]byte(s))
}

func resolveSourceDir(dir string) string {
	if dir != "" {
		return dir
	}
	if top, err := exec.Command("git", "rev-parse", "--show-toplevel").Output(); err == nil {
		return filepath.Join(strings.TrimSpace(string(top)), "store", "play")
	}
	return filepath.Join("store", "play")
}

type playReceipt struct {
	Schema         int                `json:"schema"`
	At             string             `json:"at"`
	Package        string             `json:"package"`
	EditID         string             `json:"edit_id"`
	ManifestPath   string             `json:"manifest"`
	ManifestSHA256 string             `json:"manifest_sha256"`
	Changes        []playstore.Change `json:"changes"`
}

func runPlayUpload(o playUploadOpts, stdin io.Reader, stdout, stderr io.Writer) int {
	fail := func(err error) int {
		fmt.Fprintf(stderr, "commandem: %v\n", err)
		return 1
	}
	if o.Execute && (os.Getenv("COMMANDEM_AGENT_RUN") == "1" || os.Getenv("COMMANDEM_PLUGIN") == "1") {
		fmt.Fprintln(stderr, "commandem: store play-upload --execute is refused inside an unattended agent run or a plugin: it changes the public store listing, which only the owner approves. Run it yourself.")
		return 1
	}
	mp := o.ManifestArg
	if st, err := os.Stat(mp); err == nil && st.IsDir() {
		mp = filepath.Join(mp, "manifest.json")
	}
	src, err := playstore.LoadSource(resolveSourceDir(o.SourceDir))
	if err != nil {
		return fail(err)
	}
	if o.Package != "" {
		src.Package = o.Package
	}
	local, err := playstore.CollectLocal(src, mp)
	if err != nil {
		return fail(err)
	}
	sa, err := readPlayKey(o)
	if err != nil {
		return fail(err)
	}
	c := playstore.NewClient(sa, src.Package, &http.Client{Timeout: 5 * time.Minute})
	if base := os.Getenv(playAPIBaseEnv); base != "" {
		c.BaseURL, c.UploadURL = base, base
	}
	opts := playstore.SyncOptions{Execute: o.Execute}
	if o.Execute {
		opts.Confirm = func(p playstore.Plan) bool {
			if o.Yes {
				return true
			}
			printPlayPlan(stderr, p, true)
			fmt.Fprintf(stderr, "Push %d change(s) to the PUBLIC Play listing for %s? [y/N] ", p.Pending(), p.Package)
			line, _ := bufio.NewReader(stdin).ReadString('\n')
			a := strings.ToLower(strings.TrimSpace(line))
			return a == "y" || a == "yes"
		}
	}
	plan, err := playstore.Sync(context.Background(), c, src, local, opts)
	if err != nil {
		return fail(err)
	}
	receipt := ""
	if plan.Committed {
		receipt = filepath.Join(o.ReceiptDir, "play-upload-"+time.Now().UTC().Format("20060102T150405Z")+".json")
		b, _ := json.MarshalIndent(playReceipt{Schema: 1, At: time.Now().UTC().Format(time.RFC3339), Package: plan.Package,
			EditID: plan.EditID, ManifestPath: mp, ManifestSHA256: local.ManifestSHA256, Changes: plan.Changes}, "", "  ")
		if err := os.MkdirAll(o.ReceiptDir, 0o700); err != nil {
			return fail(err)
		}
		if err := store.WriteAtomic(receipt, append(b, '\n'), 0o600); err != nil {
			return fail(err)
		}
	}
	if o.JSON {
		view := map[string]any{"package": plan.Package, "dry_run": !o.Execute, "executed": plan.Executed,
			"committed": plan.Committed, "pending": plan.Pending(), "changes": plan.Changes, "manual_checklist": plan.Manual,
			"api_reference": "https://developers.google.com/android-publisher/api-ref/rest/v3/edits"}
		if plan.Committed {
			view["edit_id"], view["receipt"] = plan.EditID, receipt
		}
		b, _ := json.MarshalIndent(map[string]any{"play_upload": view}, "", "  ")
		fmt.Fprintln(stdout, string(b))
		return 0
	}
	printPlayPlan(stdout, plan, false)
	switch {
	case plan.Committed:
		fmt.Fprintf(stdout, "committed edit %s; receipt %s\n", plan.EditID, receipt)
	case o.Execute:
		fmt.Fprintln(stdout, "nothing to push: Play already matches the checked-in listing")
	default:
		fmt.Fprintf(stdout, "dry run, nothing changed on Play: pass --execute to push %d change(s)\n", plan.Pending())
	}
	return 0
}

func printPlayPlan(w io.Writer, p playstore.Plan, forConfirm bool) {
	fmt.Fprintf(w, "Play listing for %s\n", p.Package)
	for _, c := range p.Changes {
		fmt.Fprintf(w, "  %-9s %-34s %-9s %s\n", c.Area, c.Target, c.Status, c.Summary)
	}
	if forConfirm {
		return
	}
	fmt.Fprintln(w, "Manual checklist (the Publishing API cannot set these; do them in Play Console):")
	for _, m := range p.Manual {
		fmt.Fprintf(w, "  [ ] %s\n      %s\n", m.Item, m.Why)
	}
	fmt.Fprintln(w, "  source: https://developers.google.com/android-publisher/api-ref/rest/v3/edits and .../AppImageType")
}
