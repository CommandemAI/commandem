package agenttransport

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestFrameSubset(t *testing.T) {
	good := []string{
		`{"jsonrpc":"2.0","method":"fixture/notify","params":{}}`,
		`{"jsonrpc":"2.0","id":"snow-☃","method":"fixture/call","params":[]}`,
		`{"jsonrpc":"2.0","id":9007199254740993,"result":null}`,
		`{"jsonrpc":"2.0","id":-0,"result":false}`,
		`{"jsonrpc":"2.0","id":null,"error":{"code":0,"message":"","data":null}}`,
		`{"jsonrpc":"2.0","id":"\ud83d\ude00","result":{"text":"escaped\\uD800"},"_meta":{"opaque":true}}`,
	}
	for _, raw := range good {
		t.Run(raw, func(t *testing.T) {
			f, err := DecodeFrame([]byte(raw), 4096)
			if err != nil {
				t.Fatal(err)
			}
			encoded, err := EncodeFrame(f, 4096)
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Count(encoded, []byte{'\n'}) != 1 || encoded[len(encoded)-1] != '\n' {
				t.Fatal("expected exactly one newline delimiter")
			}
			if _, err := DecodeFrame(encoded[:len(encoded)-1], 4096); err != nil {
				t.Fatal(err)
			}
		})
	}
	bad := map[string]string{
		"batch": `[]`, "empty": ``, "scalar": `null`, "version": `{"jsonrpc":"1.0","method":"x"}`,
		"duplicate":       `{"jsonrpc":"2.0","jsonrpc":"2.0","method":"x"}`,
		"trailing":        `{"jsonrpc":"2.0","method":"x"}{}`,
		"missing-version": `{"method":"x"}`, "blank-method": `{"jsonrpc":"2.0","method":""}`,
		"null-method": `{"jsonrpc":"2.0","method":null}`, "numeric-method": `{"jsonrpc":"2.0","method":1}`,
		"params-scalar":   `{"jsonrpc":"2.0","method":"x","params":true}`,
		"params-null":     `{"jsonrpc":"2.0","method":"x","params":null}`,
		"request-result":  `{"jsonrpc":"2.0","method":"x","result":null}`,
		"result-error":    `{"jsonrpc":"2.0","id":1,"result":null,"error":{"code":1,"message":"x"}}`,
		"missing-outcome": `{"jsonrpc":"2.0","id":1}`, "missing-id": `{"jsonrpc":"2.0","result":null}`,
		"response-params": `{"jsonrpc":"2.0","id":1,"result":null,"params":{}}`,
		"bool-id":         `{"jsonrpc":"2.0","id":true,"result":null}`,
		"fraction-id":     `{"jsonrpc":"2.0","id":1.5,"result":null}`, "exponent-id": `{"jsonrpc":"2.0","id":1e3,"result":null}`,
		"error-null":          `{"jsonrpc":"2.0","id":1,"error":null}`,
		"error-missing-code":  `{"jsonrpc":"2.0","id":1,"error":{"message":"x"}}`,
		"error-null-code":     `{"jsonrpc":"2.0","id":1,"error":{"code":null,"message":"x"}}`,
		"error-fraction-code": `{"jsonrpc":"2.0","id":1,"error":{"code":1.5,"message":"x"}}`,
		"error-null-message":  `{"jsonrpc":"2.0","id":1,"error":{"code":1,"message":null}}`,
		"error-duplicate":     `{"jsonrpc":"2.0","id":1,"error":{"code":1,"code":2,"message":"x"}}`,
		"long-id":             `{"jsonrpc":"2.0","id":"` + strings.Repeat("a", 257) + `","result":null}`,
		"embedded-newline":    "{\"jsonrpc\":\"2.0\",\n\"method\":\"x\"}",
		"embedded-cr":         "{\"jsonrpc\":\"2.0\",\r\"method\":\"x\"}",
		"invalid-utf8":        "{\"jsonrpc\":\"2.0\",\"id\":1,\"result\":\"\xff\"}",
	}
	for name, raw := range bad {
		t.Run(name, func(t *testing.T) {
			if _, err := DecodeFrame([]byte(raw), 4096); !errors.Is(err, ErrFrame) {
				t.Fatalf("expected frame refusal, got %v", err)
			}
		})
	}
}

