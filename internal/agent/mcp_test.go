package agent

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

// rpcRoundTrip: 把若干请求帧喂给 Serve，收集所有响应行。
func rpcRoundTrip(t *testing.T, opt Options, reqs ...string) []rpcResponse {
	t.Helper()
	var out bytes.Buffer
	in := strings.NewReader(strings.Join(reqs, "\n") + "\n")
	if err := Serve(in, &out, opt); err != nil {
		t.Fatal(err)
	}
	var got []rpcResponse
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if line == "" {
			continue
		}
		var r rpcResponse
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			t.Fatalf("响应不是 JSON: %q (%v)", line, err)
		}
		got = append(got, r)
	}
	return got
}

func TestServeProtocol(t *testing.T) {
	got := rpcRoundTrip(t, Options{Version: "test", Root: t.TempDir()},
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"ping"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"nope","arguments":{}}}`,
		`not json`,
		`{"jsonrpc":"2.0","id":5,"method":"bogus"}`,
	)

	// 通知不产生响应：initialize/ping/tools/list/tools-call/parse-error/method-not-found 共 6 条
	if len(got) != 6 {
		t.Fatalf("响应数 = %d, want 6: %+v", len(got), got)
	}
	init, _ := got[0].Result.(map[string]any)
	if string(got[0].ID) != "1" || init["protocolVersion"] != "2025-03-26" {
		t.Fatalf("initialize = %+v", got[0])
	}
	if caps, _ := init["capabilities"].(map[string]any); caps["tools"] == nil {
		t.Fatalf("capabilities 缺 tools: %+v", init)
	}
	if si, _ := init["serverInfo"].(map[string]any); si["version"] != "test" {
		t.Fatalf("serverInfo = %+v", si)
	}

	if len(got[1].Result.(map[string]any)) != 0 {
		t.Fatalf("ping = %+v", got[1])
	}

	tl, _ := got[2].Result.(map[string]any)
	tools, _ := tl["tools"].([]any)
	if len(tools) == 0 {
		t.Fatalf("tools/list 为空")
	}
	for _, raw := range tools {
		m := raw.(map[string]any)
		if m["name"] == "" || m["description"] == "" || m["inputSchema"] == nil {
			t.Fatalf("工具定义残缺: %+v", m)
		}
	}

	if got[3].Error == nil || got[3].Error.Code != -32602 {
		t.Fatalf("未知工具应 -32602: %+v", got[3])
	}
	if got[4].Error == nil || got[4].Error.Code != -32700 || string(got[4].ID) != "null" {
		t.Fatalf("parse error: %+v", got[4])
	}
	if got[5].Error == nil || got[5].Error.Code != -32601 {
		t.Fatalf("method not found: %+v", got[5])
	}
}

func TestInitializeUnknownVersionFallsBack(t *testing.T) {
	got := rpcRoundTrip(t, Options{Version: "test"},
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"1999-01-01"}}`)
	init, _ := got[0].Result.(map[string]any)
	if init["protocolVersion"] != latestProtocol {
		t.Fatalf("protocolVersion = %v, want %s", init["protocolVersion"], latestProtocol)
	}
}

func TestToolCallOverProtocol(t *testing.T) {
	root := t.TempDir()
	writeDevLog(t, root, "alpha", "serial-20260101.log", "hello world\n")

	got := rpcRoundTrip(t, Options{Version: "test", Root: root},
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"serialtap_tail_logs","arguments":{"lines":1}}}`)

	res, _ := got[0].Result.(map[string]any)
	if res["isError"] != false {
		t.Fatalf("isError = %v", res["isError"])
	}
	content, _ := res["content"].([]any)
	if len(content) != 1 {
		t.Fatalf("content = %+v", res)
	}
	text := content[0].(map[string]any)["text"].(string)
	if !strings.Contains(text, "hello world") {
		t.Fatalf("text = %q", text)
	}
}

func TestToolCallBadParams(t *testing.T) {
	got := rpcRoundTrip(t, Options{Version: "test"},
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{}}`)
	if got[0].Error == nil || got[0].Error.Code != -32602 {
		t.Fatalf("bad params: %+v", got[0])
	}
}
