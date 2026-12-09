package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mickeyzzc/serialtap/internal/ctl"
)

// newTestServer: 临时日志根 + 假状态源 + 记录型 commander。
func newTestServer(t *testing.T) (*Server, *httptest.Server, *[]ctl.Request) {
	t.Helper()
	root := t.TempDir()
	devDir := filepath.Join(root, "esp32dev")
	if err := os.MkdirAll(devDir, 0o755); err != nil {
		t.Fatal(err)
	}
	serial := "[2026-09-21 10:00:00.000] boot line1\n[2026-09-21 10:00:01.000] line2\n"
	if err := os.WriteFile(filepath.Join(devDir, "serial-20260921.log"), []byte(serial), 0o644); err != nil {
		t.Fatal(err)
	}
	events := "[2026-09-21 10:00:00.000] EVT rst:0x15 reset-banner\n"
	if err := os.WriteFile(filepath.Join(devDir, "events-20260921.log"), []byte(events), 0o644); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var got []ctl.Request
	s := &Server{
		root: root,
		status: func() []ctl.DevState {
			return []ctl.DevState{{Name: "esp32dev", Tty: "COM3", Key: "k1", State: "collecting"}}
		},
		commander: func(req ctl.Request) (ctl.Response, error) {
			mu.Lock()
			got = append(got, req)
			mu.Unlock()
			if req.Cmd == "pause" {
				return ctl.Response{OK: true}, nil
			}
			return ctl.Response{OK: false, Error: "boom"}, nil
		},
	}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/":
			s.handleIndex(w, r)
		case r.URL.Path == "/panel.css":
			s.handlePanelCSS(w, r)
		case strings.HasPrefix(r.URL.Path, "/panel/"):
			s.handlePanelJS(w, r)
		case r.URL.Path == "/api/status":
			s.handleStatus(w, r)
		case r.URL.Path == "/api/config":
			s.handleConfig(w, r)
		case r.URL.Path == "/api/events":
			s.handleEvents(w, r)
		case r.URL.Path == "/api/cmd":
			s.handleCmd(w, r)
		case strings.HasPrefix(r.URL.Path, "/api/devices/"):
			s.handleDevice(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(ts.Close)
	return s, ts, &got
}

func TestStatusEnrich(t *testing.T) {
	_, ts, _ := newTestServer(t)
	resp, err := ts.Client().Get(ts.URL + "/api/status")
	if err != nil {
		t.Fatal(err)
	}
	var dto snapshotDTO
	if err := json.NewDecoder(resp.Body).Decode(&dto); err != nil {
		t.Fatal(err)
	}
	if len(dto.Devices) != 1 || dto.Devices[0].Name != "esp32dev" {
		t.Fatalf("设备载荷: %+v", dto.Devices)
	}
	d := dto.Devices[0]
	if d.SerialFile != "serial-20260921.log" || d.SerialSize != int64(len("[2026-09-21 10:00:00.000] boot line1\n[2026-09-21 10:00:01.000] line2\n")) {
		t.Errorf("serial 富化: %+v", d)
	}
	if d.EventsFile != "events-20260921.log" {
		t.Errorf("events 富化: %+v", d)
	}
}

func TestTailLineAlign(t *testing.T) {
	_, ts, _ := newTestServer(t)
	resp, err := ts.Client().Get(ts.URL + "/api/devices/esp32dev/tail?kind=serial&bytes=40")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	// bytes=40 起点落在首行中间 —— 对齐到行首丢掉残行后应恰好只剩第二行
	// （窗口更小时残行丢完返回空也是合法行为，不在此断言）
	if !strings.HasPrefix(string(b), "[2026-09-21 10:00:01.000] line2") {
		t.Errorf("tail 未对齐行首: %q", string(b))
	}
}

func TestEventsMerge(t *testing.T) {
	_, ts, _ := newTestServer(t)
	resp, err := ts.Client().Get(ts.URL + "/api/events")
	if err != nil {
		t.Fatal(err)
	}
	var out []eventsDTO
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if len(out) != 1 || out[0].Device != "esp32dev" || len(out[0].Lines) == 0 {
		t.Fatalf("事件载荷: %+v", out)
	}
	if !strings.Contains(strings.Join(out[0].Lines, "\n"), "rst:0x15") {
		t.Errorf("事件内容缺失: %+v", out[0])
	}
}

func TestCmdPassthrough(t *testing.T) {
	_, ts, got := newTestServer(t)
	body := strings.NewReader(`{"cmd":"pause","pattern":"^esp32dev$"}`)
	resp, err := ts.Client().Post(ts.URL+"/api/cmd", "application/json", body)
	if err != nil {
		t.Fatal(err)
	}
	var r ctl.Response
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		t.Fatal(err)
	}
	if !r.OK {
		t.Errorf("pause 应成功: %+v", r)
	}
	if len(*got) != 1 || (*got)[0].Pattern != "^esp32dev$" {
		t.Errorf("commander 收到: %+v", *got)
	}
	// flash 必须拒绝（面板不允许流式/长操作）
	resp2, err := ts.Client().Post(ts.URL+"/api/cmd", "application/json",
		strings.NewReader(`{"cmd":"flash"}`))
	if err != nil {
		t.Fatal(err)
	}
	if resp2.StatusCode != http.StatusBadRequest {
		t.Errorf("flash 应被拒绝，状态码 %d", resp2.StatusCode)
	}
}

