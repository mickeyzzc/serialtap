package sink

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mickeyzzc/serialtap/internal/config"
)

type captured struct {
	path string
	ct   string
	hdr  http.Header
	body string
}

type capture struct {
	mu   sync.Mutex
	reqs []captured
}

func (c *capture) all() []captured {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]captured(nil), c.reqs...)
}

func newCapture(t *testing.T) (*capture, *httptest.Server) {
	t.Helper()
	c := &capture{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		c.mu.Lock()
		c.reqs = append(c.reqs, captured{r.URL.Path, r.Header.Get("Content-Type"), r.Header.Clone(), string(b)})
		c.mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)
	return c, srv
}

func waitFor(t *testing.T, d time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("等待条件超时")
}

func TestManagerDisabled(t *testing.T) {
	m, err := New(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if m.Enabled() {
		t.Fatal("空配置不应启用")
	}
	if m.Tap("x") != nil {
		t.Fatal("无目标时 Tap 应为 nil（零开销）")
	}
	m.Close()
	m.Close() // 幂等

	var nilM *Manager
	if nilM.Enabled() || nilM.Tap("x") != nil || nilM.Stats() != nil {
		t.Fatal("nil Manager 应安全")
	}
	nilM.Close()
}

func TestManagerForwardsBothChannels(t *testing.T) {
	c, srv := newCapture(t)
	m, err := New([]config.SinkConfig{{Type: "loki", URL: srv.URL, Batch: 1, FlushMs: 10}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	tap := m.Tap("alpha")
	tap("serial", "hello serial", time.Now())
	tap("events", "event line", time.Now())

	waitFor(t, 3*time.Second, func() bool {
		st := m.Stats()
		return len(st) == 1 && st[0].Sent == 2
	})
	m.Close()

	reqs := c.all()
	if len(reqs) != 2 {
		t.Fatalf("requests = %d: %+v", len(reqs), reqs)
	}
	if !strings.Contains(reqs[0].body, "hello serial") || !strings.Contains(reqs[0].body, `"device":"alpha"`) {
		t.Fatalf("serial body = %s", reqs[0].body)
	}
	if !strings.Contains(reqs[1].body, "event line") {
		t.Fatalf("events body = %s", reqs[1].body)
	}
}

func TestManagerEventsToggle(t *testing.T) {
	c, srv := newCapture(t)
	off := false
	m, err := New([]config.SinkConfig{{Type: "loki", URL: srv.URL, Batch: 1, FlushMs: 10, Events: &off}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	tap := m.Tap("alpha")
	tap("events", "must-not-ship", time.Now())
	tap("serial", "ship-me", time.Now())
	waitFor(t, 3*time.Second, func() bool {
		st := m.Stats()
		return len(st) == 1 && st[0].Sent == 1
	})
	m.Close()
	reqs := c.all()
	if len(reqs) != 1 || !strings.Contains(reqs[0].body, "ship-me") {
		t.Fatalf("requests = %+v", reqs)
	}
}

func TestQueueOverflowDrops(t *testing.T) {
	w := &worker{ch: make(chan Record, 1)}
	w.enqueue(Record{Message: "kept"})
	w.enqueue(Record{Message: "dropped-1"})
	w.enqueue(Record{Message: "dropped-2"})
	if got := w.dropped.Load(); got != 2 {
		t.Fatalf("dropped = %d, want 2", got)
	}
	if st := w.stats(); st.Queued != 1 {
		t.Fatalf("queued = %d", st.Queued)
	}
}

func TestRetryThenSuccess(t *testing.T) {
	old := retryBackoff
	retryBackoff = time.Millisecond
	t.Cleanup(func() { retryBackoff = old })

	var tries atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if tries.Add(1) == 1 {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	m, err := New([]config.SinkConfig{{Type: "loki", URL: srv.URL, Batch: 1, FlushMs: 5}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	m.Tap("d")("serial", "retry-me", time.Now())
	waitFor(t, 3*time.Second, func() bool {
		st := m.Stats()
		return len(st) == 1 && st[0].Sent == 1
	})
	m.Close()
	if tries.Load() < 2 {
		t.Fatalf("tries = %d, want >= 2", tries.Load())
	}
}

func TestRetryExhaustedDrops(t *testing.T) {
	old := retryBackoff
	retryBackoff = time.Millisecond
	t.Cleanup(func() { retryBackoff = old })

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "always down", http.StatusBadGateway)
	}))
	t.Cleanup(srv.Close)

	m, err := New([]config.SinkConfig{{Type: "loki", URL: srv.URL, Batch: 1, FlushMs: 5}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	m.Tap("d")("serial", "doomed", time.Now())
	waitFor(t, 5*time.Second, func() bool {
		st := m.Stats()
		return len(st) == 1 && st[0].Dropped == 1 && st[0].Errors >= retryAttempts
	})
	if st := m.Stats(); !strings.Contains(st[0].LastError, "502") {
		t.Fatalf("last error = %q", st[0].LastError)
	}
	m.Close()
}

func TestNewValidation(t *testing.T) {
	cases := []config.SinkConfig{
		{Type: "nope", URL: "http://x"},
		{Type: "loki"},
		{Type: "victorialogs"},
		{Type: "elasticsearch"},
		{Type: "graylog"},
		{Type: "splunk-hec"},
		{Type: "otlp-http"},
		{Type: "syslog"},
		{Type: "syslog", URL: "http://x"}, // syslog 只收 udp/tcp
	}
	for _, spec := range cases {
		if _, err := New([]config.SinkConfig{spec}, nil); err == nil {
			t.Fatalf("%+v 应报配置错误", spec)
		}
	}
	// datadog 允许空 URL（默认 SaaS 端点）
	if _, err := New([]config.SinkConfig{{Type: "datadog", Token: "x"}}, nil); err != nil {
		t.Fatalf("datadog 默认 URL 应可用: %v", err)
	}
}

func TestConcatURL(t *testing.T) {
	cases := [][3]string{
		{"http://h:1", "/x", "http://h:1/x"},
		{"http://h:1/", "/x", "http://h:1/x"},
		{"http://h:1/x", "/x", "http://h:1/x"},
		{"http://h:1/base", "/x", "http://h:1/base/x"},
	}
	for _, c := range cases {
		if got := concatURL(c[0], c[1]); got != c[2] {
			t.Fatalf("concatURL(%q,%q) = %q, want %q", c[0], c[1], got, c[2])
		}
	}
}
