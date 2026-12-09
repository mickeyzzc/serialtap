// Package sink 把 serialtap 采集到的日志行异步转发到中心日志系统
// （Loki / VictoriaLogs / Elasticsearch / Graylog / Splunk / OTLP / Syslog /
// Datadog）。设计约束：
//
//   - 绝不阻塞采集：有界队列，满即丢弃并计数（采集优先）；
//   - 每目标独立 worker：一个后端挂掉不影响其它后端；
//   - 批量 + 退避重试：高频串口流压成少量请求；
//   - 纯 Go：只用 net/http 与 net，不引入第三方依赖。
package sink

import (
	"context"
	"fmt"
	"io"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mickeyzzc/serialtap/internal/config"
)

// Record: 一条待转发的日志记录。Message 为去掉落盘时间戳前缀的原始行。
type Record struct {
	Time    time.Time
	Device  string
	Channel string // serial | events
	Message string
}

// Stats: 单目标运行统计（测试 / 面板可见）。
type Stats struct {
	Type      string `json:"type"`
	Sent      uint64 `json:"sent"`
	Dropped   uint64 `json:"dropped"`
	Errors    uint64 `json:"errors"`
	Queued    int    `json:"queued"`
	LastError string `json:"last_error,omitempty"`
}

// retryBackoff: 首次重试等待，之后每次 ×3（测试可缩短）。
var retryBackoff = 200 * time.Millisecond

// RetryAttempts: 一批最多尝试次数（含首次）。
const retryAttempts = 3

// Manager: 全部外发目标的集合。零值不可用，用 New 构造。
type Manager struct {
	workers []*worker
}

// New: 按配置构建并启动所有 worker。任一目标配置非法即整体报错
// （启动时可见，而不是运行期静默丢日志）。
func New(specs []config.SinkConfig, logf func(string, ...any)) (*Manager, error) {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	host, _ := os.Hostname()
	m := &Manager{}
	for i, spec := range specs {
		w, err := newWorker(spec, host, logf)
		if err != nil {
			return nil, fmt.Errorf("sinks[%d] (%s): %w", i, spec.Type, err)
		}
		m.workers = append(m.workers, w)
	}
	for _, w := range m.workers {
		go w.run()
	}
	return m, nil
}

// Enabled: 是否配置了至少一个目标。
func (m *Manager) Enabled() bool { return m != nil && len(m.workers) > 0 }

// Tap: 返回某设备的行转发回调（无目标时返回 nil，调用方零开销）。
// 回调只做非阻塞入队，绝不做 IO。
func (m *Manager) Tap(device string) func(channel, line string, at time.Time) {
	if !m.Enabled() {
		return nil
	}
	return func(channel, line string, at time.Time) {
		m.Forward(device, channel, line, at)
	}
}

// Forward: 把一条日志分发给所有目标（Tap 的底层实现；运行期热切换
// Manager 时直接按当前实例调用，无需重建回调）。
func (m *Manager) Forward(device, channel, line string, at time.Time) {
	if m == nil {
		return
	}
	for _, w := range m.workers {
		if !w.wants(channel) {
			continue
		}
		w.enqueue(Record{Time: at, Device: device, Channel: channel, Message: line})
	}
}

// Close: 停止所有 worker，尽量把已入队的数据发完（有界：队列有限，
// 重试次数有限）。可重复调用。
func (m *Manager) Close() {
	if m == nil {
		return
	}
	for _, w := range m.workers {
		w.stopOnce.Do(func() { close(w.stop) })
	}
	for _, w := range m.workers {
		<-w.done
	}
	m.workers = nil
}

// Stats: 各目标当前统计快照。
func (m *Manager) Stats() []Stats {
	if m == nil {
		return nil
	}
	out := make([]Stats, 0, len(m.workers))
	for _, w := range m.workers {
		out = append(out, w.stats())
	}
	return out
}

// worker: 单目标的分发协程：批量聚合 → 发送 → 失败退避重试。
type worker struct {
	name    string
	exp     Exporter
	ch      chan Record
	batch   int
	flush   time.Duration
	timeout time.Duration
	logf    func(string, ...any)

	serial bool
	events bool

	stop     chan struct{}
	done     chan struct{}
	stopOnce sync.Once

	sent     atomic.Uint64
	dropped  atomic.Uint64
	errors   atomic.Uint64
	errState atomic.Bool
	lastErr  atomic.Value // string
}

