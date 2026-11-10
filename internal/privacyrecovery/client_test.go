package privacyrecovery

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// The isolated test executable implements only the closed receiver protocol.
// This exercises real Start/Wait and capped transport without building or
// invoking the owner's CLI, a provider, or any normal startup path.
func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == "__privacy-recovery-startup-exit-fixture" {
		os.Exit(clientTestStartupExit())
	}
	if len(os.Args) > 1 && os.Args[1] == "__privacy-recovery" {
		os.Exit(clientTestReceiver(os.Args[1:]))
	}
	os.Exit(m.Run())
}
func clientTestReceiver(args []string) int {
	response := failureResponse(InvalidDescriptor, false)
	write := func() int {
		body, err := EncodeResponse(response)
		if err != nil {
			return 2
		}
		body = append(body, '\n')
		n, err := os.Stdout.Write(body)
		if err != nil || n != len(body) {
			return 2
		}
		return 0
	}
	if len(args) != 2 {
		return write()
	}
	body, err := io.ReadAll(io.LimitReader(os.Stdin, MaxWorkerRequestBytes+1))
	if err != nil {
		return write()
	}
	request, err := DecodeRequest(body)
	if err != nil || string(request.Operation) != args[1] {
		return write()
	}
	if request.Episode != nil && request.Episode.Descriptor.Project == "Worker timeout fixture" {
		// A finite synthetic receiver, ordinarily killed and Waited by CommandContext.
		timer := time.NewTimer(4 * WorkerBudget)
		<-timer.C
	}
	if request.Operation == OperationReviewEphemeral {
		// The production client must not transmit a support root for this operation.
		if _, present := os.LookupEnv("COMMANDEM_PRIVACY_RECOVERY_ROOT"); present {
			return write()
		}
		episode, err := ReviewEphemeral(*request.Episode, request.ID, *request.ReviewedAt)
		if err == nil {
			response = Response{SchemaVersion: SchemaVersion, Episode: &episode}
		}
		return write()
	}
	root, present := os.LookupEnv("COMMANDEM_PRIVACY_RECOVERY_ROOT")
	if !present || root == "" {
		response = failureResponse(UnsafeSource, false)
		return write()
	}
	store := Store{Root: root}
	var episode Episode
	switch request.Operation {
	case OperationList:
		response.Episodes, err = store.List(context.Background())
	case OperationPublish:
		episode, err = store.Publish(context.Background(), *request.Episode)
	case OperationReview:
		episode, err = store.Review(context.Background(), request.ID, *request.ReviewedAt)
	}
	response.SchemaVersion = SchemaVersion
	response.Reason = NoReason
	if err != nil {
		response = failureResponse(IOFailed, false)
		var typed *StoreError
		if errors.As(err, &typed) {
			response = failureResponse(typed.Reason, typed.PersistenceUnknown)
		}
	} else if request.Operation != OperationList {
		response.Episode = &episode
	}
	return write()
}

func clientTestRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal(err)
	}
	return root
}
func clientTestExecutable(t *testing.T) string {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return executable
}
func clientTestResult(t *testing.T, response Response) workerResult {
	t.Helper()
	body, err := EncodeResponse(response)
	if err != nil {
		t.Fatal(err)
	}
	return workerResult{body: body, started: true}
}
func clientTestPureRequest(t *testing.T) Request {
	t.Helper()
	episode := codecEpisode()
	episode.Descriptor.Retention = Ephemeral
	episode.Publication = InMemory
	now := episode.Descriptor.CreatedAt.Add(time.Hour)
	return Request{Operation: OperationReviewEphemeral, Episode: &episode, ID: episode.Descriptor.ID, ReviewedAt: &now}
}
func waitClientTestSlot(t *testing.T, manager *workerManager) {
	t.Helper()
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	for {
		manager.mu.Lock()
		active := manager.active
		manager.mu.Unlock()
		if !active {
			return
		}
		select {
		case <-timer.C:
			t.Fatal("literal terminal result did not release worker slot")
		case <-tick.C:
		}
	}
}

