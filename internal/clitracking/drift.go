package clitracking

import "time"

// ReleaseLag is the lower bound supported by repeated observations of one
// installed version and one release channel. Version numbers are labels;
// gaps between them do not establish how many releases shipped.
type ReleaseLag struct {
	Installed string    `json:"installed"`
	Latest    string    `json:"latest"`
	Channel   string    `json:"channel"`
	Releases  int       `json:"releases"`
	Since     time.Time `json:"since"`
	Observed  time.Time `json:"observed"`
}

func (lag ReleaseLag) Observe(now time.Time, installed, latest, channel string) ReleaseLag {
	order, err := CompareVersions(latest, installed)
	if err != nil || order <= 0 || channel == "" {
		return ReleaseLag{}
	}
	if lag.Installed != installed || lag.Channel != channel || lag.Since.IsZero() || now.Before(lag.Observed) {
		return ReleaseLag{Installed: installed, Latest: latest, Channel: channel, Releases: 1, Since: now, Observed: now}
	}
	order, err = CompareVersions(latest, lag.Latest)
	if err != nil || order < 0 {
		return ReleaseLag{Installed: installed, Latest: latest, Channel: channel, Releases: 1, Since: now, Observed: now}
	}
	if order > 0 {
		lag.Releases++
	}
	lag.Latest, lag.Observed = latest, now
	return lag
}

func (lag ReleaseLag) Behind(now time.Time, releases int) bool {
	if releases <= 0 {
		releases = 3
	}
	return !lag.Since.IsZero() && (lag.Releases >= releases || now.Sub(lag.Since) > 14*24*time.Hour)
}
