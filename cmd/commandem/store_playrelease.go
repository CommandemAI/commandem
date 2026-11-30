package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/playstore"
	"github.com/CommandemAI/commandem/internal/store"
)

type playReleaseOpts struct {
	Bundle     string
	Package    string
	SourceDir  string
	Track      string
	Notes      string
	NotesFile  string
	KeyFile    string
	Service    string
	Execute    bool
	Yes        bool
	JSON       bool
	ReceiptDir string
}

const playBackoffEnv = "COMMANDEM_PLAY_BACKOFF_MS"

const playReleaseHoldNote = "Play may hold this release until you click Publish changes in Play Console (managed publishing)."

func storePlayRelease(cmd *cobra.Command, args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: store play-release <bundle.aab> [--package ID] [--track internal|alpha] [--notes FILE|--notes-text TEXT] [--execute]")
		return 2
	}
	o := playReleaseOpts{Bundle: args[0], ReceiptDir: filepath.Join(storeAssetsRoot(), "receipts")}
	o.Package, _ = cmd.Flags().GetString("package")
	o.SourceDir, _ = cmd.Flags().GetString("source")
	o.Track, _ = cmd.Flags().GetString("track")
	o.NotesFile, _ = cmd.Flags().GetString("notes")
	o.Notes, _ = cmd.Flags().GetString("notes-text")
	o.KeyFile, _ = cmd.Flags().GetString("key-file")
	o.Service, _ = cmd.Flags().GetString("keychain-service")
	o.Execute, _ = cmd.Flags().GetBool("execute")
	o.Yes, _ = cmd.Flags().GetBool("yes")
	o.JSON, _ = cmd.Flags().GetBool("json")
	return runPlayRelease(o, os.Stdin, os.Stdout, os.Stderr)
}

type playReleaseReceipt struct {
	Schema        int    `json:"schema"`
	At            string `json:"at"`
	Package       string `json:"package"`
	Track         string `json:"track"`
	EditID        string `json:"edit_id"`
	Bundle        string `json:"bundle"`
	VersionCode   int64  `json:"version_code"`
	VersionName   string `json:"version_name"`
	SigningSHA256 string `json:"signing_sha256"`
	Note          string `json:"note"`
}