func TestWorkerProcessRoundTripAndRestart(t *testing.T) {
	root := clientTestRoot(t)
	manager := &workerManager{}
	client := Client{manager: manager, executable: clientTestExecutable(t), root: func() string { return root }}
	response := client.Do(context.Background(), Request{Operation: OperationList})
	if response.Reason != NoReason || response.Unknown || len(response.Episodes) != 0 {
		t.Fatalf("safe empty list: %+v", response)
	}
	if names, err := os.ReadDir(root); err != nil || len(names) != 0 {
		t.Fatalf("worker List created state: %v %v", names, err)
	}
	episode := codecEpisode()
	response = client.Do(context.Background(), Request{Operation: OperationPublish, Episode: &episode})
	if response.Reason != NoReason || response.Unknown || response.Episode == nil || !SameDescriptor(response.Episode.Descriptor, episode.Descriptor) || response.Episode.Publication != Saved {
		t.Fatalf("publish: %+v", response)
	}
	// Each call is a fresh actual process; this newly constructed client also
	// verifies that durable state does not depend on an in-process Store object.
	restarted := Client{manager: manager, executable: clientTestExecutable(t), root: func() string { return root }}
	response = restarted.Do(context.Background(), Request{Operation: OperationList})
	if response.Reason != NoReason || len(response.Episodes) != 1 || response.Episodes[0].ReviewState != Unreviewed {
		t.Fatalf("list restart: %+v", response)
	}
	now := episode.Descriptor.CreatedAt.Add(time.Hour)
	response = restarted.Do(context.Background(), Request{Operation: OperationReview, ID: episode.Descriptor.ID, ReviewedAt: &now})
	if response.Reason != NoReason || response.Episode == nil || response.Episode.ReviewState != Reviewed || response.Episode.ReviewedAt == nil || !response.Episode.ReviewedAt.Equal(now) {
		t.Fatalf("review: %+v", response)
	}
	response = restarted.Do(context.Background(), Request{Operation: OperationList})
	if response.Reason != NoReason || len(response.Episodes) != 1 || response.Episodes[0].ReviewState != Reviewed {
		t.Fatalf("review restart: %+v", response)
	}
	waitClientTestSlot(t, manager)
}

func TestWorkerPureReviewHasNoRootOrDiskPath(t *testing.T) {
	root := clientTestRoot(t)
	manager := &workerManager{}
	client := Client{manager: manager, executable: clientTestExecutable(t), root: func() string { panic("pure reducer evaluated support root") }}
	request := clientTestPureRequest(t)
	response := client.Do(context.Background(), request)
	if response.Reason != NoReason || response.Unknown || response.Episode == nil || response.Episode.ReviewState != Reviewed || !SameDescriptor(response.Episode.Descriptor, request.Episode.Descriptor) {
		t.Fatalf("pure worker: %+v", response)
	}
	if names, err := os.ReadDir(root); err != nil || len(names) != 0 {
		t.Fatalf("pure worker created files: %v %v", names, err)
	}
}

func TestWorkerOneSlotRejectsSimultaneousOperationThenReusesAfterTerminal(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseWorker := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(releaseWorker)
	var starts atomic.Int32
	known := clientTestResult(t, Response{SchemaVersion: SchemaVersion})
	manager := &workerManager{run: func(context.Context, string, []byte, Operation) workerResult {
		if starts.Add(1) == 1 {
			close(entered)
			<-release
		}
		return known
	}}
	client := Client{manager: manager, root: func() string { return "" }}
	first := make(chan Response, 1)
	go func() { first <- client.Do(context.Background(), Request{Operation: OperationList}) }()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("first operation never started")
	}
	response := client.Do(context.Background(), Request{Operation: OperationList})
	if response.Reason != Busy || response.Unknown || starts.Load() != 1 {
		t.Fatalf("simultaneous operation was not busy: %+v starts=%d", response, starts.Load())
	}
	releaseWorker()
	select {
	case response = <-first:
	case <-time.After(time.Second):
		t.Fatal("known terminal operation did not return")
	}
	if response.Reason != NoReason {
		t.Fatalf("known response: %+v", response)
	}
	response = client.Do(context.Background(), Request{Operation: OperationList})
	if response.Reason != NoReason || starts.Load() != 2 {
		t.Fatalf("literal completion did not free slot: %+v starts=%d", response, starts.Load())
	}
}

