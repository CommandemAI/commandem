// Synthetic wire peer beta-v1. This separate scanner/map implementation imports
// no Commandem transport code or alpha implementation.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"
)

const revision = "beta-v1"

func main() {
	if len(os.Args) != 3 {
		os.Exit(80)
	}
	f, err := os.OpenFile(os.Args[1], os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		os.Exit(81)
	}
	defer f.Close()
	appendLog := func(v map[string]any) {
		v["revision"] = revision
		raw, e := json.Marshal(v)
		if e != nil {
			os.Exit(82)
		}
		if _, e = f.Write(append(raw, '\n')); e != nil {
			os.Exit(83)
		}
		if f.Sync() != nil {
			os.Exit(84)
		}
	}
	cwd, _ := os.Getwd()
	var envKeys []string
	for _, pair := range os.Environ() {
		key, _, _ := strings.Cut(pair, "=")
		envKeys = append(envKeys, key)
	}
	appendLog(map[string]any{"direction": "start", "executable": os.Args[0], "cwd": cwd, "mode": os.Args[2], "env_keys": envKeys, "search_path": os.Getenv("PATH")})
	emitBytes := func(raw []byte) {
		appendLog(map[string]any{"direction": "send_attempt", "wire": raw})
		n, e := os.Stdout.Write(raw)
		if e != nil || n != len(raw) {
			os.Exit(85)
		}
		appendLog(map[string]any{"direction": "send", "wire": raw})
	}
	emit := func(v map[string]any) {
		raw, e := json.Marshal(v)
		if e != nil {
			os.Exit(86)
		}
		emitBytes(append(raw, '\n'))
	}
	result := func(id json.RawMessage, value json.RawMessage) {
		emit(map[string]any{"jsonrpc": "2.0", "id": id, "result": value})
	}
	if os.Args[2] == "no-read" {
		for {
			time.Sleep(time.Hour)
		}
	}
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 4096), 2*1024*1024)
	var pair []map[string]json.RawMessage
	var canceledID json.RawMessage
	var callbackID json.RawMessage
	remaining := 0
	for scanner.Scan() {
		wire := append(append([]byte(nil), scanner.Bytes()...), '\n')
		appendLog(map[string]any{"direction": "recv", "wire": wire})
		var fields map[string]json.RawMessage
		if json.Unmarshal(scanner.Bytes(), &fields) != nil {
			os.Exit(87)
		}
		var method string
		_ = json.Unmarshal(fields["method"], &method)
		if method == "" {
			remaining--
			if callbackID != nil && remaining == 0 {
				result(callbackID, json.RawMessage(`{"receivedReplies":2}`))
				callbackID = nil
			}
			continue
		}
		switch method {
		case "fixture/notify":
		case "fixture/echo":
			if canceledID != nil {
				result(canceledID, json.RawMessage(`{"late":true}`))
				canceledID = nil
			}
			result(fields["id"], fields["params"])
		case "fixture/order":
			pair = append(pair, fields)
			if len(pair) == 2 {
				for i := 1; i >= 0; i-- {
					result(pair[i]["id"], pair[i]["params"])
				}
				pair = nil
			}
		case "fixture/duplicate":
			for i := 0; i < 2; i++ {
				result(fields["id"], json.RawMessage(`{"once":true}`))
			}
		case "fixture/error":
			emit(map[string]any{"jsonrpc": "2.0", "id": fields["id"], "error": map[string]any{"code": -32001, "message": "synthetic rejection", "data": map[string]any{"fixture": revision}}})
		case "fixture/peer":
			callbackID, remaining = fields["id"], 2
			emit(map[string]any{"jsonrpc": "2.0", "method": "fixture/update", "params": map[string]any{"fixture": revision}})
			emit(map[string]any{"jsonrpc": "2.0", "id": json.RawMessage("9007199254740993"), "method": "fixture/client", "params": []string{"integer"}})
			emit(map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(`"peer-☃"`), "method": "fixture/client", "params": []string{"string"}})
		case "fixture/peerduplicate":
			for i := 0; i < 2; i++ {
				emit(map[string]any{"jsonrpc": "2.0", "id": "same", "method": "fixture/client", "params": json.RawMessage(`{}`)})
			}
		case "fixture/flood":
			for i := 0; i < 5; i++ {
				emit(map[string]any{"jsonrpc": "2.0", "method": "fixture/update", "params": map[string]any{"index": i}})
			}
		case "fixture/foreign":
			result(json.RawMessage(`"unissued"`), json.RawMessage(`{"foreign":true}`))
		case "fixture/late":
			canceledID = fields["id"]
		case "fixture/hang":
		case "fixture/reply-and-exit":
			result(fields["id"], fields["params"])
			os.Exit(42)
		case "fixture/exit":
			os.Exit(42)
		case "fixture/badframe":
			var value map[string]string
			if json.Unmarshal(fields["params"], &value) != nil {
				os.Exit(88)
			}
			id := string(fields["id"])
			switch value["kind"] {
			case "utf8":
				emitBytes(append([]byte("{\"jsonrpc\":\"2.0\",\"id\":"+id+",\"result\":\""), []byte{255, '"', '}', '\n'}...))
			case "malformed":
				emitBytes([]byte("not-json\n"))
			case "oversize":
				emitBytes([]byte(strings.Repeat("y", 2048) + "\n"))
			case "empty":
				emitBytes([]byte{'\n'})
			case "partial":
				emitBytes([]byte("{\"jsonrpc\":\"2.0\",\"id\":" + id + ",\"result\":true}"))
				return
			case "both":
				emitBytes([]byte("{\"jsonrpc\":\"2.0\",\"id\":" + id + ",\"result\":null,\"error\":{\"code\":1,\"message\":\"bad\"}}\n"))
			case "duplicate-key":
				emitBytes([]byte(fmt.Sprintf("{\"jsonrpc\":\"2.0\",\"id\":%s,\"id\":\"other\",\"result\":true}\n", id)))
			default:
				os.Exit(89)
			}
		default:
			os.Exit(79)
		}
	}
	if scanner.Err() != nil {
		os.Exit(78)
	}
}
