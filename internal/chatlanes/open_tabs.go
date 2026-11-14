package chatlanes

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const OpenTabStateNotStarted = "open-chat-not-started"
const maxOpenPublishers = 16
const maxOpenPublisherBytes = 128 << 10
const maxOpenPublisherTabs = 128
const OpenPresenceMaxAge = 45 * time.Second

// OpenTab is an observational mount report, never a child process or a routing
// capability. Names are projected separately from the trusted name directory.
type OpenTab struct {
	Project       string   `json:"project"`
	PreferenceKey string   `json:"preference_key"`
	Agent         string   `json:"agent"`
	State         string   `json:"state"`
	OwnerPID      int64    `json:"owner_pid"`
	OwnerLstart   string   `json:"owner_lstart"`
	ObservedAt    string   `json:"observed_at"`
	Names         []string `json:"names,omitempty"`
	// Account is the provider account the tab would start on, when the app
	// reported one. Absent means unknown, not the default account.
	Account string `json:"account,omitempty"`
}

type OpenTabsSnapshot struct {
	Tabs         []OpenTab
	SourceStatus string
	Warnings     []string
}

type openPublisher struct {
	SchemaVersion int       `json:"schema_version"`
	OwnerPID      int64     `json:"owner_pid"`
	OwnerLstart   string    `json:"owner_lstart"`
	ObservedAt    time.Time `json:"observed_at"`
	Tabs          []struct {
		Project       string `json:"project"`
		PreferenceKey string `json:"preference_key"`
		Agent         string `json:"agent"`
		ChatStarted   *bool  `json:"chat_started"`
		Account       string `json:"account"`
	} `json:"tabs"`
}

func openText(s string, max int, namespace bool) bool {
	if s == "" || len(s) > max || !utf8.ValidString(s) || strings.TrimSpace(s) == "" {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) && !(namespace && r == 1) {
			return false
		}
	}
	return true
}

// ReadOpenTabs is bounded passive inspection. A recent mount report is not
// proof that its publisher is alive; callers must label that limit and must
// never use this source to authorize automatic startup or delivery.
func ReadOpenTabs(directory string, now time.Time) OpenTabsSnapshot {
	result := OpenTabsSnapshot{Tabs: []OpenTab{}, SourceStatus: SourceMissing, Warnings: []string{}}
	info, err := os.Lstat(directory)
	if os.IsNotExist(err) {
		return result
	}
	result.SourceStatus = SourceInvalid
	if err != nil || !openPresenceSafe(info, true) {
		result.Warnings = append(result.Warnings, "unsafe_presence_directory")
		return result
	}
	dir, err := openPresenceFile(directory, true)
	if err != nil {
		result.Warnings = append(result.Warnings, "presence_directory_unreadable")
		return result
	}
	defer dir.Close()
	opened, err := dir.Stat()
	if err != nil || !os.SameFile(info, opened) || !openPresenceSafe(opened, true) {
		result.Warnings = append(result.Warnings, "presence_directory_changed")
		return result
	}
	names, err := dir.Readdirnames(maxOpenPublishers + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		result.Warnings = append(result.Warnings, "presence_directory_unreadable")
		return result
	}
	if len(names) > maxOpenPublishers {
		result.Warnings = append(result.Warnings, "presence_publisher_limit")
		return result
	}
	result.SourceStatus = SourceAvailable
	sort.Strings(names)
	byIdentity := map[string]OpenTab{}
	ambiguous := map[string]bool{}
	for _, name := range names {
		if filepath.Base(name) != name || !strings.HasSuffix(name, ".json") {
			continue
		}
		publisher, err := readOpenPublisher(filepath.Join(directory, name))
		if err != nil {
			result.Warnings = append(result.Warnings, "invalid_presence_publisher")
			continue
		}
		if !strings.HasPrefix(name, fmt.Sprintf("%d.", publisher.OwnerPID)) || publisher.SchemaVersion != 1 || publisher.OwnerPID <= 0 || !openText(publisher.OwnerLstart, 128, false) || publisher.Tabs == nil || len(publisher.Tabs) > maxOpenPublisherTabs || publisher.ObservedAt.IsZero() {
			result.Warnings = append(result.Warnings, "invalid_presence_publisher")
			continue
		}
		age := now.Sub(publisher.ObservedAt)
		if age < 0 || age > OpenPresenceMaxAge {
			result.Warnings = append(result.Warnings, "stale_or_future_presence")
			continue
		}
		for _, tab := range publisher.Tabs {
			if !openText(tab.Project, 512, false) || !openText(tab.PreferenceKey, 4096, true) || !(tab.PreferenceKey == tab.Project || strings.HasPrefix(tab.PreferenceKey, tab.Project+"\x01")) || !openText(tab.Agent, 128, false) || tab.ChatStarted == nil {
				result.Warnings = append(result.Warnings, "invalid_presence_tab")
				continue
			}
			if *tab.ChatStarted {
				continue
			}
			key := tab.PreferenceKey // The validated key contains its exact project prefix.
			current := OpenTab{Project: tab.Project, PreferenceKey: tab.PreferenceKey, Agent: tab.Agent, State: OpenTabStateNotStarted, OwnerPID: publisher.OwnerPID, OwnerLstart: publisher.OwnerLstart, ObservedAt: publisher.ObservedAt.UTC().Format(time.RFC3339Nano)}
			if tab.Account != "" {
				if openText(tab.Account, 128, false) {
					current.Account = tab.Account
				} else {
					result.Warnings = append(result.Warnings, "invalid_presence_account")
				}
			}
			if _, exists := byIdentity[key]; exists {
				ambiguous[key] = true
				result.Warnings = append(result.Warnings, "ambiguous_presence_tab")
			}
			byIdentity[key] = current
		}
	}
	for key, tab := range byIdentity {
		if !ambiguous[key] {
			result.Tabs = append(result.Tabs, tab)
		}
	}
	sort.Slice(result.Tabs, func(i, j int) bool { return result.Tabs[i].PreferenceKey < result.Tabs[j].PreferenceKey })
	return result
}

func readOpenPublisher(path string) (openPublisher, error) {
	var publisher openPublisher
	info, err := os.Lstat(path)
	if err != nil || !openPresenceSafe(info, false) || info.Size() > maxOpenPublisherBytes {
		return publisher, errors.New("unsafe publisher")
	}
	file, err := openPresenceFile(path, false)
	if err != nil {
		return publisher, err
	}
	defer file.Close()
	before, err := file.Stat()
	if err != nil || !os.SameFile(info, before) || !openPresenceSafe(before, false) || before.Size() > maxOpenPublisherBytes {
		return publisher, errors.New("publisher changed")
	}
	data, err := io.ReadAll(io.LimitReader(file, maxOpenPublisherBytes+1))
	if err != nil || len(data) > maxOpenPublisherBytes {
		return publisher, errors.New("publisher read limit")
	}
	after, err := file.Stat()
	if err != nil || after.Size() != before.Size() || !after.ModTime().Equal(before.ModTime()) {
		return publisher, errors.New("publisher changed")
	}
	if err = json.Unmarshal(data, &publisher); err != nil {
		return publisher, errors.New("invalid publisher")
	}
	return publisher, nil
}
