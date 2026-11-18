package agents

import (
	"crypto/sha256"
	"fmt"
	"os"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// Keep the observation independent of prompt, reply, and tool output. A
// returned emitter call does not prove the app received or decoded an event.
func traceClaudeTurn(opts ChatOpts, stage, inputID, event string, pending int32) {
	if opts.Incognito || opts.Project == "" || opts.approvalConversation == "" {
		return
	}
	input := ""
	if inputID != "" {
		digest := sha256.Sum256([]byte(inputID))
		input = fmt.Sprintf("%x", digest[:8])
	}
	line := fmt.Sprintf("%s  CLAUDE-TURN pid=%d project=%q conversation=%q stage=%s input=%q event=%q pending=%d\n",
		time.Now().UTC().Format(time.RFC3339Nano), os.Getpid(), opts.Project,
		opts.approvalConversation, stage, input, event, pending)
	_ = store.AppendLine(support.Path("chat_events.log"), []byte(line), 0600)
}
