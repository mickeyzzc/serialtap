// prometheus.go — Prometheus 指标后端（issue #92）。两种形态二选一：
//
//   - 拉模式（默认）：配置 listen（如 127.0.0.1:9109），本机起 /metrics
//     端点供 Prometheus 抓取——Prometheus 的常规用法，零流量浪费；
//   - 推模式：配置 url 指向 Pushgateway，按批把累计快照 POST 过去
//     （Pushgateway 语义为"后值覆盖前值"，故推的是自启动以来的累计值，
//     而不是本批增量）。
//
// 指标只有计数器（行数 / 字节数，按 device×channel 维度），不含行内容
// ——行内容外发请用 loki/elasticsearch 等其它后端。复用 worker 的
// 有界队列与批量骨架：Send 永不阻塞采集，拉模式下 Send 只是原子累加。
package sink

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mickeyzzc/serialtap/internal/config"
)

// promCounters: 单 device×channel 组合的计数器。
type promCounters struct {
	lines atomic.Uint64
	bytes atomic.Uint64
}

// promRegistry: device×channel → 计数器。锁粒度只在取/建表项，
// 累加走 atomic，高频转发路径无竞争热点。
type promRegistry struct {
	mu   sync.Mutex
	m    map[string]*promCounters
	keys []string // 插入序去重，渲染时排序
}

func (r *promRegistry) add(device, channel, msg string) {
	key := device + "\x00" + channel
	r.mu.Lock()
	c, ok := r.m[key]
	if !ok {
		c = &promCounters{}
		if r.m == nil {
			r.m = map[string]*promCounters{}
		}
		r.m[key] = c
		r.keys = append(r.keys, key)
	}
	r.mu.Unlock()
	c.lines.Add(1)
	c.bytes.Add(uint64(len(msg)))
}

// render: 输出 Prometheus 文本 exposition 格式。系列按 device/channel
// 排序，输出稳定（抓取 diff 友好，测试可断言）。
func (r *promRegistry) render(extra map[string]string) string {
	keys := append([]string(nil), r.keys...)
	sort.Strings(keys)

	extraSuffix := ""
	if len(extra) > 0 {
		var names []string
		for k := range extra {
			names = append(names, k)
		}
		sort.Strings(names)
		var b strings.Builder
		for _, k := range names {
			b.WriteString(",")
			b.WriteString(escapeLabelName(k))
			b.WriteString(`="`)
			b.WriteString(escapeLabelValue(extra[k]))
			b.WriteString(`"`)
		}
		extraSuffix = b.String()
	}

	var b strings.Builder
	b.WriteString("# HELP serialtap_lines_total Captured serial lines forwarded by serialtap.\n")
	b.WriteString("# TYPE serialtap_lines_total counter\n")
	b.WriteString("# HELP serialtap_bytes_total Captured serial bytes forwarded by serialtap.\n")
	b.WriteString("# TYPE serialtap_bytes_total counter\n")
	for _, key := range keys {
		c := r.m[key] // keys 与 m 同锁维护，渲染持锁期间安全
		dev, ch, _ := strings.Cut(key, "\x00")
		labels := fmt.Sprintf(`{channel="%s",device="%s"%s}`, escapeLabelValue(ch), escapeLabelValue(dev), extraSuffix)
		b.WriteString("serialtap_lines_total" + labels + " " + fmt.Sprint(c.lines.Load()) + "\n")
		b.WriteString("serialtap_bytes_total" + labels + " " + fmt.Sprint(c.bytes.Load()) + "\n")
	}
	return b.String()
}

// snapshot: 渲染的并发安全包装（push 模式在 worker 协程调用）。
func (r *promRegistry) snapshot(extra map[string]string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.render(extra)
}

func escapeLabelName(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '_'
	}, s)
}

func escapeLabelValue(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)
	return r.Replace(s)
}

// newPrometheus: url 非空 → Pushgateway 推模式；否则 listen 必填 → 拉模式。
func newPrometheus(spec config.SinkConfig, host string) (Exporter, error) {
	if spec.URL != "" {
		return &promPush{
			reg:     &promRegistry{},
			post:    newHTTPPost(spec),
			pushURL: concatURL(spec.URL, "/metrics/job/serialtap/instance/"+url.PathEscape(instanceOf(host))),
			labels:  spec.Labels,
		}, nil
	}
	if spec.Listen == "" {
		return nil, fmt.Errorf("prometheus 需要 url（Pushgateway 推模式）或 listen（本机 /metrics 拉模式）二选一")
	}
	ln, err := net.Listen("tcp", spec.Listen)
	if err != nil {
		return nil, fmt.Errorf("prometheus 监听 %s 失败: %w", spec.Listen, err)
	}
	p := &promPull{
		reg:    &promRegistry{},
		ln:     ln,
		labels: spec.Labels,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", p.handleMetrics) // Prometheus 惯例：任意路径都给指标
	p.srv = &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = p.srv.Serve(ln) }() // Close 触发 Serve 返回
	return p, nil
}

func instanceOf(host string) string {
	if host == "" {
		return "unknown"
	}
	return host
}

// promPull: 拉模式——本机 /metrics 端点。Send 只是累加计数（永不失败），
// 抓取由 Prometheus 主动发起，与 worker 的重试骨架天然兼容。
type promPull struct {
	reg    *promRegistry
	ln     net.Listener
	srv    *http.Server
	labels map[string]string
}

func (p *promPull) Send(ctx context.Context, recs []Record) error {
	for _, r := range recs {
		p.reg.add(r.Device, r.Channel, r.Message)
	}
	return nil
}

// Close: 关停 HTTP 服务（worker 停止时经 io.Closer 调用）。
func (p *promPull) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return p.srv.Shutdown(ctx)
}

func (p *promPull) handleMetrics(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	_, _ = w.Write([]byte(p.reg.snapshot(p.labels)))
}

// Addr: 拉模式监听地址（测试/状态展示用）。
func (p *promPull) Addr() string { return p.ln.Addr().String() }

// promPush: 推模式——Pushgateway。每批把累计快照 POST 过去（后值覆盖
// 前值）；job 固定 serialtap，instance 取主机名区分多台采集机。
type promPush struct {
	reg     *promRegistry
	post    *httpPost
	pushURL string
	labels  map[string]string
}

func (p *promPush) Send(ctx context.Context, recs []Record) error {
	for _, r := range recs {
		p.reg.add(r.Device, r.Channel, r.Message)
	}
	return p.post.post(ctx, p.pushURL, "text/plain; version=0.0.4; charset=utf-8",
		[]byte(p.reg.snapshot(p.labels)), nil)
}
