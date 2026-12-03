package agents

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strings"

	"github.com/CommandemAI/commandem/internal/imagecache"
)

// Match the existing 16 MiB encoded pending-input bound. Also enforce the
// bound for any direct caller that did not go through the input queue.
const maxCodexEncodedImageBytes = 16 * 1024 * 1024

func decodeCodexChatImages(attachments []string) ([][]byte, error) {
	return decodeChatImages("Codex", attachments)
}

func decodeChatImages(label string, attachments []string) ([][]byte, error) {
	total := 0
	decoded := make([][]byte, 0, len(attachments))
	for i, attachment := range attachments {
		if len(attachment) > maxCodexEncodedImageBytes-total {
			return nil, fmt.Errorf("%s image attachments exceed 16 MiB; no part of this message was sent", label)
		}
		total += len(attachment)
		image, err := base64.StdEncoding.DecodeString(attachment)
		if err != nil {
			return nil, fmt.Errorf("%s image attachment %d is invalid; no part of this message was sent", label, i+1)
		}
		switch http.DetectContentType(image) {
		case "image/png", "image/jpeg", "image/gif", "image/webp":
			decoded = append(decoded, image)
		default:
			return nil, fmt.Errorf("%s image attachment %d is not a supported image; no part of this message was sent", label, i+1)
		}
	}
	return decoded, nil
}

// Stage only after the applicable preflight. Do not leave attachment bytes in
// the persistent chat image cache or rely on the provider's working directory.
func stageCodexChatImages(images [][]byte) (paths []string, cleanup func(), err error) {
	dir, err := os.MkdirTemp("", "commandem-codex-images-")
	if err != nil {
		return nil, nil, fmt.Errorf("could not stage Codex image attachments; no part of this message was sent")
	}
	cleanup = func() { _ = os.RemoveAll(dir) }
	for _, image := range images {
		path, err := imagecache.Store(dir, image)
		if err != nil {
			cleanup()
			return nil, nil, fmt.Errorf("could not stage Codex image attachments; no part of this message was sent")
		}
		paths = append(paths, path)
	}
	return paths, cleanup, nil
}

// chatImagesSupported names the routes whose image delivery is proven offline:
// Codex on both transports, and Gemini only on its plain headless route. The
// watched Gemini ACP route has no proven image path, so it does not advertise.
func chatImagesSupported(agent TurnAgent, opts ChatOpts) bool {
	switch agent.Name() {
	case "codex":
		return true
	case "gemini":
		return !GeminiApprovalEnabled(opts)
	}
	return false
}

// attachGeminiChatImages stages the images privately and rewrites the headless
// command: Gemini reads images through "@<path>" references in the -p prompt,
// and only inside its workspace, so the private staging directory is added with
// --include-directories (the CLI refuses an absolute @path outside the
// workspace). The prompt is the last argument, after "-p".
func attachGeminiChatImages(cmd *exec.Cmd, images [][]byte) (cleanup func(), err error) {
	n := len(cmd.Args)
	if n < 2 || cmd.Args[n-2] != "-p" {
		return nil, fmt.Errorf("Gemini image attachments need a -p prompt; no part of this message was sent")
	}
	dir, err := os.MkdirTemp("", "commandem-gemini-images-")
	if err != nil {
		return nil, fmt.Errorf("could not stage Gemini image attachments; no part of this message was sent")
	}
	cleanup = func() { _ = os.RemoveAll(dir) }
	var refs []string
	for _, image := range images {
		path, err := imagecache.Store(dir, image)
		if err != nil {
			cleanup()
			return nil, fmt.Errorf("could not stage Gemini image attachments; no part of this message was sent")
		}
		refs = append(refs, "@"+strings.ReplaceAll(path, " ", `\ `))
	}
	prompt := strings.Join(refs, " ")
	if text := strings.TrimSpace(cmd.Args[n-1]); text != "" {
		prompt += "\n\n" + text
	}
	args := append([]string{}, cmd.Args[:n-2]...)
	args = append(args, "--include-directories", dir, "-p", prompt)
	cmd.Args = args
	return cleanup, nil
}
