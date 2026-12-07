package agent

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"

	"github.com/mickeyzzc/serialtap/internal/analyze"
	"github.com/mickeyzzc/serialtap/internal/config"
	"github.com/mickeyzzc/serialtap/internal/ctl"
	"github.com/mickeyzzc/serialtap/internal/device"
	"github.com/mickeyzzc/serialtap/internal/logquery"
)

type toolDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

func prop(typ, desc string) map[string]any {
	return map[string]any{"type": typ, "description": desc}
}

func obj(props map[string]any, required ...string) map[string]any {
	m := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		m["required"] = required
	}
	return m
}

// toolDefs: 只读调研工具集。写操作（flash/pause/...)刻意不暴露——agent 调研
// 不应改变现场；需要操作时由人执行 CLI。
func toolDefs() []toolDef {
	return []toolDef{
		{
			Name:        "serialtap_list_devices",
			Description: "列出本机当前 USB 串口设备及稳定身份（tty、设备名、VID:PID、by-id、by-path key）。",
			InputSchema: obj(map[string]any{}),
		},
		{
			Name:        "serialtap_daemon_status",
			Description: "查询运行中的 serialtap 守护进程：各设备采集状态（collecting/paused/...）、代理会话、身份摘要。可选 peer 查 mesh 远端节点。",
			InputSchema: obj(map[string]any{
				"peer": prop("string", "mesh 远端节点名/ID 前缀/host:port（省略 = 本机）"),
			}),
		},
		{
			Name:        "serialtap_mesh_status",
			Description: "mesh 全网聚合视图：所有 peer 节点（在线/离线、延迟）及其挂载的串口设备。",
			InputSchema: obj(map[string]any{}),
		},
		{
			Name:        "serialtap_list_logs",
			Description: "列出日志根目录下已归档的日志文件（按设备分组、新→旧），含大小与通道 serial/events。",
			InputSchema: obj(map[string]any{
				"device": prop("string", "设备名正则（省略 = 全部）"),
				"kind":   prop("string", "通道：serial | events | all（省略 = all）"),
			}),
		},
		{
			Name:        "serialtap_tail_logs",
			Description: "读取每个匹配设备最新日志的尾部若干行（毫秒时间戳原文），可按正则过滤。适合先看现场最近发生了什么。",
			InputSchema: obj(map[string]any{
				"device": prop("string", "设备名正则（省略 = 全部）"),
				"kind":   prop("string", "日志通道：serial（默认，全量串口流）| events（签名命中与采集器生命周期）"),
				"lines":  prop("integer", "每设备返回的最大行数（默认 100，上限 2000）"),
				"grep":   prop("string", "只保留匹配该正则的行（省略 = 不过滤）"),
			}),
		},
		{
			Name:        "serialtap_search_logs",
			Description: "在所有匹配设备的日志里正则检索，从最新文件往旧扫，返回命中行（含文件与行号）。",
			InputSchema: obj(map[string]any{
				"pattern": prop("string", "要搜索的正则（必填）"),
				"device":  prop("string", "设备名正则（省略 = 全部）"),
				"kind":    prop("string", "日志通道：serial（默认）| events"),
				"max":     prop("integer", "最多返回命中数（默认 200，上限 500）"),
			}, "pattern"),
		},
		{
			Name:        "serialtap_analyze_logs",
			Description: "对匹配设备的历史日志做错误签名汇总（reset banner、Guru Meditation、WDT、lwIP 等）：次数、首末时间、样本行。",
			InputSchema: obj(map[string]any{
				"device":     prop("string", "设备名正则（省略 = 全部）"),
				"show_lines": prop("boolean", "是否附命中样本行（默认 false）"),
			}),
		},
		{
			Name:        "serialtap_decode_backtrace",
			Description: "把日志里的 Backtrace 地址帧用 addr2line 解码成 函数/文件:行号（只读）。log 省略时取 device 最新 serial 日志；elf 省略时按配置 elf_map[设备名] 解析。",
			InputSchema: obj(map[string]any{
				"device":    prop("string", "设备名正则（log 省略时用其最新日志）"),
				"log":       prop("string", "日志文件路径（绝对，或相对日志根目录）"),
				"elf":       prop("string", "固件 .elf 路径（省略 = 配置 elf_map）"),
				"addr2line": prop("string", "addr2line 可执行文件（省略 = 自动发现）"),
			}),
		},
	}
}

