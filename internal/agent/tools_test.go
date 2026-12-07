package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/mickeyzzc/serialtap/internal/ctl"
	"github.com/mickeyzzc/serialtap/internal/testutil"
)

func writeDevLog(t *testing.T, root, dev, name, content string) {
	t.Helper()
	dir := filepath.Join(root, dev)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// sockPath: 与 ctl/cli 测试同规则——darwin 的 sun_path 上限 104 字节，
// t.TempDir() 路径太长，改用 /tmp 短路径。
func sockPath(t *testing.T, name string) string {
	t.Helper()
	if runtime.GOOS == "darwin" {
		p := filepath.Join("/tmp", fmt.Sprintf("serialtap-agent-test-%d-%s.sock", os.Getpid(), name))
		t.Cleanup(func() { _ = os.Remove(p) })
		return p
	}
	return filepath.Join(t.TempDir(), name+".sock")
}

func startFakeCtl(t *testing.T, h ctl.Handler) string {
	t.Helper()
	sock := sockPath(t, "ctl")
	srv, err := ctl.Listen(sock)
	if err != nil {
		t.Fatal(err)
	}
	go srv.Serve(h)
	t.Cleanup(srv.Close)
	return sock
}

func newServer(root, sock string) *server {
	return &server{opt: Options{Root: root, Version: "test", Sock: sock}}
}

func call(t *testing.T, s *server, name, args string) (string, bool) {
	t.Helper()
	text, isErr, err := s.runTool(name, json.RawMessage(args))
	if err != nil {
		t.Fatalf("%s 协议错误: %v", name, err)
	}
	return text, isErr
}

func decodeText[T any](t *testing.T, text string) T {
	t.Helper()
	var v T
	if err := json.Unmarshal([]byte(text), &v); err != nil {
		t.Fatalf("工具输出不是 JSON: %v\n%s", err, text)
	}
	return v
}

func TestToolListLogs(t *testing.T) {
	root := t.TempDir()
	writeDevLog(t, root, "alpha", "serial-20260101.log", "a\n")
	writeDevLog(t, root, "alpha", "events-20260101.log", "e\n")
	writeDevLog(t, root, "beta", "serial-20260101.log", "b\n")

	type fileEntry struct {
		Device string `json:"device"`
		Kind   string `json:"kind"`
	}
	type filesOut struct {
		Files []fileEntry `json:"files"`
	}

	s := newServer(root, "")
	text, isErr := call(t, s, "serialtap_list_logs", `{}`)
	if isErr {
		t.Fatalf("isErr: %s", text)
	}
	got := decodeText[filesOut](t, text)
	if len(got.Files) != 3 {
		t.Fatalf("files = %+v", got.Files)
	}

	text, _ = call(t, s, "serialtap_list_logs", `{"device":"^beta$","kind":"serial"}`)
	got = decodeText[filesOut](t, text)
	if len(got.Files) != 1 || got.Files[0].Device != "beta" {
		t.Fatalf("filtered = %+v", got.Files)
	}

	text, isErr = call(t, s, "serialtap_list_logs", `{"kind":"bogus"}`)
	if !isErr {
		t.Fatalf("非法 kind 应报错: %s", text)
	}
	text, isErr = call(t, s, "serialtap_list_logs", `{"device":"("}`)
	if !isErr {
		t.Fatalf("非法正则应报错: %s", text)
	}
}

func TestToolTailLogs(t *testing.T) {
	root := t.TempDir()
	var b strings.Builder
	for i := 1; i <= 10; i++ {
		fmt.Fprintf(&b, "line %d\n", i)
	}
	writeDevLog(t, root, "alpha", "serial-20260101.log", b.String())

	s := newServer(root, "")
	text, isErr := call(t, s, "serialtap_tail_logs", `{"lines":2,"grep":"line 9"}`)
	if isErr {
		t.Fatalf("isErr: %s", text)
	}
	got := decodeText[struct {
		Lines []struct {
			Text string `json:"text"`
		} `json:"lines"`
	}](t, text)
	if len(got.Lines) != 1 || got.Lines[0].Text != "line 9" {
		t.Fatalf("lines = %+v", got.Lines)
	}

	text, isErr = call(t, s, "serialtap_tail_logs", `{"grep":"("}`)
	if !isErr {
		t.Fatalf("非法 grep 应报错: %s", text)
	}
}

func TestToolSearchLogs(t *testing.T) {
	root := t.TempDir()
	writeDevLog(t, root, "alpha", "serial-20260101.log", "ok\nERROR one\nok\nERROR two\n")

	s := newServer(root, "")
	text, isErr := call(t, s, "serialtap_search_logs", `{"pattern":"ERROR","max":1}`)
	if isErr {
		t.Fatalf("isErr: %s", text)
	}
	got := decodeText[struct {
		Matches []struct {
			Device string `json:"device"`
			LineNo int    `json:"line"`
			Text   string `json:"text"`
		} `json:"matches"`
	}](t, text)
	if len(got.Matches) != 1 || got.Matches[0].LineNo != 2 || got.Matches[0].Device != "alpha" {
		t.Fatalf("matches = %+v", got.Matches)
	}

	for _, args := range []string{`{}`, `{"pattern":"("}`} {
		if text, isErr := call(t, s, "serialtap_search_logs", args); !isErr {
			t.Fatalf("args %s 应报错: %s", args, text)
		}
	}
}

func TestToolAnalyzeLogs(t *testing.T) {
	root := t.TempDir()
	writeDevLog(t, root, "alpha", "serial-20260101.log",
		"boot\nGuru Meditation Error: Core 0 panic'ed\nrst:0x1 (POWERON_RESET)\n")

	s := newServer(root, "")
	text, isErr := call(t, s, "serialtap_analyze_logs", `{"device":"alpha"}`)
	if isErr {
		t.Fatalf("isErr: %s", text)
	}
	for _, want := range []string{"guru-meditation", "reset-banner"} {
		if !strings.Contains(text, want) {
			t.Fatalf("汇总缺 %s:\n%s", want, text)
		}
	}

	empty := newServer(t.TempDir(), "")
	if text, isErr := call(t, empty, "serialtap_analyze_logs", `{}`); !isErr {
		t.Fatalf("无日志应报错: %s", text)
	}
}

func TestToolDaemonStatus(t *testing.T) {
	sock := startFakeCtl(t, func(req ctl.Request, respond func(ctl.Response)) {
		switch req.Cmd {
		case "status":
			if req.Peer != "" {
				respond(ctl.Response{OK: true, Devices: []ctl.DevState{{Name: "remote", State: "collecting"}}})
				return
			}
			respond(ctl.Response{OK: true, Access: "ro",
				Devices: []ctl.DevState{{Name: "local", Tty: "/dev/x", State: "collecting"}}})
		case "mesh":
			respond(ctl.Response{OK: true, Peers: []ctl.PeerStatus{{Name: "peer1", State: "online"}}})
		default:
			respond(ctl.Response{OK: false, Error: "unknown cmd"})
		}
	})

	s := newServer(t.TempDir(), sock)
	text, isErr := call(t, s, "serialtap_daemon_status", `{}`)
	if isErr {
		t.Fatalf("isErr: %s", text)
	}
	var st struct {
		Access  string `json:"access"`
		Devices []struct {
			Name string `json:"name"`
		} `json:"devices"`
	}
	if err := json.Unmarshal([]byte(text), &st); err != nil {
		t.Fatal(err)
	}
	if st.Access != "ro" || len(st.Devices) != 1 || st.Devices[0].Name != "local" {
		t.Fatalf("status = %+v", st)
	}

	text, _ = call(t, s, "serialtap_daemon_status", `{"peer":"node2"}`)
	if !strings.Contains(text, "remote") {
		t.Fatalf("peer status = %s", text)
	}

	text, isErr = call(t, s, "serialtap_mesh_status", `{}`)
	if isErr || !strings.Contains(text, "peer1") {
		t.Fatalf("mesh = %s (isErr=%v)", text, isErr)
	}

	// 守护未运行：连不上 socket → 工具级错误
	off := newServer(t.TempDir(), filepath.Join(t.TempDir(), "nope.sock"))
	if text, isErr := call(t, off, "serialtap_daemon_status", `{}`); !isErr {
		t.Fatalf("无守护应报错: %s", text)
	}
}

func TestToolListDevices(t *testing.T) {
	s := newServer(t.TempDir(), "")
	text, isErr := call(t, s, "serialtap_list_devices", `{}`)
	if isErr {
		t.Fatalf("isErr: %s", text)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatal(err)
	}
	if _, ok := out["devices"]; !ok {
		t.Fatalf("缺 devices 字段: %s", text)
	}
}

func TestToolTailLogsEventsKind(t *testing.T) {
	root := t.TempDir()
	writeDevLog(t, root, "alpha", "serial-20260101.log", "serial-line\n")
	writeDevLog(t, root, "alpha", "events-20260101.log", "event-line\n")

	s := newServer(root, "")
	text, isErr := call(t, s, "serialtap_tail_logs", `{"kind":"events"}`)
	if isErr {
		t.Fatalf("isErr: %s", text)
	}
	if !strings.Contains(text, "event-line") || strings.Contains(text, "serial-line") {
		t.Fatalf("events tail = %s", text)
	}

	// tail/search 只支持单通道；all 留给 list_logs
	if text, isErr := call(t, s, "serialtap_tail_logs", `{"kind":"all"}`); !isErr {
		t.Fatalf("kind=all 应报错: %s", text)
	}
	if text, isErr := call(t, s, "serialtap_search_logs", `{"pattern":"x","kind":"bogus"}`); !isErr {
		t.Fatalf("非法 kind 应报错: %s", text)
	}
}

func TestToolDecodeBacktrace(t *testing.T) {
	a2l := testutil.FakeTool(t)
	t.Setenv("FAKE_EXIT", "0")
	t.Setenv("FAKE_OUT", "panic_handler at main.c:42")

	root := t.TempDir()
	writeDevLog(t, root, "alpha", "serial-20260101.log",
		"boot\nBacktrace: 0x400D0C5A:0x3FFB7D40 0x4008C71E:0x3FFB7D60\n")
	elf := filepath.Join(t.TempDir(), "fw.elf")
	if err := os.WriteFile(elf, []byte("ELF"), 0o644); err != nil {
		t.Fatal(err)
	}

	s := newServer(root, "")
	text, isErr := call(t, s, "serialtap_decode_backtrace",
		fmt.Sprintf(`{"device":"alpha","elf":%q,"addr2line":%q}`, elf, a2l))
	if isErr {
		t.Fatalf("isErr: %s", text)
	}
	if !strings.Contains(text, "panic_handler at main.c:42") {
		t.Fatalf("decode = %s", text)
	}

	// elf 省略走配置 elf_map；log 用相对 root 的路径
	s.opt.ElfMap = map[string]string{"alpha": elf}
	text, isErr = call(t, s, "serialtap_decode_backtrace",
		fmt.Sprintf(`{"log":"alpha/serial-20260101.log","addr2line":%q}`, a2l))
	if isErr || !strings.Contains(text, "main.c:42") {
		t.Fatalf("decode via elf_map = %s (isErr=%v)", text, isErr)
	}

	if text, isErr := call(t, s, "serialtap_decode_backtrace", `{}`); !isErr {
		t.Fatalf("缺 log/device 应报错: %s", text)
	}
	noMap := newServer(root, "")
	if text, isErr := call(t, noMap, "serialtap_decode_backtrace",
		fmt.Sprintf(`{"device":"alpha","addr2line":%q}`, a2l)); !isErr {
		t.Fatalf("无 elf 映射应报错: %s", text)
	}
	if text, isErr := call(t, s, "serialtap_decode_backtrace", `{"device":"nope"}`); !isErr {
		t.Fatalf("无日志应报错: %s", text)
	}
}

func TestToolUnknownAndBadArgs(t *testing.T) {
	s := newServer(t.TempDir(), "")
	if _, _, err := s.runTool("nope", nil); err == nil {
		t.Fatal("未知工具应返回协议错误")
	}
	if text, isErr := call(t, s, "serialtap_tail_logs", `[]`); !isErr {
		t.Fatalf("数组参数应报错: %s", text)
	}
}
