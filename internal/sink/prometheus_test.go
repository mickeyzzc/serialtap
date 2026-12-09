package sink

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/mickeyzzc/serialtap/internal/config"
)

func TestPrometheusPull(t *testing.T) {
	spec := config.SinkConfig{Type: "prometheus", Listen: "127.0.0.1:0", Labels: map[string]string{"env": "bench"}}
	exp, err := newPrometheus(spec, "bench-host")
	if err != nil {
		t.Fatalf("newPrometheus: %v", err)
	}
	p, ok := exp.(*promPull)
	if !ok {
		t.Fatalf("listen 配置应得到拉模式导出器，得到 %T", exp)
	}
	t.Cleanup(func() { _ = p.Close() })

	now := time.Now()
	err = exp.Send(context.Background(), []Record{
		{Time: now, Device: "alpha", Channel: "serial", Message: "line one"},
		{Time: now, Device: "alpha", Channel: "serial", Message: "line two"},
		{Time: now, Device: "alpha", Channel: "events", Message: "rst:0x1"},
		{Time: now, Device: `we"ird`, Channel: "serial", Message: "x"}, // 标签转义
	})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}

	resp, err := http.Get("http://" + p.Addr() + "/metrics")
	if err != nil {
		t.Fatalf("GET /metrics: %v", err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "text/plain") {
		t.Fatalf("Content-Type = %q", ct)
	}
	b, _ := io.ReadAll(resp.Body)
	body := string(b)

	for _, want := range []string{
		"# HELP serialtap_lines_total",
		"# TYPE serialtap_lines_total counter",
		"# TYPE serialtap_bytes_total counter",
		`serialtap_lines_total{channel="serial",device="alpha",env="bench"} 2`,
		`serialtap_lines_total{channel="events",device="alpha",env="bench"} 1`,
		`serialtap_lines_total{channel="serial",device="we\"ird",env="bench"} 1`,
		`serialtap_bytes_total{channel="serial",device="alpha",env="bench"} 16`, // "line one"+"line two"
		`serialtap_bytes_total{channel="events",device="alpha",env="bench"} 7`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("指标输出缺 %q\n---\n%s", want, body)
		}
	}

	// 累计：再发一条，重新抓取值应增长
	_ = exp.Send(context.Background(), []Record{{Time: now, Device: "alpha", Channel: "serial", Message: "again"}})
	resp2, err := http.Get("http://" + p.Addr() + "/metrics")
	if err != nil {
		t.Fatalf("GET 2: %v", err)
	}
	defer resp2.Body.Close()
	b2, _ := io.ReadAll(resp2.Body)
	if !strings.Contains(string(b2), `serialtap_lines_total{channel="serial",device="alpha",env="bench"} 3`) {
		t.Fatalf("累计计数未增长\n---\n%s", b2)
	}

	// Close 后端点应关闭（worker 停止路径同样经 io.Closer 调用它）
	if err := p.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, err := http.Get("http://" + p.Addr() + "/metrics"); err == nil {
		t.Fatal("Close 后 /metrics 仍可访问")
	}
}

func TestPrometheusPush(t *testing.T) {
	c, srv := newCapture(t)
	spec := config.SinkConfig{Type: "prometheus", URL: srv.URL, Labels: map[string]string{"env": "bench"}}
	exp, err := newExporter(spec, "bench-host")
	if err != nil {
		t.Fatalf("newExporter: %v", err)
	}
	now := time.Now()
	_ = exp.Send(context.Background(), []Record{
		{Time: now, Device: "alpha", Channel: "serial", Message: "a"},
		{Time: now, Device: "alpha", Channel: "serial", Message: "b"},
	})
	waitFor(t, 3*time.Second, func() bool { return len(c.all()) == 1 })
	first := c.all()[0]
	if first.path != "/metrics/job/serialtap/instance/bench-host" {
		t.Fatalf("推送路径 = %q", first.path)
	}
	if !strings.Contains(first.body, `serialtap_lines_total{channel="serial",device="alpha",env="bench"} 2`) {
		t.Fatalf("首批快照缺累计值 2\n---\n%s", first.body)
	}
	// Pushgateway 语义（后值覆盖前值）：第二批推的是累计快照而非增量
	_ = exp.Send(context.Background(), []Record{{Time: now, Device: "alpha", Channel: "serial", Message: "c"}})
	waitFor(t, 3*time.Second, func() bool { return len(c.all()) == 2 })
	second := c.all()[1]
	if !strings.Contains(second.body, `serialtap_lines_total{channel="serial",device="alpha",env="bench"} 3`) {
		t.Fatalf("第二批应为累计快照 3\n---\n%s", second.body)
	}
}

func TestPrometheusRequiresTarget(t *testing.T) {
	if _, err := newExporter(config.SinkConfig{Type: "prometheus"}, "h"); err == nil {
		t.Fatal("url 与 listen 均缺省应报错")
	}
}