func TestPathSafety(t *testing.T) {
	_, ts, _ := newTestServer(t)
	for _, bad := range []string{"..%2F..%2Fetc", "a b", "x/y"} {
		resp, err := ts.Client().Get(ts.URL + "/api/devices/" + bad + "/files")
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != http.StatusNotFound && resp.StatusCode != http.StatusBadRequest {
			t.Errorf("恶意路径 %s 未被拒绝: %d", bad, resp.StatusCode)
		}
	}
}

func TestLiveStream(t *testing.T) {
	root := t.TempDir()
	devDir := filepath.Join(root, "esp32dev")
	if err := os.MkdirAll(devDir, 0o755); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(devDir, "serial-20260921.log")
	if err := os.WriteFile(logPath, []byte("first\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := &Server{root: root}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.handleDevice(w, r)
	}))
	defer ts.Close()

	resp, err := ts.Client().Get(ts.URL + "/api/devices/esp32dev/live?kind=serial")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()

	// 消费 goroutine + channel：SSE 长连接不能阻塞读（io.ReadCloser 无 deadline 接口）
	// 跳过 ": ping" 心跳注释帧，只统计 data 帧
	type chunk struct {
		data []byte
		err  error
	}
	ch := make(chan chunk, 8)
	go func() {
		buf := make([]byte, 4096)
		var pending []byte
		for {
			n, err := resp.Body.Read(buf)
			if n > 0 {
				pending = append(pending, buf[:n]...)
				for {
					i := indexByte(pending, '\n')
					if i < 0 {
						break
					}
					line := string(pending[:i])
					pending = pending[i+1:]
					if len(line) > 0 && line[0] == ':' {
						continue // 心跳
					}
					if strings.HasPrefix(line, "data:") {
						b := make([]byte, len(line)+1)
						copy(b, line+"\n")
						ch <- chunk{b, nil}
					}
				}
			}
			if err != nil {
				ch <- chunk{nil, err}
				return
			}
		}
	}()

	// 初始尾随
	select {
	case c := <-ch:
		if !strings.Contains(string(c.data), "first") {
			t.Fatalf("初始尾随缺失: %q", string(c.data))
		}
	case <-time.After(3 * time.Second):
		t.Fatal("等待初始 SSE 事件超时")
	}

	// 追加数据 → 应在 ~1s 内以 SSE 事件到达
	f, _ := os.OpenFile(logPath, os.O_APPEND|os.O_WRONLY, 0o644)
	_, _ = f.WriteString("appended-live\n")
	_ = f.Close()

	deadline := time.After(5 * time.Second)
	for {
		select {
		case c := <-ch:
			if strings.Contains(string(c.data), "appended-live") {
				return // 通过
			}
			if c.err != nil {
				t.Fatalf("SSE 流错误: %v", c.err)
			}
		case <-deadline:
			t.Fatal("追加内容未在 SSE 流中出现")
		}
	}
}

