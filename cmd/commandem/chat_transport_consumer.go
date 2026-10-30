package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/chattransport"
)

const chatTransportConsumerVersion = "checkpoint-v1"
const chatTransportConsumerFrameBytes = 48 << 20

type consumerError string

func (e consumerError) Error() string { return "chat transport consumer: " + string(e) }

type consumerFrame struct {
	Kind               string
	Epoch              string
	Generation         uint64
	ExpectedGeneration uint64
	Offset             uint64
	BatchID            uint64
	CheckpointDigest   string
	RequestID          string
	Ordinal            uint64
	Disposition        string
	Encoding           string
	PayloadBase64      string
	Digest             string
	Scope              chattransport.Scope
}

// Parse keys before decoding values: encoding/json otherwise accepts duplicate
// keys and replaces invalid UTF-8. Scope is the only nested ingress object.
func consumerObject(data []byte) (map[string]json.RawMessage, error) {
	if !utf8.Valid(data) {
		return nil, consumerError("frame")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	start, err := decoder.Token()
	if err != nil || start != json.Delim('{') {
		return nil, consumerError("frame")
	}
	fields := make(map[string]json.RawMessage)
	for decoder.More() {
		key, err := decoder.Token()
		name, ok := key.(string)
		if err != nil || !ok || len(fields) >= 20 {
			return nil, consumerError("frame")
		}
		if _, duplicate := fields[name]; duplicate {
			return nil, consumerError("frame")
		}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return nil, consumerError("frame")
		}
		fields[name] = value
	}
	if token, err := decoder.Token(); err != nil || token != json.Delim('}') {
		return nil, consumerError("frame")
	}
	var extra any
	if !errors.Is(decoder.Decode(&extra), io.EOF) {
		return nil, consumerError("frame")
	}
	return fields, nil
}

func readConsumerFrame(reader *bufio.Reader) (consumerFrame, error) {
	var data []byte
	for {
		part, err := reader.ReadSlice('\n')
		if len(part) > chatTransportConsumerFrameBytes-len(data) {
			return consumerFrame{}, consumerError("frame")
		}
		data = append(data, part...)
		if err == nil {
			break
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			if errors.Is(err, io.EOF) && len(data) == 0 {
				return consumerFrame{}, io.EOF
			}
			return consumerFrame{}, consumerError("frame")
		}
	}
	fields, err := consumerObject(data)
	if err != nil {
		return consumerFrame{}, err
	}
	var marker, kind string
	if json.Unmarshal(fields["chat_transport_consumer"], &marker) != nil || marker != chatTransportConsumerVersion || json.Unmarshal(fields["kind"], &kind) != nil {
		return consumerFrame{}, consumerError("frame")
	}
	allowed := []string{"chat_transport_consumer", "kind", "epoch", "generation"}
	switch kind {
	case "open":
		allowed = []string{"chat_transport_consumer", "kind", "epoch", "expected_generation", "offset", "scope"}
	case "ack":
		allowed = append(allowed, "batch_id", "offset", "checkpoint_digest")
	case "prepare":
		allowed = append(allowed, "request_id", "ordinal", "payload_base64")
	case "submit":
		allowed = append(allowed, "request_id", "ordinal", "encoding", "payload_base64", "digest", "disposition")
	case "stop":
	default:
		return consumerFrame{}, consumerError("frame")
	}
	if len(fields) != len(allowed) {
		return consumerFrame{}, consumerError("frame")
	}
	for _, name := range allowed {
		if _, present := fields[name]; !present {
			return consumerFrame{}, consumerError("frame")
		}
	}
	result := consumerFrame{Kind: kind}
	stringsToRead := map[string]*string{"epoch": &result.Epoch, "request_id": &result.RequestID, "payload_base64": &result.PayloadBase64,
		"checkpoint_digest": &result.CheckpointDigest, "encoding": &result.Encoding, "digest": &result.Digest, "disposition": &result.Disposition}
	for name, target := range stringsToRead {
		if raw, present := fields[name]; present && json.Unmarshal(raw, target) != nil {
			return consumerFrame{}, consumerError("frame")
		}
	}
	for name, target := range map[string]*uint64{"generation": &result.Generation, "expected_generation": &result.ExpectedGeneration,
		"offset": &result.Offset, "batch_id": &result.BatchID, "ordinal": &result.Ordinal} {
		if raw, present := fields[name]; present {
			if bytes.Equal(raw, []byte("null")) || json.Unmarshal(raw, target) != nil {
				return consumerFrame{}, consumerError("frame")
			}
		}
	}
	if result.Epoch == "" || len(result.Epoch) > 256 {
		return consumerFrame{}, consumerError("frame")
	}
	if kind == "open" {
		scope, err := consumerObject(fields["scope"])
		if err != nil || len(scope) != 7 {
			return consumerFrame{}, consumerError("frame")
		}
		for name, target := range map[string]*string{"namespace": &result.Scope.Namespace, "project": &result.Scope.Project, "tab": &result.Scope.Tab,
			"provider": &result.Scope.Provider, "account": &result.Scope.Account, "home": &result.Scope.Home, "privacy": &result.Scope.Privacy} {
			if json.Unmarshal(scope[name], target) != nil || strings.TrimSpace(*target) == "" || len(*target) > 256 {
				return consumerFrame{}, consumerError("frame")
			}
		}
	}
	if kind == "prepare" || kind == "submit" {
		if result.RequestID == "" || len(result.RequestID) > 128 || result.Ordinal == 0 {
			return consumerFrame{}, consumerError("frame")
		}
		for _, b := range []byte(result.RequestID) {
			if b < 32 || b > 126 {
				return consumerFrame{}, consumerError("frame")
			}
		}
	}
	return result, nil
}

