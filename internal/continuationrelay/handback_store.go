package continuationrelay

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

func WriteHandbackOffer(offer HandbackOffer) (HandbackOffer, error) {
	return writeHandbackOfferAt(support.Path("quota_relay_handbacks"), offer)
}

func ReadHandbackOffer(runID string) (HandbackOffer, error) {
	return readHandbackOfferAt(support.Path("quota_relay_handbacks"), runID)
}

func writeHandbackOfferAt(base string, offer HandbackOffer) (HandbackOffer, error) {
	if base == "" {
		return HandbackOffer{}, errors.New("quota handback support directory unavailable")
	}
	if err := validateHandbackOffer(offer); err != nil {
		return HandbackOffer{}, err
	}
	if err := os.MkdirAll(base, 0o700); err != nil {
		return HandbackOffer{}, fmt.Errorf("quota handback mkdir: %w", err)
	}
	if err := os.Chmod(base, 0o700); err != nil {
		return HandbackOffer{}, fmt.Errorf("quota handback permissions: %w", err)
	}
	path := handbackOfferPath(base, offer.RunID)
	release, err := store.Lock(path)
	if err != nil {
		return HandbackOffer{}, err
	}
	defer release()
	if prior, readErr := readHandbackOfferPath(path); readErr == nil {
		if prior == offer {
			return prior, nil
		}
		if prior.State == HandbackCancelled {
			return HandbackOffer{}, errors.New("quota handback was cancelled")
		}
	} else if !errors.Is(readErr, os.ErrNotExist) {
		return HandbackOffer{}, readErr
	}
	data, err := json.MarshalIndent(offer, "", "  ")
	if err != nil {
		return HandbackOffer{}, err
	}
	if err := store.WriteAtomic(path, append(data, '\n'), 0o600); err != nil {
		return HandbackOffer{}, err
	}
	return offer, nil
}

func readHandbackOfferAt(base, runID string) (HandbackOffer, error) {
	if base == "" || runID == "" {
		return HandbackOffer{}, errors.New("quota handback identity unavailable")
	}
	return readHandbackOfferPath(handbackOfferPath(base, runID))
}

func readHandbackOfferPath(path string) (HandbackOffer, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return HandbackOffer{}, err
	}
	var offer HandbackOffer
	if err := json.Unmarshal(data, &offer); err != nil {
		return HandbackOffer{}, err
	}
	if err := validateHandbackOffer(offer); err != nil {
		return HandbackOffer{}, err
	}
	return offer, nil
}

func handbackOfferPath(base, runID string) string {
	sum := sha256.Sum256([]byte(runID))
	return filepath.Join(base, hex.EncodeToString(sum[:])+".json")
}