func TestWorkerUnknownBlocksEveryOperationUntilLiteralTerminalResult(t *testing.T) {
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseWorker := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(releaseWorker)
	entered := make(chan struct{})
	var starts atomic.Int32
	known := clientTestResult(t, Response{SchemaVersion: SchemaVersion})
	manager := &workerManager{run: func(context.Context, string, []byte, Operation) workerResult {
		if starts.Add(1) == 1 {
			close(entered)
			<-release
		}
		return known
	}}
	client := Client{manager: manager, root: func() string { return "" }}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	episode := codecEpisode()
	first := make(chan Response, 1)
	go func() { first <- client.Do(ctx, Request{Operation: OperationPublish, Episode: &episode}) }()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("withheld terminal fake never started")
	}
	var response Response
	select {
	case response = <-first:
	case <-time.After(time.Second):
		t.Fatal("parent exceeded finite cleanup bound")
	}
	if response.Reason != WorkerUnresolved || !response.Unknown {
		t.Fatalf("withheld terminal claimed known: %+v", response)
	}
	other := codecEpisode()
	other.Descriptor.ID = "pvr-000000000000000000000002"
	now := episode.Descriptor.CreatedAt.Add(time.Hour)
	requests := []Request{
		{Operation: OperationList},
		{Operation: OperationPublish, Episode: &other},
		{Operation: OperationReview, ID: other.Descriptor.ID, ReviewedAt: &now},
		clientTestPureRequest(t),
	}
	for repeat := 0; repeat < 3; repeat++ {
		for _, request := range requests {
			response = client.Do(context.Background(), request)
			if response.Reason != WorkerUnresolved || !response.Unknown || starts.Load() != 1 {
				t.Fatalf("unknown slot admitted %s: %+v starts=%d", request.Operation, response, starts.Load())
			}
		}
	}
	releaseWorker()
	waitClientTestSlot(t, manager)
	response = client.Do(context.Background(), Request{Operation: OperationList})
	if response.Reason != NoReason || starts.Load() != 2 {
		t.Fatalf("terminal result did not free slot without replay: %+v starts=%d", response, starts.Load())
	}
}

func TestWorkerStartFailureReturnsSlotWithoutUnknown(t *testing.T) {
	var starts atomic.Int32
	known := clientTestResult(t, Response{SchemaVersion: SchemaVersion})
	manager := &workerManager{run: func(context.Context, string, []byte, Operation) workerResult {
		if starts.Add(1) == 1 {
			return workerResult{err: errors.New("synthetic known Start failure")}
		}
		return known
	}}
	client := Client{manager: manager}
	response := client.Do(context.Background(), Request{Operation: OperationList})
	if response.Reason != IOFailed || response.Unknown {
		t.Fatalf("known no-child failure: %+v", response)
	}
	response = client.Do(context.Background(), Request{Operation: OperationList})
	if response.Reason != NoReason || starts.Load() != 2 {
		t.Fatalf("known failure retained slot: %+v", response)
	}
}

func TestWorkerActualTimeoutIsFiniteAndReaped(t *testing.T) {
	root := clientTestRoot(t)
	manager := &workerManager{}
	client := Client{manager: manager, executable: clientTestExecutable(t), root: func() string { return root }}
	episode := codecEpisode()
	episode.Descriptor.Project = "Worker timeout fixture"
	ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
	defer cancel()
	started := time.Now()
	response := client.Do(ctx, Request{Operation: OperationPublish, Episode: &episode})
	if response.Reason == NoReason || !response.Unknown {
		t.Fatalf("timed-out mutation claimed known success/failure: %+v", response)
	}
	if time.Since(started) > time.Second {
		t.Fatal("actual child exceeded context plus cleanup allowance")
	}
	waitClientTestSlot(t, manager)
	// This independent read is admitted only after literal Wait, never replaying
	// the timed-out publication; the finite receiver stalled before store access.
	response = client.Do(context.Background(), Request{Operation: OperationList})
	if response.Reason != NoReason || len(response.Episodes) != 0 {
		t.Fatalf("post-Wait inspection: %+v", response)
	}
	if _, err := os.Lstat(filepath.Join(root, StoreDirectory)); !os.IsNotExist(err) {
		t.Fatalf("stalled receiver reached store: %v", err)
	}
}