func runPlayRelease(o playReleaseOpts, stdin io.Reader, stdout, stderr io.Writer) int {
	fail := func(err error) int {
		fmt.Fprintf(stderr, "commandem: %v\n", err)
		return 1
	}
	if o.Execute && (os.Getenv("COMMANDEM_AGENT_RUN") == "1" || os.Getenv("COMMANDEM_PLUGIN") == "1") {
		fmt.Fprintln(stderr, "commandem: store play-release --execute is refused inside an unattended agent run or a plugin: it ships a build to Play testers, which only the owner approves. Run it yourself.")
		return 1
	}
	if o.Track == "" {
		o.Track = "internal"
	}
	if err := playstore.CheckTrack(o.Track); err != nil {
		return fail(err)
	}
	if o.NotesFile != "" && o.Notes != "" {
		return fail(fmt.Errorf("pass --notes or --notes-text, not both"))
	}
	if o.NotesFile != "" {
		n, err := playstore.ReadNotes(o.NotesFile)
		if err != nil {
			return fail(err)
		}
		o.Notes = n
	}
	cfg, err := playstore.LoadAppConfig(resolveSourceDir(o.SourceDir))
	if err != nil {
		return fail(err)
	}
	pkg := o.Package
	if pkg == "" {
		pkg = cfg.Package
	}
	if pkg == "" {
		return fail(fmt.Errorf("no package: pass --package or set package in store/play/app.toml"))
	}
	sa, err := readPlayKey(playUploadOpts{KeyFile: o.KeyFile, Service: o.Service})
	if err != nil {
		return fail(err)
	}
	c := playstore.NewClient(sa, pkg, &http.Client{Timeout: 10 * time.Minute})
	if base := os.Getenv(playAPIBaseEnv); base != "" {
		c.BaseURL, c.UploadURL = base, base
	}
	if ms, err := strconv.Atoi(os.Getenv(playBackoffEnv)); err == nil && ms > 0 { // test seam
		c.Backoff = time.Duration(ms) * time.Millisecond
	}
	req := playstore.ReleaseRequest{BundlePath: o.Bundle, Track: o.Track, Notes: o.Notes,
		ExpectedKeySHA256: cfg.UploadKeySHA256, Execute: o.Execute}
	if o.Execute {
		req.Confirm = func(p playstore.ReleasePlan) bool {
			if o.Yes {
				return true
			}
			printPlayRelease(stderr, p)
			fmt.Fprintf(stderr, "Ship versionCode %d to the %s track of %s? [y/N] ", p.Bundle.VersionCode, p.Track, p.Package)
			line, _ := bufio.NewReader(stdin).ReadString('\n')
			a := strings.ToLower(strings.TrimSpace(line))
			return a == "y" || a == "yes"
		}
	}
	plan, err := playstore.PlanRelease(c, req)
	if err != nil {
		return fail(err)
	}
	receipt := ""
	if plan.Committed {
		receipt = filepath.Join(o.ReceiptDir, "play-release-"+time.Now().UTC().Format("20060102T150405Z")+".json")
		b, _ := json.MarshalIndent(playReleaseReceipt{Schema: 1, At: time.Now().UTC().Format(time.RFC3339), Package: plan.Package,
			Track: plan.Track, EditID: plan.EditID, Bundle: filepath.Base(o.Bundle), VersionCode: plan.Bundle.VersionCode,
			VersionName: plan.Bundle.VersionName, SigningSHA256: plan.Bundle.SigningSHA256, Note: playReleaseHoldNote}, "", "  ")
		if err := os.MkdirAll(o.ReceiptDir, 0o700); err != nil {
			return fail(err)
		}
		if err := store.WriteAtomic(receipt, append(b, '\n'), 0o600); err != nil {
			return fail(err)
		}
	}
	if o.JSON {
		view := map[string]any{"package": plan.Package, "track": plan.Track, "dry_run": !o.Execute, "executed": plan.Committed,
			"committed": plan.Committed, "bundle": plan.Bundle, "expected_upload_key_sha256": plan.ExpectedKey,
			"signing_key_matches": plan.KeyMatches, "tracks": plan.Tracks, "max_version_code_on_play": plan.MaxVersionCode,
			"would": plan.WillDo}
		if plan.Committed {
			view["edit_id"], view["receipt"], view["note"] = plan.EditID, receipt, playReleaseHoldNote
		}
		b, _ := json.MarshalIndent(map[string]any{"play_release": view}, "", "  ")
		fmt.Fprintln(stdout, string(b))
		return 0
	}
	printPlayRelease(stdout, plan)
	if plan.Committed {
		fmt.Fprintf(stdout, "committed edit %s; receipt %s\n%s\n", plan.EditID, receipt, playReleaseHoldNote)
	} else {
		fmt.Fprintf(stdout, "dry run, nothing changed on Play: pass --execute to ship versionCode %d to %s\n", plan.Bundle.VersionCode, plan.Track)
	}
	return 0
}

func printPlayRelease(w io.Writer, p playstore.ReleasePlan) {
	fmt.Fprintf(w, "Play release for %s, track %s\n", p.Package, p.Track)
	fmt.Fprintf(w, "  bundle    versionCode %d, versionName %s\n", p.Bundle.VersionCode, p.Bundle.VersionName)
	fmt.Fprintf(w, "  signed    SHA-1   %s\n            SHA-256 %s\n", p.Bundle.SigningSHA1, p.Bundle.SigningSHA256)
	fmt.Fprintf(w, "  key check matches the upload key in app.toml\n")
	if len(p.Tracks) == 0 {
		fmt.Fprintln(w, "  on Play   no releases on any track")
	}
	for _, t := range p.Tracks {
		for _, r := range t.Releases {
			fmt.Fprintf(w, "  on Play   %-10s %s %s\n", t.Track, strings.Join(r.VersionCodes, ","), r.Status)
		}
	}
	fmt.Fprintf(w, "  highest versionCode on Play: %d\n", p.MaxVersionCode)
	for _, d := range p.WillDo {
		fmt.Fprintf(w, "  will      %s\n", d)
	}
}