func consumerDigestValid(digest string) bool {
	if len(digest) != 64 {
		return false
	}
	for _, b := range []byte(digest) {
		if !((b >= '0' && b <= '9') || (b >= 'a' && b <= 'f')) {
			return false
		}
	}
	return true
}

func consumerPayload(encoded string, limit int) ([]byte, error) {
	if limit < 1 || len(encoded) > base64.StdEncoding.EncodedLen(limit) || base64.StdEncoding.DecodedLen(len(encoded)) > limit+2 {
		return nil, consumerError("payload")
	}
	decoded, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil || len(decoded) > limit || !utf8.Valid(decoded) || base64.StdEncoding.EncodeToString(decoded) != encoded {
		return nil, consumerError("payload")
	}
	return decoded, nil
}

type consumerIngress struct {
	frames    chan consumerFrame
	done      chan struct{}
	watchDone chan struct{}
	ctx       context.Context
	cancel    context.CancelCauseFunc
	close     func()
	output    io.Writer
}

// This mode owns its pipe endpoints. Closing them interrupts a blocked read or
// write when EOF/signal arrives; a channel bound alone cannot provide that.
func startConsumerIngress(parent context.Context, stdin io.Reader, stdout io.Writer) (*consumerIngress, error) {
	input, output, err := ownConsumerEndpoints(stdin, stdout)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancelCause(parent)
	var once sync.Once
	closed := make(chan struct{})
	closeIO := func() { once.Do(func() { _ = input.Close(); _ = output.Close(); close(closed) }) }
	ingress := &consumerIngress{frames: make(chan consumerFrame, 1), done: make(chan struct{}), watchDone: make(chan struct{}), ctx: ctx, cancel: cancel, close: closeIO, output: output}
	go func() {
		defer close(ingress.watchDone)
		select {
		case <-ctx.Done():
			closeIO()
		case <-closed:
		}
	}()
	go func() {
		defer close(ingress.done)
		reader := bufio.NewReaderSize(input, 4096)
		for {
			frame, err := readConsumerFrame(reader)
			if err != nil {
				cancel(err)
				return
			}
			select {
			case ingress.frames <- frame:
			case <-ctx.Done():
				return
			default:
				// Never block this EOF/cancellation reader behind a full queue.
				// More than one queued request is a visible capacity refusal,
				// never a silently dropped command or an implicit acknowledgment.
				cancel(consumerError("ingress_capacity"))
				return
			}
		}
	}()
	return ingress, nil
}

func (i *consumerIngress) finish() error {
	i.cancel(io.EOF)
	i.close()
	select {
	case <-i.done:
	case <-time.After(5 * time.Second):
		return consumerError("worker_unconfirmed")
	}
	select {
	case <-i.watchDone:
		return nil
	case <-time.After(5 * time.Second):
		return consumerError("worker_unconfirmed")
	}
}

func consumerCause(ctx context.Context) error {
	if errors.Is(context.Cause(ctx), io.EOF) {
		return nil
	}
	return context.Cause(ctx)
}

func writeConsumerFrame(writer io.Writer, kind, epoch string, generation uint64, fields map[string]any) error {
	if fields == nil {
		fields = make(map[string]any)
	}
	fields["chat_transport_consumer"] = chatTransportConsumerVersion
	fields["kind"], fields["epoch"], fields["generation"] = kind, epoch, generation
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(fields); err != nil || buffer.Len() > chatTransportConsumerFrameBytes {
		return consumerError("frame")
	}
	for buffer.Len() > 0 {
		n, err := writer.Write(buffer.Bytes())
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
		buffer.Next(n)
	}
	return nil
}

