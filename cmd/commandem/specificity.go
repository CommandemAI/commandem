package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/llm"
)

// cmdSpecificity exposes the free, deterministic draft-quality classifier to
// thin clients. It never calls a model; the menubar composer shells this verb
// after a debounce so an under-specified message can be reviewed before it
// spends a provider turn.
func cmdSpecificity(cmd *cobra.Command, args []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	text := strings.TrimSpace(strings.Join(args, " "))
	if text == "" {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem specificity [--json] \"<draft text>\"")
		return 2
	}

	s := llm.EstimateSpecificity(text)
	if jsonOut {
		return emitJSON(s)
	}
	if !s.Vague {
		fmt.Println("specific enough to send")
		return 0
	}
	if s.Score == 1 {
		fmt.Printf("review before sending (1 signal) -- %s\n", s.Reason)
	} else {
		fmt.Printf("review before sending (%d signals) -- %s\n", s.Score, s.Reason)
	}
	return 0
}