func TestUnicodeEscapeRefusal(t *testing.T) {
	for name, raw := range map[string]string{
		"id-high-a":  `{"jsonrpc":"2.0","id":"\uD800","result":null}`,
		"id-high-b":  `{"jsonrpc":"2.0","id":"\uD801","result":null}`,
		"id-low":     `{"jsonrpc":"2.0","id":"\uDC00","result":null}`,
		"method":     `{"jsonrpc":"2.0","method":"\uD800"}`,
		"message":    `{"jsonrpc":"2.0","id":1,"error":{"code":1,"message":"\uDC00"}}`,
		"key":        `{"jsonrpc":"2.0","method":"x","\uD800":null}`,
		"payload":    `{"jsonrpc":"2.0","method":"x","params":{"opaque":"\uD800"}}`,
		"wrong-pair": `{"jsonrpc":"2.0","id":"\uD800\uD801","result":null}`,
	} {
		t.Run(name, func(t *testing.T) {
			if frame, err := DecodeFrame([]byte(raw), 4096); !errors.Is(err, ErrFrame) {
				key, _ := idKey(frame.ID)
				t.Logf("omitted_escape_guard decoded_id_key=%q method=%q", key, frame.Method)
				t.Fatalf("unpaired escape accepted: %v", err)
			}
		})
	}
}

func TestFrameLimitsAndDelimiters(t *testing.T) {
	raw := []byte(`{"jsonrpc":"2.0","method":"x"}`)
	if _, err := DecodeFrame(raw, len(raw)); err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeFrame(raw, len(raw)-1); !errors.Is(err, ErrFrameLimit) {
		t.Fatal("oversized decode admitted")
	}
	for _, limit := range []int{0, -1, hardFrameBytes + 1} {
		if _, err := DecodeFrame(raw, limit); !errors.Is(err, ErrFrameLimit) {
			t.Fatal("invalid cap admitted")
		}
	}
	f := Frame{Method: "x", Params: json.RawMessage(`{"text":"` + strings.Repeat("a", 100) + `"}`)}
	if _, err := EncodeFrame(f, 64); !errors.Is(err, ErrFrameLimit) {
		t.Fatal("oversized encode admitted")
	}
	f.Params = json.RawMessage("{\"x\":\"\xff\"}")
	if _, err := EncodeFrame(f, 4096); !errors.Is(err, ErrFrame) {
		t.Fatal("caller UTF-8 repaired")
	}
	f.Params = json.RawMessage(`{"x":"\uD800"}`)
	if _, err := EncodeFrame(f, 4096); !errors.Is(err, ErrFrame) {
		t.Fatal("caller escape repaired")
	}
	f = Frame{Method: string([]byte{'x', 255})}
	if _, err := EncodeFrame(f, 4096); !errors.Is(err, ErrFrame) {
		t.Fatal("method UTF-8 repaired")
	}
	for _, input := range []struct {
		name string
		wire []byte
		cap  int
		want error
	}{
		{"exact", append(append([]byte(nil), raw...), '\n'), len(raw), nil},
		{"missing-delimiter", raw, 4096, ErrFrame},
		{"oversize", append(append([]byte(nil), raw...), '\n'), len(raw) - 1, ErrFrameLimit},
		{"eof", nil, 4096, io.EOF},
	} {
		t.Run(input.name, func(t *testing.T) {
			_, err := readFrame(bufio.NewReaderSize(bytes.NewReader(input.wire), 16), input.cap)
			if !errors.Is(err, input.want) {
				t.Fatalf("got %v, want %v", err, input.want)
			}
		})
	}
}

func TestRPCErrorFormattingIsContentFree(t *testing.T) {
	const canary = "synthetic-private-message-canary"
	e := &RPCError{Code: -32001, Message: canary, Data: json.RawMessage(`{"private":"canary"}`)}
	if strings.Contains(e.Error(), canary) || strings.Contains(e.Error(), "private") {
		t.Fatal("peer payload leaked through implicit error formatting")
	}
	if e.Message != canary || !strings.Contains(string(e.Data), "canary") {
		t.Fatal("explicit private fields lost")
	}
}
