package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/CommandemAI/commandem/internal/egressproxy"
	"github.com/CommandemAI/commandem/internal/geminibin"
	"github.com/CommandemAI/commandem/internal/geminimodels"
	"github.com/CommandemAI/commandem/internal/sandbox"
)

// geminiModelsCommand builds the confined `gemini --acp` process used for
// read-only discovery. A package variable so tests substitute a fake peer.
var geminiModelsCommand = buildGeminiModelsCommand

// buildGeminiModelsCommand mirrors the chat ACP launch floor: the macOS
// sandbox confines writes to an empty scratch directory and Gemini's own
// state, and egress goes through a proxy that permits only Google API hosts.
// Without the sandbox it refuses rather than running the vendor CLI unconfined.
func buildGeminiModelsCommand(ctx context.Context, home, scratch string) (*exec.Cmd, func(), error) {
	bin := geminibin.Path()
	if bin == "" {
		return nil, func() {}, fmt.Errorf("%s", geminibin.NotFoundMsg)
	}
	if !sandbox.Available() {
		return nil, func() {}, fmt.Errorf("Gemini model discovery needs the macOS sandbox; refusing to run it unconfined")
	}
	stateRoot := home
	if stateRoot == "" {
		var err error
		if stateRoot, err = os.UserHomeDir(); err != nil {
			return nil, func() {}, err
		}
	}
	proxy, err := egressproxy.New([]string{".googleapis.com"})
	if err != nil {
		return nil, func() {}, err
	}
	name, args, ok := sandbox.WrapConfined(bin, []string{"--acp", "--skip-trust", "--approval-mode", "plan"},
		[]string{scratch, filepath.Join(stateRoot, ".gemini")})
	if !ok {
		_ = proxy.Close()
		return nil, func() {}, fmt.Errorf("Gemini model discovery sandbox could not be applied")
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = scratch
	px := "http://" + proxy.Addr()
	cmd.Env = append(geminibin.EnvAt(bin, home),
		"HTTPS_PROXY="+px, "HTTP_PROXY="+px, "ALL_PROXY="+px,
		"https_proxy="+px, "http_proxy="+px, "all_proxy="+px, "NO_PROXY=", "no_proxy=")
	return cmd, func() { _ = proxy.Close() }, nil
}

// cmdModelGemini prints the models the Gemini CLI reports for this account.
// JSON always exits 0 with catalog_status "unavailable" and the reason when
// nothing could be read, so a client shows an honest unknown, not an error.
func cmdModelGemini(jsonOut bool, home string) int {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	scratch, err := os.MkdirTemp("", "commandem-gemini-models-")
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	defer os.RemoveAll(scratch)
	cmd, cleanup, err := geminiModelsCommand(ctx, home, scratch)
	defer cleanup()
	var catalog geminimodels.Catalog
	if err != nil {
		catalog = geminimodels.Unavailable(err.Error())
	} else {
		catalog = geminimodels.Discover(ctx, cmd, scratch)
	}
	if jsonOut {
		return emitJSON(catalog)
	}
	if catalog.CatalogStatus != "available" {
		fmt.Fprintf(os.Stderr, "commandem: Gemini models: %s\n", catalog.CatalogText)
		return 1
	}
	for _, id := range catalog.Models {
		fmt.Println(id)
	}
	return 0
}
