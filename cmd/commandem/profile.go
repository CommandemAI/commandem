package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/agentpicture"
	"github.com/CommandemAI/commandem/internal/agentprofile"
	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/squadron"
	"github.com/CommandemAI/commandem/internal/support"
)

// cmdProfile is `commandem profile ls|show|rename|set-picture|names`: the
// owner-facing identity (name, picture, tags, record) of an agent. The stable
// id stays underneath for the CLI and logs. The apps read `ls --json` and only
// render it.
func cmdProfile(cmd *cobra.Command, args []string) int {
	fail := func(err error) int { fmt.Fprintf(os.Stderr, "commandem: profile: %v\n", err); return 1 }
	jsonOut, _ := cmd.Flags().GetBool("json")
	emit := func(key string, v any) int {
		if jsonOut {
			if err := json.NewEncoder(os.Stdout).Encode(map[string]any{key: v}); err != nil {
				return fail(err)
			}
		}
		return 0
	}
	if len(args) == 0 {
		args = []string{"ls"}
	}
	ps := agentprofile.Open()
	warnNewer := func(err error) error {
		if errors.Is(err, agentprofile.ErrNewerSchema) {
			fmt.Fprintln(os.Stderr, "commandem: profile: "+err.Error()+" (showing it read-only)")
			return nil
		}
		return err
	}
	// views reads the squadrons without writing them, names every member on
	// first sight and returns the full views.
	views := func() ([]agentprofile.View, error) {
		sq, _, err := squadron.Open().ListReadOnly()
		if err != nil {
			return nil, err
		}
		chats := liveChatLanes()
		profiles, err := ps.Ensure(agentprofile.MemberIDsWith(sq, chats)...)
		if err = warnNewer(err); err != nil {
			return nil, err
		}
		return agentprofile.CollectWith(sq, chats, profiles), nil
	}
	switch args[0] {
	case "ls":
		vs, err := views()
		if err != nil {
			return fail(err)
		}
		if q := strings.Join(args[1:], " "); q != "" {
			var keep []agentprofile.View
			for _, v := range vs {
				if v.Matches(q) {
					keep = append(keep, v)
				}
			}
			vs = keep
		}
		if vs == nil {
			vs = []agentprofile.View{}
		}
		if jsonOut {
			return emit("profiles", vs)
		}
		if len(vs) == 0 {
			fmt.Println("No agents yet.")
		}
		for _, v := range vs {
			fmt.Printf("%-14s %-16s %-8s %s\n", v.Name, v.ID, v.Ring, v.TagLine)
		}
		return 0
	case "show":
		if len(args) != 2 {
			return fail(errors.New("show needs one <id|name>"))
		}
		vs, err := views()
		if err != nil {
			return fail(err)
		}
		v, err := agentprofile.Resolve(vs, args[1])
		if err != nil {
			return fail(err)
		}
		if jsonOut {
			return emit("profile", v)
		}
		fmt.Printf("%s (%s)\nstatus: %s\n%s\n", v.Name, v.ID, v.Ring, v.Tags.Full())
		fmt.Printf("record: %d squadron(s), %d task(s) done, %d failed, %d check(s) reported (reports, not verified)\n",
			v.Record.Squadrons, v.Record.TasksDone, v.Record.TasksFailed, v.Record.ChecksReported)
		if len(v.Record.Missions) > 0 {
			fmt.Println("missions: " + strings.Join(v.Record.Missions, ", "))
		}
		fmt.Printf("picture: %s\n", pictureWords(v.Picture))
		return 0
	case "rename", "set-picture":
		if len(args) != 3 {
			return fail(fmt.Errorf("%s needs <id|name> and a value", args[0]))
		}
		vs, err := views()
		if err != nil {
			return fail(err)
		}
		v, err := agentprofile.Resolve(vs, args[1])
		if err != nil {
			return fail(err)
		}
		var p agentprofile.Profile
		if args[0] == "rename" {
			p, err = ps.Rename(v.ID, args[2])
		} else {
			var pic agentprofile.Picture
			if pic, err = agentprofile.ParsePicture(args[2]); err == nil {
				p, err = ps.SetPicture(v.ID, pic)
			}
		}
		if err != nil {
			return fail(err)
		}
		if jsonOut {
			return emit("profile", p)
		}
		fmt.Printf("%s (%s): name %s, picture %s\n", p.Name, p.ID, p.Name, pictureWords(p.Picture))
		return 0
	case "image-provider":
		return profileImageProvider(cmd, args[1:], jsonOut)
	case "generate":
		if len(args) != 2 {
			return fail(errors.New("generate needs one <id|name> and --prompt TEXT"))
		}
		// This verb spends money at a provider: never from an unattended run
		// or a plugin. Best-effort like the other self-gates (the env is
		// strippable); it raises the floor.
		if os.Getenv("COMMANDEM_AGENT_RUN") == "1" || os.Getenv("COMMANDEM_PLUGIN") == "1" {
			return fail(errors.New("generate spends provider credits and is refused inside an unattended agent run or a plugin; run it yourself"))
		}
		prompt, _ := cmd.Flags().GetString("prompt")
		dry, _ := cmd.Flags().GetBool("dry-run")
		cfg, err := agentpicture.Load()
		if err != nil {
			return fail(err)
		}
		plan, err := agentpicture.PlanFor(cfg)
		if err != nil {
			return fail(err)
		}
		vs, err := views()
		if err != nil {
			return fail(err)
		}
		v, err := agentprofile.Resolve(vs, args[1])
		if err != nil {
			return fail(err)
		}
		if dry {
			if jsonOut {
				return emit("generation", map[string]any{"dry_run": true, "agent": v.ID, "plan": plan})
			}
			fmt.Printf("would generate a picture for %s with %s (%s, %s), about $%.3f\n%s\n",
				v.Name, plan.Provider, plan.Model, plan.Size, plan.EstimatedUSD, plan.PriceSource)
			return 0
		}
		res, err := agentpicture.Generate(cmd.Context(), cfg, v.ID, prompt)
		if err != nil {
			return fail(err)
		}
		p, err := ps.SetPicture(v.ID, agentprofile.Picture{Kind: agentprofile.PictureImage, Path: res.Path})
		if err != nil {
			return fail(err)
		}
		if jsonOut {
			return emit("generation", map[string]any{"dry_run": false, "agent": v.ID, "plan": res.Plan,
				"path": res.Path, "bytes": res.Bytes, "format": res.Format, "profile": p})
		}
		fmt.Printf("%s (%s): picture %s\n", p.Name, p.ID, pictureWords(p.Picture))
		return 0
	case "names":
		file, _ := cmd.Flags().GetString("set-file")
		reset, _ := cmd.Flags().GetBool("reset")
		if file != "" && reset {
			return fail(errors.New("--set-file and --reset cannot be combined"))
		}
		if file != "" {
			b, err := os.ReadFile(file)
			if err != nil {
				return fail(err)
			}
			if _, err := ps.SetNames(string(b)); err != nil {
				return fail(err)
			}
		}
		if reset {
			if err := ps.ResetNames(); err != nil {
				return fail(err)
			}
		}
		names, custom := ps.Names()
		out := map[string]any{"names": names, "custom": custom, "path": ps.NamesPath()}
		if jsonOut {
			return emit("name_list", out)
		}
		src := "built-in list"
		if custom {
			src = ps.NamesPath()
		}
		fmt.Printf("%d names (%s):\n%s\n", len(names), src, strings.Join(names, ", "))
		return 0
	}
	return fail(fmt.Errorf("unknown action %q (ls, show, rename, set-picture, generate, image-provider, names)", args[0]))
}

