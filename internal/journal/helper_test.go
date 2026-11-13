package journal

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/filelock"
)

func TestMain(m *testing.M) {
	if mode := os.Getenv("JOURNAL_TEST_HELPER"); mode != "" {
		os.Exit(helper(mode))
	}
	os.Exit(m.Run())
}
func helper(mode string) int {
	// Independent of the parent's CommandContext: a killed test host cannot
	// leave its helpers running until their full write count completes.
	limit := 90 * time.Second
	if mode != "append" {
		limit = 4 * time.Second
	}
	if raw := os.Getenv("JOURNAL_TEST_SELF_LIMIT"); raw != "" {
		v, err := time.ParseDuration(raw)
		if err != nil || v <= 0 || v > 90*time.Second {
			return 30
		}
		limit = v
	}
	timer := time.AfterFunc(limit, func() { os.Exit(29) })
	defer timer.Stop()

	dir := os.Getenv("JOURNAL_TEST_DIR")
	if !filepath.IsAbs(dir) {
		return 20
	}
	if mode == "hold" {
		f, err := os.OpenFile(filepath.Join(dir, "journal.lck"), os.O_CREATE|os.O_RDWR, 0600)
		if err != nil {
			return 21
		}
		defer f.Close()
		if err = filelock.Lock(f); err != nil {
			return 22
		}
		fmt.Println("held")
		_, _ = io.Copy(io.Discard, os.Stdin)
		_ = filelock.Unlock(f)
		return 0
	}
	if mode != "append" && mode != "crash" && mode != "stream" && mode != "ack-before" {
		return 23
	}
	j := &Journal{Dir: dir, AdmitSubject: ownedSubjectAdmission}
	if raw := os.Getenv("JOURNAL_TEST_NOW"); raw != "" {
		when, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			return 31
		}
		j.now = func() time.Time { return when }
	}
	count, err := strconv.Atoi(os.Getenv("JOURNAL_TEST_COUNT"))
	if err != nil || count < 1 || count > 10000 {
		return 24
	}
	prefix := os.Getenv("JOURNAL_TEST_WRITER")
	if prefix == "" {
		prefix = "writer"
	}
	if os.Getenv("JOURNAL_TEST_SPLIT") == "1" {
		noLock := os.Getenv("JOURNAL_TEST_NO_LOCK") == "1"
		if os.Getenv("JOURNAL_TEST_SPLIT_BARRIER") == "1" {
			if mode != "append" || !noLock {
				return 32
			}
			// stdin/stdout are private pipes to this helper's own test parent. No
			// files, production environment gate or cross-process store is added.
			exchange := func(phase string) error {
				token := byte('R')
				if phase == "half" {
					token = 'H'
				} else if phase != "ready" {
					return fmt.Errorf("unknown split phase")
				}
				if _, err := fmt.Fprintf(os.Stdout, "JOURNAL_SPLIT_BARRIER %s %s\n", prefix, phase); err != nil {
					return err
				}
				var got [1]byte
				if _, err := io.ReadFull(os.Stdin, got[:]); err != nil {
					return err
				}
				if got[0] != token {
					return fmt.Errorf("wrong split phase release")
				}
				return nil
			}
			testFileRoute(j, 0, true, true, exchange)
		} else {
			testFileRoute(j, 0, true, noLock)
		}
	}
	for i := 1; i <= count; i++ {
		id, err := newID()
		if err != nil {
			return 25
		}
		payload, _ := json.Marshal(map[string]string{"reason": fmt.Sprintf("%s:%d", prefix, i)})
		e := Event{ID: id, Type: OwnerSeen, Subject: Subject{Project: "Harbor", Run: fmt.Sprintf("%s-%d", prefix, i)}, Payload: payload}
		if mode == "ack-before" {
			fmt.Println(id)
			time.Sleep(10 * time.Millisecond)
		}
		if _, err = j.Append(context.Background(), e); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 26
		}
		if mode != "ack-before" {
			fmt.Println(id)
		}
	}
	if mode == "crash" {
		cut, err := strconv.Atoi(os.Getenv("JOURNAL_TEST_CUT"))
		if err != nil {
			return 27
		}
		testFileRoute(j, cut, false, false)
		id, _ := newID()
		_, _ = j.Append(context.Background(), Event{ID: id, Type: OwnerSeen, Subject: Subject{Project: "Harbor", Run: "crash-51"}, Payload: json.RawMessage(`{"reason":"event 51 is not acknowledged"}`)})
		return 28
	}
	return 0
}
func splitComplete(b []byte) [][]byte {
	parts := bytes.Split(b, []byte{'\n'})
	return parts[:len(parts)-1]
}
func jsonUnmarshal(b []byte, v any) error { return json.Unmarshal(b, v) }