func TestWorkerRejectsMismatchedOrIllegalSuccessProjection(t *testing.T) {
	original := codecEpisode()
	now := original.Descriptor.CreatedAt.Add(time.Hour)
	pure := clientTestPureRequest(t)
	reviewedPure, err := ReviewEphemeral(*pure.Episode, pure.ID, *pure.ReviewedAt)
	if err != nil {
		t.Fatal(err)
	}
	wrongPureTime := reviewedPure
	later := pure.ReviewedAt.Add(time.Hour)
	wrongPureTime.ReviewedAt = &later
	privateReview := reviewedPure
	privateReview.Descriptor.ID = original.Descriptor.ID
	unavailable := original
	unavailable.Publication = Unavailable
	unavailable.Reason = Busy
	for _, fixture := range []struct {
		name    string
		request Request
		episode Episode
	}{
		{"publish unavailable success", Request{Operation: OperationPublish, Episode: &original}, unavailable},
		{"standard review private success", Request{Operation: OperationReview, ID: original.Descriptor.ID, ReviewedAt: &now}, privateReview},
		{"pure wrong reviewed time", pure, wrongPureTime},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			result := clientTestResult(t, Response{SchemaVersion: SchemaVersion, Episode: &fixture.episode})
			manager := &workerManager{run: func(context.Context, string, []byte, Operation) workerResult { return result }}
			client := Client{manager: manager}
			response := client.Do(context.Background(), fixture.request)
			if response.Reason == NoReason || response.Episode != nil {
				t.Fatalf("illegal successful projection admitted: %+v", response)
			}
		})
	}
}

func TestWorkerCappedBufferRetainsOnlyItsLimit(t *testing.T) {
	buffer := &cappedWorkerBuffer{limit: 7}
	if n, err := buffer.Write([]byte("12345")); n != 5 || err != nil {
		t.Fatalf("first write: %d %v", n, err)
	}
	if n, err := buffer.Write([]byte("67890")); n != 5 || err != nil {
		t.Fatalf("overflow write: %d %v", n, err)
	}
	if buffer.Len() != 7 || !buffer.overflow || buffer.String() != "1234567" {
		t.Fatalf("unbounded/incorrect capture: length=%d overflow=%v", buffer.Len(), buffer.overflow)
	}
	if n, err := buffer.Write([]byte("extra")); n != 5 || err != nil || buffer.Len() != 7 {
		t.Fatalf("post-cap write: %d %v length=%d", n, err, buffer.Len())
	}
}

func TestWorkerProtocolRejectsDuplicateAliasAndInvalidFieldCombinations(t *testing.T) {
	for _, body := range []string{
		`{"operation":"list","operation":"publish"}`,
		`{"Operation":"list"}`,
		`{"operation":"list","id":"pvr-000000000000000000000001"}`,
		`{"operation":"list","root":"/untrusted"}`,
		`{"operation":"review","id":"pvr-000000000000000000000001"}`,
		`{"operation":"review-ephemeral"}`,
	} {
		if _, err := DecodeRequest([]byte(body)); err == nil {
			t.Fatalf("invalid request accepted: %s", body)
		}
	}
	body, err := json.Marshal(Request{Operation: OperationList})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeRequest(body); err != nil {
		t.Fatalf("valid request control: %v", err)
	}
}