func newWorker(spec config.SinkConfig, host string, logf func(string, ...any)) (*worker, error) {
	exp, err := newExporter(spec, host)
	if err != nil {
		return nil, err
	}
	return &worker{
		name:    spec.Type,
		exp:     exp,
		ch:      make(chan Record, queueSize(spec)),
		batch:   batchSize(spec),
		flush:   flushEvery(spec),
		timeout: timeoutOf(spec),
		logf:    logf,
		serial:  true,
		events:  spec.Events == nil || *spec.Events,
		stop:    make(chan struct{}),
		done:    make(chan struct{}),
	}, nil
}

func (w *worker) wants(channel string) bool {
	if channel == "events" {
		return w.events
	}
	return w.serial
}

// enqueue: 非阻塞入队；队列满丢弃新记录并计数（绝不背压采集器）。
func (w *worker) enqueue(r Record) {
	select {
	case w.ch <- r:
	default:
		w.dropped.Add(1)
	}
}

func (w *worker) run() {
	defer close(w.done)
	// exporter 持有资源（如 prometheus 拉模式的 /metrics 监听）：worker
	// 停止即释放，Manager.Close 等 done 后资源必然已关。
	defer func() {
		if c, ok := w.exp.(io.Closer); ok {
			_ = c.Close()
		}
	}()
	ticker := time.NewTicker(w.flush)
	defer ticker.Stop()
	batch := make([]Record, 0, w.batch)
	flush := func() {
		if len(batch) == 0 {
			return
		}
		w.send(batch)
		batch = batch[:0]
	}
	for {
		select {
		case r := <-w.ch:
			batch = append(batch, r)
			if len(batch) >= w.batch {
				flush()
			}
		case <-ticker.C:
			flush()
		case <-w.stop:
			// 关机：带走已入队的（队列有界，不会无限拖）
			for {
				select {
				case r := <-w.ch:
					batch = append(batch, r)
					if len(batch) >= w.batch {
						flush()
					}
				default:
					flush()
					return
				}
			}
		}
	}
}

// send: 发送一批，失败按 retryBackoff 指数退避重试；最终失败整批丢弃并计数。
func (w *worker) send(batch []Record) {
	wait := retryBackoff
	for attempt := 0; attempt < retryAttempts; attempt++ {
		ctx, cancel := context.WithTimeout(context.Background(), w.timeout)
		err := w.exp.Send(ctx, batch)
		cancel()
		if err == nil {
			w.sent.Add(uint64(len(batch)))
			if w.errState.Swap(false) {
				w.logf("[sink %s] 发送恢复", w.name)
			}
			return
		}
		w.errors.Add(1)
		w.lastErr.Store(err.Error())
		if !w.errState.Swap(true) {
			w.logf("[sink %s] 发送失败: %v（退避重试）", w.name, err)
		}
		if attempt == retryAttempts-1 {
			break
		}
		select {
		case <-time.After(wait):
			wait *= 3
		case <-w.stop:
			w.dropped.Add(uint64(len(batch)))
			return
		}
	}
	w.dropped.Add(uint64(len(batch)))
}

func (w *worker) stats() Stats {
	st := Stats{
		Type: w.name, Sent: w.sent.Load(), Dropped: w.dropped.Load(),
		Errors: w.errors.Load(), Queued: len(w.ch),
	}
	if v := w.lastErr.Load(); v != nil {
		st.LastError, _ = v.(string)
	}
	return st
}

func batchSize(s config.SinkConfig) int {
	if s.Batch > 0 {
		return s.Batch
	}
	return 200
}

func queueSize(s config.SinkConfig) int {
	if s.Queue > 0 {
		return s.Queue
	}
	return 4096
}

func flushEvery(s config.SinkConfig) time.Duration {
	if s.FlushMs > 0 {
		return time.Duration(s.FlushMs) * time.Millisecond
	}
	return time.Second
}

func timeoutOf(s config.SinkConfig) time.Duration {
	if s.TimeoutS > 0 {
		return time.Duration(s.TimeoutS) * time.Second
	}
	return 10 * time.Second
}