func runChatTransportConsumer(parent context.Context, options chatTransportAttachOptions, stdin io.Reader, stdout io.Writer) (result error) {
	ingress, err := startConsumerIngress(parent, stdin, stdout)
	if err != nil {
		return err
	}
	defer func() {
		if err := ingress.finish(); err != nil {
			result = err
		}
	}()
	descriptor, err := awaitChatTransportAttachDescriptor(ingress.ctx, options.Directory)
	if err != nil {
		if ingress.ctx.Err() != nil {
			return consumerCause(ingress.ctx)
		}
		return err
	}
	var open consumerFrame
	select {
	case <-ingress.ctx.Done():
		return consumerCause(ingress.ctx)
	case <-time.After(5 * time.Second):
		return consumerError("open_timeout")
	case open = <-ingress.frames:
	}
	if open.Kind != "open" || open.Scope != descriptor.Scope {
		return consumerError("scope")
	}
	if open.Epoch != descriptor.Epoch {
		return consumerError("epoch")
	}
	if open.ExpectedGeneration != options.Generation || open.Offset != options.Offset || options.Generation == math.MaxUint64 {
		return consumerError("cursor")
	}
	if ingress.ctx.Err() != nil {
		return consumerCause(ingress.ctx)
	}
	// Use the exact compared descriptor; never reread/rebind between open and Dial.
	client, info, err := chattransport.Dial(ingress.ctx, descriptor, chattransport.AttachOptions{ExpectedGeneration: options.Generation, Offset: options.Offset})
	if err != nil {
		return err
	}
	defer client.Close()
	return bridgeChatTransportConsumer(parent, ingress, client, info, descriptor.Scope, options.Offset, ingress.output)
}

type consumerAcknowledgment struct {
	batch, offset uint64
	digest        string
}

