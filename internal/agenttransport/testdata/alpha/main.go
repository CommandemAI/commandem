// Synthetic wire peer alpha-v1. It imports no Commandem transport code.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

const revision = "alpha-v1"

type envelope struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

type logRecord struct {
	Revision   string   `json:"revision"`
	Direction  string   `json:"direction"`
	Wire       []byte   `json:"wire,omitempty"`
	Executable string   `json:"executable,omitempty"`
	CWD        string   `json:"cwd,omitempty"`
	Mode       string   `json:"mode,omitempty"`
	EnvKeys    []string `json:"env_keys,omitempty"`
	SearchPath string   `json:"search_path,omitempty"`
}

func main() {
	if len(os.Args) != 3 {
		os.Exit(90)
	}
	log, err := os.OpenFile(os.Args[1], os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		os.Exit(91)
	}
	defer log.Close()
	journal := json.NewEncoder(log)
	record := func(direction string, raw []byte) {
		if journal.Encode(logRecord{Revision: revision, Direction: direction, Wire: raw}) != nil {
			os.Exit(92)
		}
		if log.Sync() != nil {
			os.Exit(93)
		}
	}
	cwd, _ := os.Getwd()
	var envKeys []string
	for _, pair := range os.Environ() {
		key, _, _ := strings.Cut(pair, "=")
		envKeys = append(envKeys, key)
	}
	if journal.Encode(logRecord{Revision: revision, Direction: "start", Executable: os.Args[0], CWD: cwd, Mode: os.Args[2], EnvKeys: envKeys, SearchPath: os.Getenv("PATH")}) != nil {
		os.Exit(94)
	}
	_ = log.Sync()
	write := func(raw []byte) {
		record("send_attempt", raw)
		if _, err := os.Stdout.Write(raw); err != nil {
			os.Exit(95)
		}
		record("send", raw)
	}
	send := func(v any) {
		raw, err := json.Marshal(v)
		if err != nil {
			os.Exit(96)
		}
		write(append(raw, '\n'))
	}
	answer := func(id json.RawMessage, result any) {
		send(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
	}
	if os.Args[2] == "no-read" {
		for {
			time.Sleep(time.Hour)
		}
	}
	r := bufio.NewReader(os.Stdin)
	var ordered []envelope
	var late *envelope
	var parent *envelope
	peerReplies := 0
	for {
		line, err := r.ReadBytes('\n')
		if err == io.EOF {
			return
		}
		if err != nil {
			os.Exit(97)
		}
		record("recv", line)
		var request envelope
		if json.Unmarshal(line, &request) != nil {
			os.Exit(98)
		}
		if request.Method == "" {
			peerReplies++
			if parent != nil && peerReplies == 2 {
				answer(parent.ID, map[string]any{"receivedReplies": peerReplies})
				parent = nil
			}
			continue
		}
		switch request.Method {
		case "fixture/notify":
		case "fixture/echo":
			if late != nil {
				answer(late.ID, map[string]any{"late": true})
				late = nil
			}
			answer(request.ID, request.Params)
		case "fixture/order":
			ordered = append(ordered, request)
			if len(ordered) == 2 {
				answer(ordered[1].ID, ordered[1].Params)
				answer(ordered[0].ID, ordered[0].Params)
				ordered = nil
			}
		case "fixture/duplicate":
			answer(request.ID, map[string]any{"once": true})
			answer(request.ID, map[string]any{"once": true})
		case "fixture/error":
			send(map[string]any{"jsonrpc": "2.0", "id": request.ID, "error": map[string]any{"code": -32001, "message": "synthetic rejection", "data": map[string]any{"fixture": revision}}})
		case "fixture/peer":
			parent = &request
			peerReplies = 0
			send(map[string]any{"jsonrpc": "2.0", "method": "fixture/update", "params": map[string]any{"fixture": revision}})
			send(map[string]any{"jsonrpc": "2.0", "id": json.RawMessage("9007199254740993"), "method": "fixture/client", "params": []string{"integer"}})
			send(map[string]any{"jsonrpc": "2.0", "id": "peer-☃", "method": "fixture/client", "params": []string{"string"}})
		case "fixture/peerduplicate":
			for i := 0; i < 2; i++ {
				send(map[string]any{"jsonrpc": "2.0", "id": "same", "method": "fixture/client", "params": map[string]any{}})
			}
		case "fixture/flood":
			for i := 0; i < 5; i++ {
				send(map[string]any{"jsonrpc": "2.0", "method": "fixture/update", "params": map[string]any{"index": i}})
			}
		case "fixture/foreign":
			answer(json.RawMessage(`"unissued"`), map[string]any{"foreign": true})
		case "fixture/late":
			late = &request
		case "fixture/hang":
		case "fixture/reply-and-exit":
			answer(request.ID, request.Params)
			os.Exit(42)
		case "fixture/exit":
			os.Exit(42)
		case "fixture/badframe":
			var params struct {
				Kind string `json:"kind"`
			}
			if json.Unmarshal(request.Params, &params) != nil {
				os.Exit(99)
			}
			switch params.Kind {
			case "utf8":
				write([]byte(fmt.Sprintf("{\"jsonrpc\":\"2.0\",\"id\":%s,\"result\":\"\xff\"}\n", request.ID)))
			case "malformed":
				write([]byte("not-json\n"))
			case "oversize":
				write([]byte(strings.Repeat("x", 2048) + "\n"))
			case "empty":
				write([]byte("\n"))
			case "partial":
				raw, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": request.ID, "result": true})
				write(raw)
				return
			case "both":
				write([]byte(fmt.Sprintf("{\"jsonrpc\":\"2.0\",\"id\":%s,\"result\":null,\"error\":{\"code\":1,\"message\":\"bad\"}}\n", request.ID)))
			case "duplicate-key":
				write([]byte(fmt.Sprintf("{\"jsonrpc\":\"2.0\",\"id\":%s,\"id\":\"other\",\"result\":true}\n", request.ID)))
			default:
				os.Exit(100)
			}
		default:
			os.Exit(101)
		}
	}
}