// runTool: 执行工具。返回 (文本结果, 是否工具级错误, 协议级错误)。
// 未知工具/参数结构错 → 协议错误；执行失败（设备不存在、无日志等）→ isError。
func (s *server) runTool(name string, raw json.RawMessage) (string, bool, error) {
	switch name {
	case "serialtap_list_devices":
		return s.toolListDevices()
	case "serialtap_daemon_status":
		return s.toolDaemonStatus(raw)
	case "serialtap_mesh_status":
		return s.toolMeshStatus()
	case "serialtap_list_logs":
		return s.toolListLogs(raw)
	case "serialtap_tail_logs":
		return s.toolTailLogs(raw)
	case "serialtap_search_logs":
		return s.toolSearchLogs(raw)
	case "serialtap_analyze_logs":
		return s.toolAnalyzeLogs(raw)
	case "serialtap_decode_backtrace":
		return s.toolDecodeBacktrace(raw)
	default:
		return "", false, fmt.Errorf("未知工具: %s", name)
	}
}

func decodeArgs(raw json.RawMessage, v any) error {
	if len(raw) == 0 {
		raw = []byte("{}")
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return fmt.Errorf("参数解析失败: %w", err)
	}
	return nil
}

func prettyJSON(v any) string {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Sprintf("%v", v)
	}
	return string(b)
}

func (s *server) sock() string {
	if s.opt.Sock != "" {
		return s.opt.Sock
	}
	return ctl.DefaultSocketPath()
}

func (s *server) toolListDevices() (string, bool, error) {
	excl, _ := device.CompilePatterns(s.opt.Exclude)
	infos, err := device.Enumerate(excl, s.opt.Names)
	if err != nil {
		return "枚举设备失败: " + err.Error(), true, nil
	}
	if infos == nil {
		infos = []device.DeviceInfo{}
	}
	return prettyJSON(map[string]any{"devices": infos}), false, nil
}

func (s *server) toolDaemonStatus(raw json.RawMessage) (string, bool, error) {
	var a struct {
		Peer string `json:"peer"`
	}
	if err := decodeArgs(raw, &a); err != nil {
		return err.Error(), true, nil
	}
	var resp ctl.Response
	err := ctl.Send(s.sock(), ctl.Request{Cmd: "status", Peer: a.Peer}, func(r ctl.Response) bool {
		resp = r
		return true
	})
	if err != nil {
		return "连不上守护进程: " + err.Error(), true, nil
	}
	if !resp.OK {
		return resp.Error, true, nil
	}
	devs := resp.Devices
	if devs == nil {
		devs = []ctl.DevState{}
	}
	return prettyJSON(map[string]any{"access": resp.Access, "devices": devs}), false, nil
}

func (s *server) toolMeshStatus() (string, bool, error) {
	var resp ctl.Response
	err := ctl.Send(s.sock(), ctl.Request{Cmd: "mesh"}, func(r ctl.Response) bool {
		resp = r
		return true
	})
	if err != nil {
		return "连不上守护进程: " + err.Error(), true, nil
	}
	if !resp.OK {
		return resp.Error, true, nil
	}
	peers := resp.Peers
	if peers == nil {
		peers = []ctl.PeerStatus{}
	}
	return prettyJSON(map[string]any{"peers": peers}), false, nil
}

func (s *server) toolListLogs(raw json.RawMessage) (string, bool, error) {
	var a struct {
		Device string `json:"device"`
		Kind   string `json:"kind"`
	}
	if err := decodeArgs(raw, &a); err != nil {
		return err.Error(), true, nil
	}
	if a.Kind != "" && a.Kind != "all" && a.Kind != "serial" && a.Kind != "events" {
		return "kind 只能是 serial | events | all", true, nil
	}
	re, err := logquery.Compile(a.Device, "device")
	if err != nil {
		return err.Error(), true, nil
	}
	files, err := logquery.Files(s.opt.Root, re, a.Kind)
	if err != nil {
		return "读取日志目录失败: " + err.Error(), true, nil
	}
	if files == nil {
		files = []logquery.FileInfo{}
	}
	return prettyJSON(map[string]any{"root": s.opt.Root, "files": files}), false, nil
}

