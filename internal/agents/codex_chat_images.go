package agents

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"os"

	"github.com/CommandemAI/commandem/internal/imagecache"
)

// Match the existing 16 MiB encoded pending-input bound. Also enforce the
// bound for any direct caller that did not go through the input queue.
const maxCodexEncodedImageBytes = 16 * 1024 * 1024

func decodeCodexChatImages(attachments []string) ([][]byte, error) {
	total := 0
	decoded := make([][]byte, 0, len(attachments))
	for i, attachment := range attachments {
		if len(attachment) > maxCodexEncodedImageBytes-total {
			return nil, fmt.Errorf("Codex image attachments exceed 16 MiB; no part of this message was sent")
		}
		total += len(attachment)
		image, err := base64.StdEncoding.DecodeString(attachment)
		if err != nil {
			return nil, fmt.Errorf("Codex image attachment %d is invalid; no part of this message was sent", i+1)
		}
		switch http.DetectContentType(image) {
		case "image/png", "image/jpeg", "image/gif", "image/webp":
			decoded = append(decoded, image)
		default:
			return nil, fmt.Errorf("Codex image attachment %d is not a supported image; no part of this message was sent", i+1)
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
