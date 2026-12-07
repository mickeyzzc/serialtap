// Package agent 以 MCP（Model Context Protocol，stdio 传输）暴露 serialtap 的
// 只读调研能力，供 AI agent 接入。协议层手写实现（JSON-RPC 2.0，按行分隔），
// 不引入外部依赖；工具层复用 ctl / device / logquery / analyze。
package agent

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"sync"

	"github.com/mickeyzzc/serialtap/internal/config"
)

// latestProtocol: 服务端支持的最新 MCP 协议版本（客户端别的已知版本原样回显）。
const latestProtocol = "2025-06-18"

var supportedProtocols = map[string]bool{
	"2024-11-05": true,
	"2025-03-26": true,
	"2025-06-18": true,
}

// Options: 运行参数（CLI 从配置合并后传入）。
type Options struct {
	Root    string            // 日志根目录
	Version string            // serialtap 版本（serverInfo 上报）
	Sock    string            // 控制 socket（空 = 默认路径）
	Exclude []string          // 设备排除正则
	Names   []config.NameRule // 设备命名规则
	ElfMap  map[string]string // 设备名 → 固件 .elf（decode_backtrace 自动解析）
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type server struct {
	opt Options
	out io.Writer
	mu  sync.Mutex
}

// Serve: 从 in 逐行读 JSON-RPC 消息，向 out 写响应，直到 in 关闭。
func Serve(in io.Reader, out io.Writer, opt Options) error {
	s := &server{opt: opt, out: out}
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var req rpcRequest
		if err := json.Unmarshal(line, &req); err != nil {
			s.write(rpcResponse{JSONRPC: "2.0", ID: json.RawMessage("null"),
				Error: &rpcError{Code: -32700, Message: "parse error: " + err.Error()}})
			continue
		}
		s.handle(req)
	}
	return sc.Err()
}

func (s *server) handle(req rpcRequest) {
	notify := len(req.ID) == 0
	switch req.Method {
	case "initialize":
		s.write(rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: s.initializeResult(req.Params)})
	case "ping":
		s.write(rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{}})
	case "tools/list":
		s.write(rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{"tools": toolDefs()}})
	case "tools/call":
		s.handleToolCall(req)
	case "notifications/initialized", "notifications/cancelled":
		// 通知：无响应
	default:
		if notify {
			return // 未知通知按规范忽略
		}
		s.write(rpcResponse{JSONRPC: "2.0", ID: req.ID,
			Error: &rpcError{Code: -32601, Message: "method not found: " + req.Method}})
	}
}

func (s *server) initializeResult(raw json.RawMessage) map[string]any {
	var p struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	_ = json.Unmarshal(raw, &p)
	ver := latestProtocol
	if supportedProtocols[p.ProtocolVersion] {
		ver = p.ProtocolVersion
	}
	return map[string]any{
		"protocolVersion": ver,
		"capabilities": map[string]any{
			"tools": map[string]any{"listChanged": false},
		},
		"serverInfo": map[string]any{
			"name":    "serialtap",
			"title":   "serialtap",
			"version": s.opt.Version,
		},
		"instructions": "serialtap 是 USB 串口采集/调试中间件。工具均为只读：" +
			"列设备、查守护/mesh 状态、列日志文件、读日志尾部、正则检索日志、错误签名汇总。" +
			"设备参数是匹配设备目录名（即 serialtap list 的 NAME）的正则。",
	}
}

func (s *server) handleToolCall(req rpcRequest) {
	var p struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(req.Params, &p); err != nil || p.Name == "" {
		s.write(rpcResponse{JSONRPC: "2.0", ID: req.ID,
			Error: &rpcError{Code: -32602, Message: "invalid params: 需要 {name, arguments}"}})
		return
	}
	text, isErr, err := s.runTool(p.Name, p.Arguments)
	if err != nil {
		s.write(rpcResponse{JSONRPC: "2.0", ID: req.ID,
			Error: &rpcError{Code: -32602, Message: err.Error()}})
		return
	}
	s.write(rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{
		"content": []map[string]any{{"type": "text", "text": text}},
		"isError": isErr,
	}})
}

func (s *server) write(r rpcResponse) {
	b, err := json.Marshal(r)
	if err != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, _ = s.out.Write(append(b, '\n'))
}