func (s *server) toolTailLogs(raw json.RawMessage) (string, bool, error) {
	var a struct {
		Device string `json:"device"`
		Kind   string `json:"kind"`
		Lines  int    `json:"lines"`
		Grep   string `json:"grep"`
	}
	if err := decodeArgs(raw, &a); err != nil {
		return err.Error(), true, nil
	}
	if a.Lines <= 0 {
		a.Lines = 100
	}
	if a.Lines > 2000 {
		a.Lines = 2000
	}
	devRe, err := logquery.Compile(a.Device, "device")
	if err != nil {
		return err.Error(), true, nil
	}
	grep, err := logquery.Compile(a.Grep, "grep")
	if err != nil {
		return err.Error(), true, nil
	}
	lines, err := logquery.Tail(s.opt.Root, devRe, a.Kind, a.Lines, grep)
	if err != nil {
		return "读取日志失败: " + err.Error(), true, nil
	}
	if lines == nil {
		lines = []logquery.Line{}
	}
	return prettyJSON(map[string]any{"root": s.opt.Root, "lines": lines}), false, nil
}

func (s *server) toolSearchLogs(raw json.RawMessage) (string, bool, error) {
	var a struct {
		Pattern string `json:"pattern"`
		Device  string `json:"device"`
		Kind    string `json:"kind"`
		Max     int    `json:"max"`
	}
	if err := decodeArgs(raw, &a); err != nil {
		return err.Error(), true, nil
	}
	if a.Pattern == "" {
		return "pattern 不能为空", true, nil
	}
	pat, err := regexp.Compile(a.Pattern)
	if err != nil {
		return "pattern 正则无效: " + err.Error(), true, nil
	}
	if a.Max <= 0 {
		a.Max = 200
	}
	if a.Max > 500 {
		a.Max = 500
	}
	devRe, err := logquery.Compile(a.Device, "device")
	if err != nil {
		return err.Error(), true, nil
	}
	lines, err := logquery.Search(s.opt.Root, devRe, a.Kind, pat, a.Max)
	if err != nil {
		return "检索失败: " + err.Error(), true, nil
	}
	if lines == nil {
		lines = []logquery.Line{}
	}
	return prettyJSON(map[string]any{"root": s.opt.Root, "matches": lines}), false, nil
}

// analyzeMaxFiles: 单次汇总最多扫描的文件数（新→旧），防止超大归档拖死工具调用。
const analyzeMaxFiles = 50

func (s *server) toolAnalyzeLogs(raw json.RawMessage) (string, bool, error) {
	var a struct {
		Device    string `json:"device"`
		ShowLines bool   `json:"show_lines"`
	}
	if err := decodeArgs(raw, &a); err != nil {
		return err.Error(), true, nil
	}
	devRe, err := logquery.Compile(a.Device, "device")
	if err != nil {
		return err.Error(), true, nil
	}
	files, err := logquery.Files(s.opt.Root, devRe, "serial")
	if err != nil {
		return "读取日志目录失败: " + err.Error(), true, nil
	}
	if len(files) == 0 {
		return "（没有匹配的日志文件）", true, nil
	}
	if len(files) > analyzeMaxFiles {
		files = files[:analyzeMaxFiles]
	}
	var buf bytes.Buffer
	if err := analyze.Logs(&buf, logquery.Paths(files), a.ShowLines); err != nil {
		return "签名汇总失败: " + err.Error(), true, nil
	}
	return buf.String(), false, nil
}

// toolDecodeBacktrace: Backtrace 地址帧 → addr2line 解码。只读：不碰串口，
// 只读日志与 elf；输出经缓冲返回，绝不写进程 stdout（MCP 协议帧专用）。
func (s *server) toolDecodeBacktrace(raw json.RawMessage) (string, bool, error) {
	var a struct {
		Device    string `json:"device"`
		Log       string `json:"log"`
		Elf       string `json:"elf"`
		Addr2line string `json:"addr2line"`
	}
	if err := decodeArgs(raw, &a); err != nil {
		return err.Error(), true, nil
	}
	logPath := a.Log
	if logPath == "" {
		if a.Device == "" {
			return "需要 log 路径或 device 正则", true, nil
		}
		devRe, err := logquery.Compile(a.Device, "device")
		if err != nil {
			return err.Error(), true, nil
		}
		files, err := logquery.Files(s.opt.Root, devRe, "serial")
		if err != nil {
			return "读取日志目录失败: " + err.Error(), true, nil
		}
		if len(files) == 0 {
			return "没有匹配的日志文件: " + a.Device, true, nil
		}
		logPath = files[0].Path // 设备内最新
	} else if !filepath.IsAbs(logPath) {
		logPath = filepath.Join(s.opt.Root, logPath)
	}
	var buf bytes.Buffer
	err := analyze.DecodeBacktraceTo(&buf, logPath, a.Elf, a.Addr2line,
		config.Config{ElfMap: s.opt.ElfMap})
	if err != nil {
		return "解码失败: " + err.Error(), true, nil
	}
	return buf.String(), false, nil
}