func pictureWords(p agentprofile.Picture) string {
	switch p.Kind {
	case agentprofile.PictureImage:
		return "image " + p.Path
	default:
		if p.Seed != "" {
			return "robot seeded " + p.Seed
		}
		return "robot from the agent id"
	}
}

// liveChatLanes reads the chat lane ledger and keeps the rows whose process is
// still the one the ledger recorded (same pid and start time). The ledger is
// stored evidence, not proof of life, so a row with no matching process is
// dropped and never gets a profile. When the process table cannot be read no
// lane is claimed: an agent is named only on evidence.
func liveChatLanes() []agentprofile.ChatLane {
	snap, err := chatlanes.Read(support.InspectionPath("chat_processes.json"))
	if err != nil || len(snap.Lanes) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "ps", "-axo", "pid=,lstart=").Output()
	if err != nil {
		return nil
	}
	births := map[string]string{}
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) >= 2 {
			births[f[0]] = strings.Join(f[1:], " ")
		}
	}
	val := func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	}
	var lanes []agentprofile.ChatLane
	for _, e := range snap.Lanes {
		if e.PID == nil || e.Lstart == nil || val(e.Project) == "" {
			continue
		}
		if births[fmt.Sprint(*e.PID)] != strings.Join(strings.Fields(*e.Lstart), " ") {
			continue
		}
		lanes = append(lanes, agentprofile.ChatLane{Agent: val(e.Agent), Project: val(e.Project),
			PreferenceKey: val(e.PreferenceKey), State: e.State, Account: val(e.Account), Address: val(e.Address)})
	}
	return lanes
}

// profileImageProvider reads or sets the image provider setting. It never
// takes or prints a key; the credential is a reference.
func profileImageProvider(cmd *cobra.Command, rest []string, jsonOut bool) int {
	fail := func(err error) int { fmt.Fprintf(os.Stderr, "commandem: profile: %v\n", err); return 1 }
	cfg, err := agentpicture.Load()
	if err != nil {
		return fail(err)
	}
	f := cmd.Flags()
	changed := len(rest) > 0 || f.Changed("model") || f.Changed("credential-ref") || f.Changed("command")
	if len(rest) > 1 {
		return fail(errors.New("image-provider takes one provider: none, gemini, openai or local"))
	}
	if changed {
		if len(rest) == 1 {
			cfg.Provider = rest[0]
		}
		if f.Changed("model") {
			cfg.Model, _ = f.GetString("model")
		}
		if f.Changed("credential-ref") {
			cfg.CredentialRef, _ = f.GetString("credential-ref")
		}
		if f.Changed("command") {
			cfg.Command, _ = f.GetString("command")
		}
		if err := agentpicture.Save(cfg); err != nil {
			return fail(err)
		}
	}
	plan, perr := agentpicture.PlanFor(cfg)
	out := map[string]any{"provider": cfg.Provider, "model": cfg.Model, "credential_ref": cfg.CredentialRef,
		"command": cfg.Command, "ready": perr == nil, "path": agentpicture.Path()}
	if perr == nil {
		out["plan"] = plan
	} else {
		out["reason"] = perr.Error()
	}
	if jsonOut {
		if err := json.NewEncoder(os.Stdout).Encode(map[string]any{"image_provider": out}); err != nil {
			return fail(err)
		}
		return 0
	}
	fmt.Printf("image provider: %s\n", cfg.Provider)
	if perr != nil {
		fmt.Println(perr.Error())
	} else {
		fmt.Printf("model %s, about $%.3f per picture (%s)\n", plan.Model, plan.EstimatedUSD, plan.PriceSource)
	}
	fmt.Println("Generating a picture spends provider credits.")
	return 0
}
