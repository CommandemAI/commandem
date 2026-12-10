package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/buildslot"
	"github.com/CommandemAI/commandem/internal/gitbin"
	"github.com/CommandemAI/commandem/internal/laneid"
	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/pushexec"
	"github.com/CommandemAI/commandem/internal/refusals"
	registrySrc "github.com/CommandemAI/commandem/internal/sources/registrysrc"
	"github.com/spf13/cobra"
)

// pushForceQueueEnv makes the verb file a request even when it could push in
// process. A test knob that simulates a confined caller; setting it grants
// nothing.
const pushForceQueueEnv = "COMMANDEM_PUSH_FORCE_QUEUE"

// pushClaimWait is how long a confined caller waits for the chat proxy to pick
// its request up.
const pushClaimWait = 20 * time.Second

// pushRefusedFlags are git push flags this verb will never carry. They exist
// as hidden flags only so the refusal names the reason instead of "unknown flag".
var pushRefusedFlags = []string{"force", "force-with-lease", "mirror", "delete", "no-verify", "tags", "all", "prune"}

func cmdPush(cmd *cobra.Command, args []string) int {
	fl := cmd.Flags()
	for _, name := range pushRefusedFlags {
		if fl.Changed(name) {
			return pushRefuseUsage(cmd, "refused_flag", fmt.Sprintf("--%s is never accepted: `commandem push` sends one branch to one remote, fast-forward only, through the repository's own pre-push hook", name))
		}
	}
	jsonOut, _ := fl.GetBool("json")
	if id, _ := fl.GetString("receipt"); id != "" {
		return pushShowReceipt(id, jsonOut)
	}
	if len(args) > 1 {
		return pushRefuseUsage(cmd, "extra_args", "extra arguments are refused: the verb takes one project pattern and no raw git arguments")
	}
	remote, _ := fl.GetString("remote")
	branch, _ := fl.GetString("branch")
	dry, _ := fl.GetBool("dry-run")
	drain, _ := fl.GetBool("drain")

	if drain {
		return pushDrainVerb(args, jsonOut)
	}

	// Authority: an unattended run or a plugin never pushes unless the owner's
	// push policy says so. Checked before anything else is resolved.
	pol, perr := pushexec.LoadPolicy()
	if perr != nil {
		_ = refusals.Record(refusals.SourcePush, "policy_malformed", "push")
		return pushFail(jsonOut, "policy_malformed", perr.Error())
	}
	if pol.Disabled {
		_ = refusals.Record(refusals.SourcePush, "policy_disabled", "push")
		return pushFail(jsonOut, "policy_disabled", "pushing through commandem is disabled by "+pushexec.PolicyPath())
	}
	if pushexec.Unattended() && !pol.AllowUnattended {
		_ = refusals.Record(refusals.SourcePush, "unattended", "push")
		return pushFail(jsonOut, "unattended", "push is refused inside an unattended agent run or a plugin; it is the owner's own lanes' action (set allow_unattended = true in "+pushexec.PolicyPath()+" to allow it)")
	}

	if pushCRef := pushCheckSyntax(remote, branch); pushCRef != nil {
		_ = refusals.Record(refusals.SourcePush, pushCRef.Rule, "push")
		return pushFail(jsonOut, pushCRef.Rule, pushCRef.Detail)
	}
	proj, code := pushResolveProject(args)
	if code != 0 {
		return code
	}
	home := pushOwnerHome()
	ctx := context.Background()
	plan, rf := pushexec.Validate(ctx, home, proj.WorkingDir, remote, branch)
	if rf != nil {
		_ = refusals.Record(refusals.SourcePush, rf.Rule, "push")
		return pushFail(jsonOut, rf.Rule, rf.Detail)
	}
	if dry {
		return pushEmit(jsonOut, pushexec.Receipt{ID: "dry-run", Project: proj.Name, Outcome: pushexec.OutcomeDryRun, Remote: plan.Remote, Branch: plan.Branch,
			SHA: plan.SHA, Identity: plan.Identity, Pin: plan.Pin, Argv: plan.Argv}, "would push "+short(plan.SHA)+" ("+plan.Branch+") to "+plan.Remote+" ("+plan.Identity+") through the pre-push hook; nothing was sent")
	}

	req := pushexec.Request{ID: buildslot.NewJobID(), Project: proj.Name, Remote: plan.Remote, Branch: plan.Branch, Requester: pushRequester()}
	if os.Getenv(pushForceQueueEnv) != "1" && pushexec.CanWriteSupport() {
		// This process can write the support folder, so it is not inside a chat
		// sandbox: it is the owner's own shell (or a lifted chat). The hook runs
		// as the caller; the executor still enforces the unattended refusal.
		return pushReport(jsonOut, pushexec.Execute(ctx, home, proj.WorkingDir, req, "in-process",
			pushexec.ExecOpts{NoSandbox: true, Unattended: pushexec.Unattended()}))
	}
	auth, aerr := pushexec.LoadAuth(pushexec.AuthPath())
	if aerr != nil {
		return pushFail(jsonOut, "not_executed", "this process is confined and has no push key from its chat ("+aerr.Error()+"); only a chat that the Commandem proxy serves can push. Push from your own terminal instead.")
	}
	rc, msg := pushQueueAndWait(req, auth)
	if msg != "" {
		return pushFail(jsonOut, "not_executed", msg)
	}
	return pushReport(jsonOut, rc)
}

