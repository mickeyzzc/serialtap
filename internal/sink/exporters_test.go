package sink

import (
	"bufio"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mickeyzzc/serialtap/internal/config"
)

// TestHTTPExporters: 每种 HTTP 后端走真实 HTTP 请求，断言端点/头/负载关键片段。
func TestHTTPExporters(t *testing.T) {
	now := time.Date(2026, 12, 9, 10, 0, 0, 123456789, time.UTC)
	nano := strconv.FormatInt(now.UnixNano(), 10)
	rec := Record{Time: now, Device: "alpha", Channel: "serial", Message: "hello http"}

	cases := []struct {
		name     string
		spec     config.SinkConfig
		urlPath  string // 附加在测试服务器 URL 后的路径（用于 datadog 这类整 URL 型）
		recs     []Record
		wantPath string
		wantCT   string
		wantBody []string
		wantHdr  map[string]string
	}{
		{
			name: "loki", spec: config.SinkConfig{Type: "loki", Tenant: "t1", Labels: map[string]string{"env": "test"}},
			recs: []Record{rec}, wantPath: "/loki/api/v1/push", wantCT: "application/json",
			wantBody: []string{`"streams"`, `"env":"test"`, `"job":"serialtap"`, `"device":"alpha"`, `"hello http"`, `["` + nano + `"`},
			wantHdr:  map[string]string{"X-Scope-OrgID": "t1"},
		},
		{
			name: "victorialogs", spec: config.SinkConfig{Type: "victorialogs", Labels: map[string]string{"env": "test"}},
			recs: []Record{rec}, wantPath: "/insert/jsonline", wantCT: "application/stream+json",
			wantBody: []string{`"_msg":"hello http"`, `"_time":"2026-12-09T10:00:00.123456789Z"`, `"host":"bench-host"`, `"device":"alpha"`, `"env":"test"`},
		},
		{
			name: "elasticsearch", spec: config.SinkConfig{Type: "elasticsearch", Index: "cam-logs"},
			recs: []Record{rec, rec}, wantPath: "/_bulk", wantCT: "application/x-ndjson",
			wantBody: []string{`{"create":{"_index":"cam-logs"}}`, `"@timestamp":"2026-12-09T10:00:00.123456789Z"`, `"message":"hello http"`},
		},
		{
			name: "graylog", spec: config.SinkConfig{Type: "graylog", Labels: map[string]string{"env": "test"}},
			recs: []Record{rec}, wantPath: "/gelf", wantCT: "application/json",
			wantBody: []string{`"version":"1.1"`, `"short_message":"hello http"`, `"_device":"alpha"`, `"_channel":"serial"`, `"_env":"test"`},
		},
		{
			name: "splunk", spec: config.SinkConfig{Type: "splunk-hec", Token: "tok123"},
			recs: []Record{rec}, wantPath: "/services/collector/event", wantCT: "application/json",
			wantBody: []string{`"sourcetype":"serialtap"`, `"message":"hello http"`, `"source":"serialtap"`},
			wantHdr:  map[string]string{"Authorization": "Splunk tok123"},
		},
		{
			name: "otlp", spec: config.SinkConfig{Type: "otlp-http", Labels: map[string]string{"env": "test"}},
			recs: []Record{rec}, wantPath: "/v1/logs", wantCT: "application/json",
			wantBody: []string{`"service.name"`, `"host.name"`, `"stringValue":"hello http"`, `"severityText":"INFO"`, `"key":"device"`},
		},
		{
			name: "datadog", spec: config.SinkConfig{Type: "datadog", Token: "ddkey"}, urlPath: "/api/v2/logs",
			recs: []Record{rec}, wantPath: "/api/v2/logs", wantCT: "application/json",
			wantBody: []string{`"ddsource":"serialtap"`, `"service":"serialtap"`, `"message":"hello http"`, `"hostname":"bench-host"`},
			wantHdr:  map[string]string{"DD-API-KEY": "ddkey"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, srv := newCapture(t)
			spec := tc.spec
			spec.URL = srv.URL + tc.urlPath
			exp, err := newExporter(spec, "bench-host")
			if err != nil {
				t.Fatal(err)
			}
			if err := exp.Send(context.Background(), tc.recs); err != nil {
				t.Fatal(err)
			}
			reqs := c.all()
			if len(reqs) != 1 {
				t.Fatalf("requests = %d", len(reqs))
			}
			got := reqs[0]
			if got.path != tc.wantPath {
				t.Fatalf("path = %q, want %q", got.path, tc.wantPath)
			}
			if got.ct != tc.wantCT {
				t.Fatalf("content-type = %q, want %q", got.ct, tc.wantCT)
			}
			for _, want := range tc.wantBody {
				if !strings.Contains(got.body, want) {
					t.Fatalf("body 缺 %q:\n%s", want, got.body)
				}
			}
			for k, v := range tc.wantHdr {
				if hv := got.hdr.Get(k); hv != v {
					t.Fatalf("header %s = %q, want %q", k, hv, v)
				}
			}
		})
	}
}

