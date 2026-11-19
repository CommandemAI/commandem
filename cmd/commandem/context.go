package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/checks"
	"github.com/CommandemAI/commandem/internal/coderag"
	"github.com/CommandemAI/commandem/internal/memory"
	"github.com/CommandemAI/commandem/internal/registry"
)

// cmdContext is commandem's RAG retrieval: given a question, it returns the most
// RELEVANT regions of a project's own code and docs (file:line + excerpt),
// ranked by embedding cosine when COMMANDEM_EMBED_MODEL is set, else term
// overlap. Output is plain text by design -- pipe it into the agent as grounding
// (`commandem ask <p> "$(commandem context <p> 'how does X work')\n\nNow ..."`).
//
// Distinct from `commandem search` (cross-project EXACT git grep); context is
// single-project and relevance-ranked.
func cmdContext(cmd *cobra.Command, args []string) int {
	k, _ := cmd.Flags().GetInt("k")
	reindex, _ := cmd.Flags().GetBool("reindex")
	jsonOut, _ := cmd.Flags().GetBool("json")

	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, "commandem: `commandem context <project> \"<query>\"` needs a project and a query.")
		return 2
	}
	pattern, query := args[0], strings.TrimSpace(strings.Join(args[1:], " "))
	if query == "" {
		fmt.Fprintln(os.Stderr, "commandem: empty query.")
		return 2
	}

	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	cfg, err := checks.MatchConfig(pattern, configs)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}

	embed, space := configuredCodeEmbedding()

	results, st, err := coderag.SearchWithSpace(context.Background(), cfg.Name, cfg.WorkingDir, query, k, embed, space, reindex)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}

	if jsonOut {
		return emitJSON(map[string]any{
			"project": cfg.Name, "query": query, "semantic": st.Semantic,
			"files_indexed": st.Files, "chunks": st.Chunks, "truncated": st.Truncated,
			"results": results, "fallback_reason": st.FallbackReason, "rebuild_command": st.RebuildCommand,
		})
	}

	mode := "term-overlap (set COMMANDEM_EMBED_MODEL=apple for on-device semantic ranking)"
	if st.Semantic {
		mode = "semantic (embeddings)"
	}
	fmt.Printf("%s - %q\n", cfg.Name, query)
	fmt.Printf("%d files, %d chunks indexed - ranked by %s\n", st.Files, st.Chunks, mode)
	if st.FallbackReason != "" {
		fmt.Printf("Embedding fallback: %s\n", st.FallbackReason)
		if st.RebuildCommand != "" {
			fmt.Printf("Rebuild needed: %s\n", st.RebuildCommand)
		}
	}
	if st.Truncated {
		fmt.Println("(index truncated at the chunk ceiling; results may be incomplete)")
	}
	if len(results) == 0 {
		fmt.Println("\nNo relevant regions found.")
		return 0
	}
	for _, r := range results {
		fmt.Printf("\n%s:%d-%d  (score %.2f)\n", r.File, r.Start, r.End, r.Score)
		for _, line := range strings.Split(r.Excerpt, "\n") {
			fmt.Printf("  %s\n", line)
		}
	}
	return 0
}

// configuredCodeEmbedding binds this request to its configured route. Unknown
// identities remain unknown; the retrieval layer refuses unbound cache reuse.
func configuredCodeEmbedding() (coderag.EmbedFn, memory.EmbeddingSpace) {
	space, _ := memory.CurrentEmbeddingSpace()
	if !memory.EmbedAvailable() {
		return nil, space
	}
	return memory.EmbedForSpace(space), space
}