func bridgeChatTransportConsumer(parent context.Context, ingress *consumerIngress, client bridgeChatTransportAttachClient,
	info chattransport.AttachInfo, scope chattransport.Scope, requested uint64, stdout io.Writer) (result error) {
	ctx := ingress.ctx
	var stopOnce sync.Once
	var stopErr error
	stop := func() error {
		stopOnce.Do(func() {
			stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			stopErr = client.Stop(stopCtx)
		})
		if stopErr != nil {
			return consumerError("stop_unconfirmed")
		}
		return nil
	}
	defer func() {
		if parent.Err() != nil {
			result = stop()
		} else if ctx.Err() != nil {
			result = consumerCause(ctx)
		}
	}()
	emit := func(kind string, fields map[string]any) error {
		return writeConsumerFrame(stdout, kind, info.Epoch, info.Generation, fields)
	}
	fail := func(code string) error {
		_ = emit("error", map[string]any{"code": code})
		return consumerError(code)
	}
	if _, err := chattransport.PrepareSubmission(info.Limits, info.Generation, 1, []byte(`{}`)); err != nil {
		return fail("limits")
	}
	if err := emit("attached", map[string]any{"scope": scope, "offset": requested, "barrier": info.Barrier, "floor": info.Floor,
		"high_water": info.HighWater, "command_high_water": info.CommandHighWater, "command_floor": info.CommandFloor,
		"limits": map[string]int{"frame_bytes": chatTransportConsumerFrameBytes, "command_bytes": info.Limits.CommandBytes,
			"event_bytes": info.Limits.EventBytes, "batch_events": info.Limits.JournalEvents, "batch_payload_bytes": info.Limits.JournalBytes,
			"ingress_pending_frames": 1}}); err != nil {
		return err
	}
	committed, high, batchID := requested, info.CommandHighWater, uint64(0)
	first, synced := true, false
	var pending *consumerAcknowledgment
	var previous consumerAcknowledgment
	for {
		if ctx.Err() != nil {
			return consumerCause(ctx)
		}
		if pending == nil {
			limit := info.Limits.JournalEvents
			if !first && limit > chatTransportAttachPullLimit {
				limit = chatTransportAttachPullLimit
			}
			events, err := client.Events(ctx, committed, limit)
			if err != nil {
				if ctx.Err() != nil {
					return consumerCause(ctx)
				}
				var protocol *chattransport.ProtocolError
				if errors.As(err, &protocol) {
					if protocol.Code == chattransport.ErrStopped {
						return nil
					}
					return fail(protocol.Code)
				}
				return fail("transport_error")
			}
			if first || len(events) > 0 {
				if len(events) > limit || batchID == math.MaxUint64 {
					return fail("batch")
				}
				to, size := committed, 0
				encoded := make([]map[string]any, 0, len(events))
				for _, event := range events {
					if to == math.MaxUint64 || event.Sequence != to+1 || len(event.Payload) > info.Limits.EventBytes || !utf8.Valid(event.Payload) || !json.Valid(event.Payload) {
						return fail("batch")
					}
					size += len(event.Payload)
					if size > info.Limits.JournalBytes {
						return fail("batch")
					}
					to = event.Sequence
					encoded = append(encoded, map[string]any{"sequence": to, "payload_base64": base64.StdEncoding.EncodeToString(event.Payload)})
				}
				if first && to < info.Barrier {
					return fail("batch")
				}
				batchID++
				pending = &consumerAcknowledgment{batch: batchID, offset: to}
				if err := emit("batch", map[string]any{"batch_id": batchID, "from": committed, "to": to, "initial": first, "events": encoded}); err != nil {
					return err
				}
				first = false
			}
		}
		var idle <-chan time.Time
		if pending == nil {
			idle = time.After(chatTransportAttachIdlePoll)
		}
		select {
		case <-ctx.Done():
			return consumerCause(ctx)
		case <-idle:
			continue
		case frame := <-ingress.frames:
			if frame.Epoch != info.Epoch || frame.Generation != info.Generation {
				return fail("identity")
			}
			switch frame.Kind {
			case "ack":
				if !consumerDigestValid(frame.CheckpointDigest) {
					return fail("ack")
				}
				if previous.batch != 0 && frame.BatchID == previous.batch {
					if frame.Offset != previous.offset || frame.CheckpointDigest != previous.digest {
						return fail("ack")
					}
					if err := emit("acked", map[string]any{"batch_id": previous.batch, "offset": previous.offset, "checkpoint_digest": previous.digest}); err != nil {
						return err
					}
					continue
				}
				if pending == nil || frame.BatchID != pending.batch || frame.Offset != pending.offset {
					return fail("ack")
				}
				if !synced {
					if err := client.Synced(ctx, info.Barrier); err != nil {
						return fail("transport_error")
					}
				}
				if err := client.Ack(ctx, frame.Offset); err != nil {
					return fail("transport_error")
				}
				committed = frame.Offset
				previous = consumerAcknowledgment{batch: frame.BatchID, offset: frame.Offset, digest: frame.CheckpointDigest}
				pending = nil
				if err := emit("acked", map[string]any{"batch_id": previous.batch, "offset": previous.offset, "checkpoint_digest": previous.digest}); err != nil {
					return err
				}
				if !synced {
					synced = true
					if err := emit("ready", map[string]any{"offset": committed, "command_high_water": high, "command_floor": info.CommandFloor}); err != nil {
						return err
					}
				}
			case "prepare", "submit":
				if frame.Kind == "submit" && !synced {
					return fail("not_synced")
				}
				payload, err := consumerPayload(frame.PayloadBase64, info.Limits.CommandBytes)
				if err != nil {
					return fail("payload")
				}
				prepared, err := chattransport.PrepareSubmission(info.Limits, info.Generation, frame.Ordinal, payload)
				if err != nil {
					return fail("payload")
				}
				if frame.Kind == "prepare" {
					if err := emit("prepared", map[string]any{"request_id": frame.RequestID, "ordinal": frame.Ordinal, "encoding": prepared.Encoding,
						"payload_base64": base64.StdEncoding.EncodeToString(prepared.Payload), "digest": prepared.Digest, "inner_frame_bytes": prepared.FrameBytes}); err != nil {
						return err
					}
					continue
				}
				if frame.Encoding != prepared.Encoding || !bytes.Equal(prepared.Payload, payload) || frame.Digest != prepared.Digest {
					return fail("payload")
				}
				if frame.Disposition == "new" {
					if high == math.MaxUint64 || frame.Ordinal != high+1 {
						return fail("command_ordinal")
					}
				} else if frame.Disposition != "reconcile" || frame.Ordinal > high {
					return fail("command_ordinal")
				}
				receipt, err := client.Submit(ctx, frame.Ordinal, payload)
				if err != nil {
					var protocol *chattransport.ProtocolError
					if errors.As(err, &protocol) {
						return fail(protocol.Code)
					}
					return fail("transport_error")
				}
				if receipt.Ordinal != frame.Ordinal || receipt.Digest != prepared.Digest || receipt.Duplicate != (frame.Disposition == "reconcile") {
					return fail("receipt_unconfirmed")
				}
				if !receipt.Duplicate {
					high = receipt.Ordinal
				}
				if err := emit("receipt", map[string]any{"request_id": frame.RequestID, "ordinal": receipt.Ordinal, "digest": receipt.Digest, "duplicate": receipt.Duplicate}); err != nil {
					return err
				}
			case "stop":
				if err := stop(); err != nil {
					return err
				}
				return emit("stopped", nil)
			default:
				return fail("frame")
			}
		}
	}
}
