package agents

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/secrets"
	"github.com/CommandemAI/commandem/internal/sources/claude"
	"github.com/CommandemAI/commandem/internal/sources/codex"
	"github.com/CommandemAI/commandem/internal/support"
)

type codexCarrySource struct {
	profile agentaccount.Profile
	path    string
	cwd     string
}

func planCodexAccountResume(opts *ChatOpts, profiles []agentaccount.Profile, cfg carryConfig, departing string) carryPlan {
	id := opts.ResumeID
	targetHome := opts.AgentHome
	if targetHome == "" {
		for _, profile := range profiles {
			if profile.Name == agentaccount.DefaultName {
				targetHome = profile.Home
				break
			}
		}
	}
	dirs := resumeCandidateDirs(opts.WorkingDir)
	current, currentDir := codex.CheckOwnership(targetHome, dirs, id)
	if current != codex.OwnershipMissing && departing == "" {
		return carryPlan{}
	}
	fresh := func(reason string) carryPlan {
		opts.ResumeID = ""
		return carryPlan{Handled: true, Category: CarryChoiceCategory, Notice: reason}
	}
	if current != codex.OwnershipMissing && current != codex.OwnershipAllowed {
		return fresh("The destination Codex rollout could not be verified for this project. Started a fresh chat.")
	}
	var src codexCarrySource
	for _, profile := range profiles {
		if profile.Home == "" || filepath.Clean(profile.Home) == filepath.Clean(targetHome) ||
			(departing != "" && !strings.EqualFold(profile.Name, departing)) {
			continue
		}
		own, cwd := codex.CheckOwnership(profile.Home, dirs, id)
		if own != codex.OwnershipAllowed {
			continue
		}
		path, ok := codex.SessionPathAt(profile.Home, cwd, id)
		if !ok {
			continue
		}
		if src.path != "" && !claude.SameTranscript(src.path, path) {
			return fresh("More than one account holds a different copy of this Codex thread. Started a fresh chat; select the account that holds the conversation to resume it.")
		}
		src = codexCarrySource{profile: profile, path: path, cwd: cwd}
	}
	if src.path == "" {
		if departing != "" {
			return fresh("The departing account's Codex thread could not be verified for this project. Started a fresh chat.")
		}
		return carryPlan{}
	}
	from := src.profile.Name
	if cfg.Mode == support.CarryOverModeNever || ChatPrivacy(*opts) != PrivacyStandard {
		return fresh(fmt.Sprintf("Started a fresh Codex chat. The carry or privacy setting keeps the conversation under your %q account.", from))
	}
	over := cfg.Mode == support.CarryOverModeCarry && codexRolloutOverLimit(src.path, cfg.Limit)
	if cfg.Mode == support.CarryOverModeDigest || over {
		plan := fresh(fmt.Sprintf("Started a fresh Codex chat. The full conversation stays under your %q account.", from))
		if !opts.NoSeed {
			if history, err := codex.ReadHistoryAt(src.profile.Home, src.cwd, id); err == nil {
				var snippets []string
				for _, message := range history.Messages[max(0, len(history.Messages)-6):] {
					if text := strings.Join(strings.Fields(secrets.Apply(message.Text)), " "); text != "" {
						snippets = append(snippets, message.Role+": "+clipRunes(text, 240))
					}
				}
				if len(snippets) != 0 {
					plan.Category = CarryNoticeCategory
					plan.Seed = "Recent exchanges from a previous Codex session (reference only):\n" + strings.Join(snippets, "\n") + "\n\n"
					plan.Notice = fmt.Sprintf("Continued from your %q session with a digest in a fresh Codex thread. The full conversation stays under %q.", from, from)
				}
			}
		}
		return plan
	}
	if current == codex.OwnershipAllowed {
		target, ok := codex.SessionPathAt(targetHome, currentDir, id)
		if !ok || !claude.SameTranscript(src.path, target) {
			return fresh(fmt.Sprintf("The destination account already holds a different copy of this Codex thread. Started a fresh chat. Switch back to %q for the live conversation.", from))
		}
	} else if err := copyCodexRollout(src, targetHome); err != nil {
		return fresh(fmt.Sprintf("Could not copy the Codex thread safely. Started a fresh chat. Switch back to %q to resume the original.", from))
	}
	return carryPlan{Handled: true, Category: CarryNoticeCategory,
		Notice: fmt.Sprintf("Continued from your %q session. The same Codex thread is available under the new account; the original stays under %q as a backup.", from, from)}
}

// Count visible user/assistant records from either Codex representation.
// Some rollouts write both, so compare the larger count to the limit.
func codexRolloutOverLimit(path string, limit int) bool {
	f, err := os.Open(path)
	if err != nil {
		return true
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil || info.Size() > carryOverMaxBytes {
		return true
	}
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 4096), 16<<20)
	responses, events := 0, 0
	for scanner.Scan() {
		var record struct {
			Type    string
			Payload struct{ Type, Role string }
		}
		if json.Unmarshal(scanner.Bytes(), &record) != nil {
			continue
		}
		switch {
		case record.Type == "response_item" && record.Payload.Type == "message" &&
			(record.Payload.Role == "user" || record.Payload.Role == "assistant"):
			responses++
		case record.Type == "event_msg" && (record.Payload.Type == "user_message" || record.Payload.Type == "agent_message"):
			events++
		}
		if max(responses, events) > limit {
			return true
		}
	}
	return scanner.Err() != nil
}

func copyCodexRollout(src codexCarrySource, targetHome string) error {
	rel, err := filepath.Rel(src.profile.Home, src.path)
	if err != nil || !filepath.IsLocal(rel) {
		return fmt.Errorf("rollout is outside the source account")
	}
	in, err := os.Open(src.path)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(targetHome)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.MkdirAll(filepath.Dir(rel), 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(targetHome, ".commandem-carry-*")
	if err != nil {
		return err
	}
	name := filepath.Base(tmp.Name())
	defer root.Remove(name)
	count, copyErr := io.CopyN(tmp, in, info.Size())
	closeErr := tmp.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	after, err := in.Stat()
	if err != nil || count != info.Size() || after.Size() != info.Size() || !after.ModTime().Equal(info.ModTime()) {
		return fmt.Errorf("source rollout changed during carry")
	}
	// Publish the complete private file without replacing any existing copy.
	return root.Link(name, rel)
}