func TestPickAddr(t *testing.T) {
	for in, want := range map[string]string{
		"":               "127.0.0.1:8801",
		"off":            "",
		"127.0.0.1:9000": "127.0.0.1:9000",
		"bad addr":       "127.0.0.1:8801",
	} {
		if got := PickAddr(in); got != want {
			t.Errorf("PickAddr(%q)=%q want %q", in, got, want)
		}
	}
}

func TestLatestFileRotation(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"serial-20260920.log", "serial-20260921.log", "serial-20260921.001.log"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	name, _, ok := latestFile(dir, "serial")
	if !ok || name != "serial-20260921.001.log" {
		t.Errorf("轮转后最新文件判定: %q ok=%v", name, ok)
	}
	if _, _, ok := latestFile(dir, "events"); ok {
		t.Error("不存在的通道不应命中")
	}
}

func TestIndexServed(t *testing.T) {
	_, ts, _ := newTestServer(t)
	resp, err := ts.Client().Get(ts.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("index 状态码 %d", resp.StatusCode)
	}
	if resp.Header.Get("Content-Type") != "text/html; charset=utf-8" {
		t.Errorf("Content-Type: %s", resp.Header.Get("Content-Type"))
	}
}

// TestPanelAssetsServed: 拆模块后的资源路由——CSS/JS 独立提供且 no-store
// （旧模块不能被浏览器缓存端出来），不存在的模块与非 .js 路径一律 404。
func TestPanelAssetsServed(t *testing.T) {
	_, ts, _ := newTestServer(t)
	for _, c := range []struct{ path, ctype string }{
		{"/panel.css", "text/css; charset=utf-8"},
		{"/panel/app.js", "text/javascript; charset=utf-8"},
		{"/panel/core.js", "text/javascript; charset=utf-8"},
	} {
		resp, err := ts.Client().Get(ts.URL + c.path)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Errorf("%s 状态码 %d", c.path, resp.StatusCode)
		}
		if got := resp.Header.Get("Content-Type"); got != c.ctype {
			t.Errorf("%s Content-Type: %s", c.path, got)
		}
		if got := resp.Header.Get("Cache-Control"); got != "no-store" {
			t.Errorf("%s Cache-Control: %s", c.path, got)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if len(body) == 0 {
			t.Errorf("%s 空响应", c.path)
		}
	}
	for _, p := range []string{"/panel/nope.js", "/panel/app.css", "/panel/"} {
		resp, err := ts.Client().Get(ts.URL + p)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s 应为 404，得到 %d", p, resp.StatusCode)
		}
	}
}

