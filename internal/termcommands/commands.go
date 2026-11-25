package termcommands

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/secrets"
	"github.com/CommandemAI/commandem/internal/store"
)

type Item struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Command    string     `json:"command"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
}

type catalog struct {
	Version  int               `json:"schema_version"`
	Projects map[string][]Item `json:"projects"`
}

func Validate(name, command string) error {
	if strings.TrimSpace(name) == "" || len(name) > 64 || strings.TrimSpace(command) == "" || len(command) > 2048 ||
		!utf8.ValidString(name) || !utf8.ValidString(command) ||
		strings.IndexFunc(name, unicode.IsControl) >= 0 || strings.IndexFunc(command, unicode.IsControl) >= 0 {
		return errors.New("saved commands need a name up to 64 bytes and one visible command line up to 2 KiB")
	}
	if _, hits := secrets.Redact(command); hits != 0 {
		return errors.New("saved command refused because it appears to contain a secret")
	}
	if _, hits := secrets.Redact(name); hits != 0 {
		return errors.New("saved command name appears to contain a secret")
	}
	return nil
}

func load(path string) (catalog, error) {
	var c catalog
	st, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return catalog{1, make(map[string][]Item)}, nil
	}
	if err != nil {
		return c, err
	}
	if !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 || st.Size() > 8<<20 {
		return c, errors.New("saved commands file must be private, regular and at most 8 MiB")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return c, err
	}
	if json.Unmarshal(b, &c) != nil || c.Version != 1 || c.Projects == nil {
		return catalog{}, errors.New("saved commands file is invalid or uses an unsupported schema")
	}
	return c, nil
}

func List(path, project string) ([]Item, error) {
	c, err := load(path)
	return c.Projects[project], err
}

func Change(path, project, name, command string, remove bool, now time.Time) error {
	if !remove {
		if err := Validate(name, command); err != nil {
			return err
		}
	}
	return mutate(path, project, name, func(items []Item, found int) ([]Item, error) {
		if remove {
			if found < 0 {
				return nil, errors.New("no saved command with that name")
			}
			return append(items[:found], items[found+1:]...), nil
		}
		if found >= 0 {
			return nil, errors.New("a saved command with that name already exists")
		}
		if len(items) >= 50 {
			return nil, errors.New("project already has 50 saved commands")
		}
		return append(items, Item{ID: name, Name: name, Command: command, CreatedAt: now.UTC()}), nil
	})
}

func NoteUsed(path, project, name string, now time.Time) error {
	return mutate(path, project, name, func(items []Item, found int) ([]Item, error) {
		if found < 0 {
			return nil, errors.New("no saved command with that name")
		}
		at := now.UTC()
		items[found].LastUsedAt = &at
		return items, nil
	})
}

func mutate(path, project, name string, edit func([]Item, int) ([]Item, error)) error {
	release, err := store.Lock(path)
	if err != nil {
		return err
	}
	defer release()
	c, err := load(path)
	if err != nil {
		return err
	}
	items := c.Projects[project]
	found := -1
	for i, item := range items {
		if strings.EqualFold(item.Name, name) {
			found = i
			break
		}
	}
	items, err = edit(items, found)
	if err != nil {
		return err
	}
	if len(items) == 0 {
		delete(c.Projects, project)
	} else {
		c.Projects[project] = items
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	if len(data) > 8<<20 {
		return errors.New("saved command catalog is full")
	}
	return store.WriteAtomic(path, append(data, '\n'), 0600)
}