func pushDrainVerb(args []string, jsonOut bool) int {
	proj, code := pushResolveProject(args)
	if code != 0 {
		return code
	}
	auth, err := pushexec.LoadAuth(pushexec.AuthPath())
	if err != nil {
		return pushFail(jsonOut, "not_executed", "no push key to serve: "+err.Error())
	}
	// The hand drain serves as the chat that owns the key, under that project's
	// own chat sandbox floor (the same builder the chat uses).
	sctx, cleanup, perr := agents.PrepareClaudeChatSandbox(context.Background(), agents.ChatOpts{WorkingDir: proj.WorkingDir, Mode: "default"})
	if perr != nil {
		return pushFail(jsonOut, "not_executed", "cannot prepare the chat sandbox for the hook: "+perr.Error())
	}
	defer cleanup()
	hs, ok := agents.ChatHookSandboxFrom(sctx)
	if !ok {
		return pushFail(jsonOut, "not_executed", "no chat sandbox for the hook")
	}
	rcs := pushDrain(sctx, pushexec.Chat{Project: proj.Name, Auth: auth, Unattended: pushexec.Unattended(), Wrap: hs.Wrap, NoSandbox: hs.Lifted, Identify: pushChatIdentity})
	if jsonOut {
		return emitJSON(map[string]any{"push": map[string]any{"drained": rcs}})
	}
	fmt.Printf("drained %d push request(s) for %s\n", len(rcs), proj.Name)
	return 0
}

func pushCheckSyntax(remote, branch string) *pushexec.Refusal {
	if r := pushexec.CheckRemoteName(remote); r != nil {
		return r
	}
	if branch != "" {
		return pushexec.CheckBranch(branch)
	}
	return nil
}

func pushRefuseUsage(cmd *cobra.Command, rule, msg string) int {
	_ = refusals.Record(refusals.SourcePush, rule, "push")
	fmt.Fprintf(os.Stderr, "commandem: push: %s\n", msg)
	return 2
}

// pushFail prints a refusal. With --json stdout stays a clean object.
func pushFail(jsonOut bool, rule, detail string) int {
	if jsonOut {
		_ = emitJSON(map[string]any{"push": map[string]any{"outcome": pushexec.OutcomeRefused, "rule": rule, "reason": detail}})
	}
	fmt.Fprintf(os.Stderr, "commandem: push: refused (%s): %s\n", rule, detail)
	return 1
}

func pushReport(jsonOut bool, rc pushexec.Receipt) int {
	if rc.Outcome == pushexec.OutcomePushed {
		pushEmit(jsonOut, rc, fmt.Sprintf("pushed %s (%s) to %s (%s) outside the chat sandbox; pre-push hook ran; receipt %s", short(rc.SHA), rc.Branch, rc.Remote, rc.Identity, rc.ID))
		return 0
	}
	if jsonOut {
		_ = emitJSON(map[string]any{"push": rc})
	}
	fmt.Fprintf(os.Stderr, "commandem: push: %s: %s\n", rc.Outcome, rc.Reason)
	if rc.Output != "" {
		fmt.Fprintln(os.Stderr, rc.Output)
	}
	return 1
}

func pushEmit(jsonOut bool, rc pushexec.Receipt, line string) int {
	if jsonOut {
		return emitJSON(map[string]any{"push": rc})
	}
	fmt.Println(line)
	return 0
}

func pushShowReceipt(id string, jsonOut bool) int {
	if !pushexec.ValidID(id) {
		fmt.Fprintln(os.Stderr, "commandem: push: not a receipt id.")
		return 2
	}
	rc, ok := pushexec.FindReceipt(id)
	if !ok {
		fmt.Fprintf(os.Stderr, "commandem: push: no receipt %s yet (the job may still be running).\n", id)
		return 1
	}
	if jsonOut {
		return emitJSON(map[string]any{"push": rc})
	}
	fmt.Printf("%s: %s %s (%s) to %s %s %s\n", rc.ID, rc.Outcome, short(rc.SHA), rc.Branch, rc.Remote, rc.Identity, rc.Reason)
	if rc.Outcome == pushexec.OutcomePushed {
		return 0
	}
	return 1
}

func short(sha string) string {
	if len(sha) > 9 {
		return sha[:9]
	}
	return sha
}

// pushRequester records who asked. The lane is authenticated only when the
// process ancestry matches the chat ledger; the rest are claims.
func pushRequester() pushexec.Requester {
	r := pushexec.Requester{Agent: os.Getenv("COMMANDEM_SQUADRON_AGENT"), Lane: os.Getenv("COMMANDEM_SQUADRON_MEMBER")}
	if id, ok := laneid.AuthenticatedCaller(); ok {
		r.Authenticated = true
		if r.Lane == "" {
			r.Lane = id.Address
		}
	}
	return r
}