func TestServeFiles(t *testing.T) {
	root := t.TempDir()
	dev := filepath.Join(root, "dev1")
	if err := os.MkdirAll(dev, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dev, "serial-20260920.log"), []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dev, "serial-20260921.log"), []byte("b\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dev, "notes.txt"), []byte("x"), 0o644); err != nil { // 非 .log 应被过滤
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dev, "subdir"), 0o755); err != nil { // 目录应被过滤
		t.Fatal(err)
	}
	s := &Server{root: root}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.handleDevice(w, r)
	}))
	defer ts.Close()

	resp, err := ts.Client().Get(ts.URL + "/api/devices/dev1/files")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("files 状态码 = %d", resp.StatusCode)
	}
	var ents []fileEntry
	if err := json.NewDecoder(resp.Body).Decode(&ents); err != nil {
		t.Fatal(err)
	}
	if len(ents) != 2 || ents[0].Name != "serial-20260921.log" || ents[1].Name != "serial-20260920.log" {
		t.Fatalf("文件列表应只含 .log 且按名倒序: %+v", ents)
	}

	// 未知设备 → 404；坏 action → 400
	for _, c := range []struct {
		path string
		want int
	}{{"/api/devices/nobody/files", 404}, {"/api/devices/dev1/bad", 400}, {"/api/devices/dev1", 400}} {
		resp, err := ts.Client().Get(ts.URL + c.path)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != c.want {
			t.Fatalf("GET %s = %d, want %d", c.path, resp.StatusCode, c.want)
		}
	}
	// 直接走 serveFiles 的读目录失败分支（500）
	w := httptest.NewRecorder()
	s.serveFiles(w, filepath.Join(root, "gone"))
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("坏目录应 500, got %d", w.Code)
	}
}

func TestHandleCmdErrors(t *testing.T) {
	s := &Server{root: t.TempDir()} // commander 为 nil → 503
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.handleCmd(w, r)
	}))
	defer ts.Close()
	client := ts.Client()

	resp, err := client.Get(ts.URL + "/api/cmd")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("GET /api/cmd = %d, want 405", resp.StatusCode)
	}

	resp, err = client.Post(ts.URL+"/api/cmd", "application/json", strings.NewReader(`{"cmd":"status"}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("无 commander 应 503, got %d", resp.StatusCode)
	}

	// 有 commander：坏 JSON / 非白名单命令 / commander 错误 / 正常透传
	s2 := &Server{root: t.TempDir(), commander: func(req ctl.Request) (ctl.Response, error) {
		if req.Cmd == "pause" {
			return ctl.Response{}, fmt.Errorf("boom")
		}
		return ctl.Response{OK: true, Line: "done"}, nil
	}}
	ts2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s2.handleCmd(w, r)
	}))
	defer ts2.Close()

	resp, err = client.Post(ts2.URL+"/api/cmd", "application/json", strings.NewReader("{bad json"))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("坏 JSON 应 400, got %d", resp.StatusCode)
	}

	resp, err = client.Post(ts2.URL+"/api/cmd", "application/json", strings.NewReader(`{"cmd":"flash"}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("面板不 allowed 的命令应 400, got %d", resp.StatusCode)
	}

	for _, body := range []string{`{"cmd":"pause"}`, `{"cmd":"resume"}`} {
		resp, err = client.Post(ts2.URL+"/api/cmd", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		var out map[string]any
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s = %d, want 200", body, resp.StatusCode)
		}
		if body == `{"cmd":"pause"}` {
			if ok, _ := out["ok"].(bool); ok {
				t.Fatal("commander 错误应回 ok:false")
			}
		} else if ok, _ := out["ok"].(bool); !ok {
			t.Fatal("正常命令应回 ok:true")
		}
	}
}

