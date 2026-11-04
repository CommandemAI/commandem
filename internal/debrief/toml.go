package debrief

import "github.com/BurntSushi/toml"

// missionStatusIn reads one Mission's status out of manifest bytes by id.
func missionStatusIn(data []byte, id string) (string, bool) {
	var doc struct {
		Missions []struct {
			Id     string `toml:"id"`
			Status string `toml:"status"`
		} `toml:"mission"`
	}
	if _, err := toml.Decode(string(data), &doc); err != nil {
		return "", false
	}
	for _, m := range doc.Missions {
		if m.Id == id {
			return m.Status, true
		}
	}
	return "", false
}
