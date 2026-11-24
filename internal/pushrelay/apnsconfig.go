package pushrelay

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
)

// AppBundleID is the iOS app's bundle identifier, which is also the only
// valid APNs topic for it. A test asserts it equals ios/project.yml.
const AppBundleID = "ai.commandem"

// APNsConfig is the sender configuration kept beside the APNs signing key
// (apns/config.json in the support directory). Only the fields a sender
// must get right are read; unknown fields are ignored.
type APNsConfig struct {
	KeyID  string `json:"key_id"`
	TeamID string `json:"team_id"`
	Topic  string `json:"topic"`
}

// Apple Team IDs and key IDs are exactly ten uppercase letters or digits.
var appleID = regexp.MustCompile(`^[A-Z0-9]{10}$`)

// ParseAPNsConfig decodes and validates a config for the given bundle id.
func ParseAPNsConfig(data []byte, bundleID string) (APNsConfig, error) {
	var c APNsConfig
	if err := json.Unmarshal(data, &c); err != nil {
		return APNsConfig{}, fmt.Errorf("apns config: %w", err)
	}
	if err := c.Validate(bundleID); err != nil {
		return APNsConfig{}, err
	}
	return c, nil
}

// Validate refuses a config APNs would reject: a topic that is not the
// app's bundle id (APNs answers TopicDisallowed or silently delivers
// nowhere after a bundle id change), or a team id that is not an Apple Team
// ID (the provider token is then invalid). Every problem is reported at
// once, and no field value other than the topic is echoed, so a pasted
// secret never reaches a log.
func (c APNsConfig) Validate(bundleID string) error {
	var errs []error
	if bundleID == "" {
		errs = append(errs, errors.New("apns config: no bundle id to check the topic against"))
	} else if c.Topic != bundleID {
		errs = append(errs, fmt.Errorf("apns config: topic %q does not match the app bundle id %q", c.Topic, bundleID))
	}
	if !appleID.MatchString(c.TeamID) {
		errs = append(errs, fmt.Errorf("apns config: team_id must be 10 uppercase letters or digits (got %d characters)", len(c.TeamID)))
	}
	if c.KeyID != "" && !appleID.MatchString(c.KeyID) {
		errs = append(errs, fmt.Errorf("apns config: key_id must be 10 uppercase letters or digits (got %d characters)", len(c.KeyID)))
	}
	return errors.Join(errs...)
}