// TestAPIGuardHostOrigin: /api/ 的 Host/Origin 校验（CSRF/DNS rebinding 收口）。
// 回环绑定时 Host 必须命中白名单；任意绑定下恶意 Origin 一律 403；非回环
// 绑定保留 LAN 暴露的文档化行为（不强制 Host）但 Origin 规则仍生效。
func TestAPIGuardHostOrigin(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"ok": true})
	})
	newTS := func(addr string) *httptest.Server {
		ts := httptest.NewServer(apiGuard(addr, ok))
		t.Cleanup(ts.Close)
		return ts
	}
	get := func(ts *httptest.Server, host, origin string) int {
		req, err := http.NewRequest("GET", ts.URL+"/api/status", nil)
		if err != nil {
			t.Fatal(err)
		}
		if host != "" {
			req.Host = host
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		return resp.StatusCode
	}

	loop := newTS("127.0.0.1:8801")
	for _, tt := range []struct {
		name, host, origin string
		want               int
	}{
		{"本机 Host 无 Origin", "127.0.0.1:8801", "", 200},
		{"localhost 带端口", "localhost:8801", "", 200},
		{"裸 localhost", "localhost", "", 200},
		{"IPv6 回环", "[::1]:8801", "", 200},
		{"恶意 Host", "evil.example", "", 403},
		{"恶意 Host + 伪装 Origin", "evil.example", "http://127.0.0.1:8801", 403},
		{"好 Host + 恶意 Origin", "127.0.0.1:8801", "http://evil.example", 403},
		{"好 Host + null Origin（沙箱页）", "127.0.0.1:8801", "null", 403},
		{"好 Host + 回环 Origin 异端口", "127.0.0.1:8801", "http://127.0.0.1:9999", 200},
	} {
		if got := get(loop, tt.host, tt.origin); got != tt.want {
			t.Errorf("%s: got %d, want %d", tt.name, got, tt.want)
		}
	}

	// 非回环绑定（LAN 暴露是用户显式选择）：不强制 Host，Origin 仍拦
	lan := newTS("0.0.0.0:8801")
	if got := get(lan, "evil.example", ""); got != 200 {
		t.Errorf("LAN 绑定不应强制 Host: got %d, want 200", got)
	}
	if got := get(lan, "", "http://evil.example"); got != 403 {
		t.Errorf("LAN 绑定仍应拦恶意 Origin: got %d, want 403", got)
	}
}

// TestFlashRequiresCustomHeader: /api/flash 必须带 X-serialtap: 1（multipart
// 简单请求绕过 CORS 预检，自定义头是第二道 CSRF 防线）。带头后应穿透到
// handler 正常校验路径（缺 pattern → 400，而非 403）。
func TestFlashRequiresCustomHeader(t *testing.T) {
	s := &Server{root: t.TempDir()}
	ts := httptest.NewServer(http.HandlerFunc(s.handleFlash))
	defer ts.Close()

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("pattern", "^x$")
	_ = mw.Close()

	post := func(hdr string) int {
		req, _ := http.NewRequest("POST", ts.URL+"/api/flash", bytes.NewReader(buf.Bytes()))
		req.Header.Set("Content-Type", mw.FormDataContentType())
		if hdr != "" {
			req.Header.Set("X-serialtap", hdr)
		}
		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if got := post(""); got != http.StatusForbidden {
		t.Errorf("缺 X-serialtap 应 403: got %d", got)
	}
	if got := post("0"); got != http.StatusForbidden {
		t.Errorf("X-serialtap 错值应 403: got %d", got)
	}
	if got := post("1"); got != http.StatusServiceUnavailable && got != http.StatusBadRequest {
		// 带头 → 穿透到 handler：无 flasher 503（有 flasher 时缺 bins 400）
		t.Errorf("带头应穿透到 handler（503/400）: got %d", got)
	}
}

// TestConfigEndpoint: /api/config 只读配置速览。未注入 = ok:false（前端隐藏
// 配置入口）；注入 = 原样透出（脱敏在 cli 层组装时完成，web 不理解 config）。
func TestConfigEndpoint(t *testing.T) {
	s, ts, _ := newTestServer(t)
	resp, err := ts.Client().Get(ts.URL + "/api/config")
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if ok, _ := out["ok"].(bool); ok {
		t.Fatal("未注入 info 应 ok:false")
	}

	s.info = map[string]any{"version": "9.9.9", "mesh": map[string]any{"key_fp": "abcd1234"}}
	resp, err = ts.Client().Get(ts.URL + "/api/config")
	if err != nil {
		t.Fatal(err)
	}
	out = nil
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if ok, _ := out["ok"].(bool); !ok {
		t.Fatal("注入 info 后应 ok:true")
	}
	cfg, _ := out["config"].(map[string]any)
	if cfg == nil || cfg["version"] != "9.9.9" {
		t.Fatalf("config 载荷: %+v", out)
	}
}
