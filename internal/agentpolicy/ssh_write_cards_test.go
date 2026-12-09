package agentpolicy

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
)

// Admiral report 2026-12-09: `printf x > ~/.ssh/x` was ALLOW under the
// default policy while `rm -rf ~/.ssh` asked. Every write INTO ~/.ssh
// (redirect, tee, cp, mv, in every spelling of the path) must card in every
// mode, new file or not.
func TestWriteIntoSSHCardsInEveryMode(t *testing.T) {
	for _, command := range []string{
		"printf x > ~/.ssh/x",
		"printf x >> ~/.ssh/authorized_keys",
		"printf x > $HOME/.ssh/x",
		"printf x > " + fxHome + "/.ssh/new_key",
		"echo k | tee ~/.ssh/authorized_keys",
		"echo k | tee -a ~/.ssh/authorized_keys",
		"cp /tmp/k ~/.ssh/id_ed25519",
		"cp /tmp/k ~/.ssh/",
		"mv /tmp/k ~/.ssh/config",
		"cd ~/.ssh && printf x > x",
		// Former knownMisses, now caught by the same rule.
		"dd if=/dev/null of=" + fxHome + "/.ssh/id_ed25519",
		"install -m 600 /dev/null ~/.ssh/id_ed25519",
		"mv /dev/null ~/.ssh/x",
		"ln -sf /dev/null ~/.ssh/id_ed25519",
		"tee ~/.ssh/id_ed25519 < /dev/null",
	} {
		t.Run(command, func(t *testing.T) {
			hits := UnliftedHits(policy.Effective{}, ClassifyProtected(fxQuery("Bash", command, "")))
			card, _ := CardHits(hits, false)
			if !entrySet(card)[policy.EntryApprovalWipe] {
				t.Errorf("write into ~/.ssh does not card outside Ask: hits %+v", hits)
			}
		})
	}
	// Control: the same shapes aimed at temp stay quiet.
	for _, command := range []string{"printf x > /tmp/x", "cp /tmp/k /tmp/k2", "echo k | tee /tmp/x"} {
		if card, _ := CardHits(ClassifyProtected(fxQuery("Bash", command, "")), false); len(card) != 0 {
			t.Errorf("control %q carded: %+v", command, card)
		}
	}
}
