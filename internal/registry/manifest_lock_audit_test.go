package registry

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestAuditManifestFieldsShareTheRoadmapTransactionLock(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	dir := writeManifest(t, `name = "fixture"
[[mission]]
id = "m-12345678"
title = "old title"
status = "next"
`)
	fields, err := ReadManifestFields(dir)
	if err != nil {
		t.Fatal(err)
	}
	fields.PinnedLinks = []string{"https://example.com"}
	unlock, err := LockRoadmap(dir)
	if err != nil {
		t.Fatal(err)
	}
	locked := true
	defer func() {
		if locked {
			unlock()
		}
	}()
	started := make(chan struct{})
	done := make(chan error, 1)
	go func() { close(started); done <- WriteManifestFields(dir, fields) }()
	<-started
	early := false
	select {
	case err := <-done:
		early = true
		if err != nil {
			t.Fatal(err)
		}
		t.Error("manifest writer bypassed the shared roadmap lock")
	case <-time.After(100 * time.Millisecond):
	}
	cfg, err := LoadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Missions[0].Title = "new title"
	if err := WriteMissions(dir, cfg.Missions); err != nil {
		t.Fatal(err)
	}
	unlock()
	locked = false
	if !early {
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("manifest writer did not resume after release")
		}
	}
	cfg, err = LoadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	currentFields, err := ReadManifestFields(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Missions[0].Title != "new title" || len(currentFields.PinnedLinks) != 1 {
		t.Fatalf("serialized edits lost: %+v", cfg)
	}
}

func TestAuditFieldTransactionsKeepEveryConcurrentPatch(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	dir := writeManifest(t, "name = \"fixture\"\n")
	const count = 24
	var wg sync.WaitGroup
	errors := make(chan error, count)
	for i := 0; i < count; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errors <- UpdateManifestFields(dir, func(fields *ManifestFields) error {
				fields.PinnedLinks = append(fields.PinnedLinks, fmt.Sprintf("https://example.com/%d", i))
				return nil
			})
		}(i)
	}
	wg.Wait()
	close(errors)
	for err := range errors {
		if err != nil {
			t.Fatal(err)
		}
	}
	fields, err := ReadManifestFields(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(fields.PinnedLinks) != count {
		t.Fatalf("concurrent field edits lost: %d/%d", len(fields.PinnedLinks), count)
	}
}