// pushChatIdentity is this chat proxy's own lane as the chat ledger records it.
func pushChatIdentity() (agent, lane string) {
	if id, ok := laneid.AuthenticatedChatProcess(); ok {
		return id.Agent, id.Address
	}
	return "", ""
}

// pushOwnerHome is the home the push runs with: ssh keys and git config come
// from there.
func pushOwnerHome() string {
	h, _ := os.UserHomeDir()
	return h
}

// pushResolveProject finds the registered project: the pattern, or the project
// whose working directory is the cwd's repository.
func pushResolveProject(args []string) (*project.Project, int) {
	if len(args) == 1 {
		return resolveProject(args[0])
	}
	if !registrySrc.Available() {
		fmt.Fprintln(os.Stderr, "commandem: push: no project source available; pass a registered project pattern.")
		return nil, 1
	}
	projects, err := registrySrc.Fetch(context.Background())
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return nil, 1
	}
	cwd, _ := os.Getwd()
	top := ""
	if gp, err := gitbin.Path(); err == nil {
		if out, err := exec.Command(gp, "-C", cwd, "rev-parse", "--show-toplevel").Output(); err == nil {
			top = strings.TrimSpace(string(out))
		}
	}
	canon := func(p string) string {
		if rp, err := filepath.EvalSymlinks(p); err == nil {
			return rp
		}
		return p
	}
	for i := range projects {
		if top != "" && projects[i].WorkingDir != "" && canon(projects[i].WorkingDir) == canon(top) {
			return &projects[i], 0
		}
	}
	fmt.Fprintln(os.Stderr, "commandem: push: this directory is not a registered project's working directory; pass a project pattern.")
	return nil, 1
}

// pushResolveByName maps a registered project name to its working directory.
func pushResolveByName(name string) (string, bool) {
	if !registrySrc.Available() {
		return "", false
	}
	projects, err := registrySrc.Fetch(context.Background())
	if err != nil {
		return "", false
	}
	for _, p := range projects {
		if p.Name == name && p.WorkingDir != "" {
			return p.WorkingDir, true
		}
	}
	return "", false
}

// pushDrain runs the queued requests for one project. It is the owner side of
// a chat's push: the chat proxy calls it, and `push --drain` does for a hand.
func pushDrain(ctx context.Context, chat pushexec.Chat) []pushexec.Receipt {
	return pushexec.Drain(ctx, pushOwnerHome(), chat, pushResolveByName, "chat-proxy")
}

// pushServe runs inside the chat proxy process, which is the parent of the
// sandboxed agent and not confined by its profile. Quiet by design: the proxy's
// stdout is the chat protocol.
func pushServe(ctx context.Context, chat pushexec.Chat) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if entries, err := os.ReadDir(pushexec.QueueDir()); err == nil && len(entries) > 0 {
				pushDrain(ctx, chat)
			}
		}
	}
}

// pushQueueAndWait is the confined caller's path: file a request, wait for the
// unconfined proxy to claim it, then for the receipt.
func pushQueueAndWait(req pushexec.Request, auth pushexec.Auth) (pushexec.Receipt, string) {
	if err := pushexec.Enqueue(req, auth); err != nil {
		return pushexec.Receipt{}, "cannot file the push request: " + err.Error()
	}
	fmt.Fprintf(os.Stderr, "commandem: push %s: filed; this process is confined, so the chat's own process pushes it outside the sandbox.\n", req.ID)
	claimBy := time.Now().Add(pushClaimWait)
	for pushexec.Pending(req.ID) {
		if time.Now().After(claimBy) {
			pushexec.Withdraw(req.ID)
			return pushexec.Receipt{}, "nothing picked the request up within " + pushClaimWait.String() + " (the chat process that drains pushes for this project is not running); withdrawn. Push from your own terminal instead."
		}
		time.Sleep(200 * time.Millisecond)
	}
	for deadline := time.Now().Add(pushexec.PushTimeout + 30*time.Second); time.Now().Before(deadline); time.Sleep(300 * time.Millisecond) {
		if rc, ok := pushexec.FindFinalReceipt(req.ID); ok {
			return rc, ""
		}
	}
	return pushexec.Receipt{}, "the push has not reported yet; check `commandem push --receipt " + req.ID + "`"
}

// startPushServe starts the per-chat push drainer for a Claude chat that has a
// sandbox profile in ctx. It writes the chat's private key into the chat's
// scratch directory (mode 0600) and serves only requests signed with it. A
// chat without a sandbox profile (another agent, an unprepared launch) gets no
// key, so `commandem push` from it says so instead of queuing into the void.
func startPushServe(ctx context.Context, project string, unattended bool) func() {
	hs, ok := agents.ChatHookSandboxFrom(ctx)
	if !ok || hs.Scratch == "" {
		return nil
	}
	auth, _, err := pushexec.NewAuth(hs.Scratch)
	if err != nil {
		return nil
	}
	sctx, cancel := context.WithCancel(ctx)
	go pushServe(sctx, pushexec.Chat{Project: project, Auth: auth, Unattended: unattended || pushexec.Unattended(), Wrap: hs.Wrap, Identify: pushChatIdentity})
	return cancel
}