func TestHTTPExporterServerError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)

	exp, err := newExporter(config.SinkConfig{Type: "loki", URL: srv.URL}, "h")
	if err != nil {
		t.Fatal(err)
	}
	err = exp.Send(context.Background(), []Record{{Time: time.Now(), Device: "d", Channel: "serial", Message: "x"}})
	if err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("err = %v, want HTTP 500", err)
	}
}

func TestSyslogUDP(t *testing.T) {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = pc.Close() }()

	exp, err := newExporter(config.SinkConfig{Type: "syslog", URL: "udp://" + pc.LocalAddr().String()}, "bench")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	if err := exp.Send(context.Background(), []Record{
		{Time: now, Device: "alpha", Channel: "events", Message: "Guru Meditation"},
	}); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 2048)
	_ = pc.SetReadDeadline(time.Now().Add(3 * time.Second))
	n, _, err := pc.ReadFrom(buf)
	if err != nil {
		t.Fatal(err)
	}
	msg := string(buf[:n])
	// facility user(1)*8 + warning(4) = 12
	if !strings.HasPrefix(msg, "<12>1 2026-12-09T10:00:00Z bench serialtap - - ") {
		t.Fatalf("msg = %q", msg)
	}
	if !strings.Contains(msg, `[serialtap@32473 device="alpha" channel="events"]`) || !strings.Contains(msg, "Guru Meditation") {
		t.Fatalf("msg = %q", msg)
	}
}

func TestSyslogTCP(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	got := make(chan string, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		line, _ := bufio.NewReader(conn).ReadString('\n')
		got <- line
	}()

	exp, err := newExporter(config.SinkConfig{Type: "syslog", URL: "tcp://" + ln.Addr().String()}, "bench")
	if err != nil {
		t.Fatal(err)
	}
	if err := exp.Send(context.Background(), []Record{
		{Time: time.Now(), Device: "alpha", Channel: "serial", Message: "hello tcp"},
	}); err != nil {
		t.Fatal(err)
	}
	select {
	case line := <-got:
		if !strings.HasPrefix(line, "<14>1 ") || !strings.Contains(line, "hello tcp") {
			t.Fatalf("line = %q", line)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("TCP 未收到")
	}
}

func TestSyslogConfig(t *testing.T) {
	// 无 scheme + Network tcp
	exp, err := newExporter(config.SinkConfig{Type: "syslog", URL: "127.0.0.1:514", Network: "tcp"}, "h")
	if err != nil {
		t.Fatal(err)
	}
	if exp.(*syslogExporter).network != "tcp" {
		t.Fatalf("network = %s", exp.(*syslogExporter).network)
	}
	// 默认 udp
	exp, err = newExporter(config.SinkConfig{Type: "syslog", URL: "127.0.0.1:514"}, "h")
	if err != nil || exp.(*syslogExporter).network != "udp" {
		t.Fatalf("默认 network 应为 udp: %v %v", exp, err)
	}
	if _, err := newExporter(config.SinkConfig{Type: "syslog", URL: "udp://127.0.0.1"}, "h"); err == nil {
		t.Fatal("缺端口应报错")
	}
}

func TestSDEscape(t *testing.T) {
	got := sdEscape(`a"b]c\d`)
	want := `a\"b\]c\\d`
	if got != want {
		t.Fatalf("sdEscape = %q, want %q", got, want)
	}
}