// This subprocess owns only a finite synthetic Wait stand-in, never a real
// child that is intentionally orphaned. Its response preserves the unknown
// result when the simulated startup owner reaches its process-exit boundary.
func clientTestStartupExit() int {
	manager := &workerManager{run: func(context.Context, string, []byte, Operation) workerResult {
		timer := time.NewTimer(2 * time.Second)
		defer timer.Stop()
		<-timer.C
		return workerResult{started: true, err: errors.New("synthetic late terminal")}
	}}
	client := Client{manager: manager}
	episode := codecEpisode()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	response := client.Do(ctx, Request{Operation: OperationPublish, Episode: &episode})
	report := struct {
		Response         Response `json:"response"`
		CleanupConfirmed bool     `json:"cleanup_confirmed"`
	}{Response: response, CleanupConfirmed: false}
	body, err := json.Marshal(report)
	if err != nil {
		return 2
	}
	if _, err := os.Stdout.Write(body); err != nil {
		return 2
	}
	return 0
}

func TestWorkerStartupOwnerExitPreservesUnknownWithoutCleanupClaim(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, clientTestExecutable(t), "__privacy-recovery-startup-exit-fixture")
	command.Env = []string{"PATH=/usr/bin:/bin", "LANG=C", "LC_ALL=C"}
	command.Dir = "/"
	output := &cappedWorkerBuffer{limit: MaxWorkerRequestBytes}
	command.Stdout = output
	command.Stderr = io.Discard
	command.WaitDelay = 100 * time.Millisecond
	if err := command.Run(); err != nil {
		t.Fatalf("finite startup harness: %v", err)
	}
	var report struct {
		Response         Response `json:"response"`
		CleanupConfirmed bool     `json:"cleanup_confirmed"`
	}
	if output.overflow || DecodeStrictJSON(output.Bytes(), &report) != nil || report.Response.Reason != WorkerUnresolved || !report.Response.Unknown || report.CleanupConfirmed {
		t.Fatalf("parent exit lost unknown or invented cleanup: %+v", report)
	}
}

func TestWorkerProtocolRejectsMissingRequiredNestedFields(t *testing.T) {
	episode := codecEpisode()
	requestBody, err := json.Marshal(Request{Operation: OperationPublish, Episode: &episode})
	if err != nil {
		t.Fatal(err)
	}
	responseBody, err := EncodeResponse(Response{SchemaVersion: SchemaVersion, Episode: &episode})
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{
		`"audit_failed":false,`,
		`"reason":"",`,
		`"reviewed_at":null`,
		`"schema_version":1,`,
	} {
		t.Run(field, func(t *testing.T) {
			removeField := func(body []byte) []byte {
				needle := []byte(field)
				if !bytes.Contains(body, needle) {
					t.Fatal("missing-field fixture was not delivered")
				}
				candidate := bytes.Replace(body, needle, nil, 1)
				// Removing the final required field also removes its preceding comma.
				candidate = bytes.Replace(candidate, []byte(",}"), []byte("}"), 1)
				if !json.Valid(candidate) {
					t.Fatal("missing-field fixture is not syntactically valid JSON")
				}
				return candidate
			}
			if _, err := DecodeRequest(removeField(requestBody)); err == nil {
				t.Fatal("request silently defaulted a missing required nested field")
			}
			// Response has its own schema_version; remove a nested field through a
			// separately marshaled Episode so the response's top-level schema remains.
			episodeBody, err := json.Marshal(episode)
			if err != nil {
				t.Fatal(err)
			}
			malformedEpisode := removeField(episodeBody)
			malformedResponse := bytes.Replace(responseBody, episodeBody, malformedEpisode, 1)
			manager := &workerManager{run: func(context.Context, string, []byte, Operation) workerResult {
				return workerResult{body: malformedResponse, started: true}
			}}
			client := Client{manager: manager}
			response := client.Do(context.Background(), Request{Operation: OperationPublish, Episode: &episode})
			if response.Reason == NoReason || response.Episode != nil {
				t.Fatalf("response silently defaulted required field: %+v", response)
			}
		})
	}
}
