// Package logstore 管理设备双通道日志：写入、按日/大小轮转、保留期清理。
package logstore

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const tsFormat = "2006-01-02 15:04:05.000"

// ErrClosed: Close 之后的写入（如 Flash 中途拔板后迟到的 LogEvent）。
var ErrClosed = errors.New("logstore: writer closed")

// Stamp: 事件行统一的时间戳格式。
func Stamp(t time.Time) string { return t.Format(tsFormat) }

// DeviceWriter: 单设备双文件写入器。
// <root>/<name>/serial-YYYYMMDD.log  全量日志（每行带毫秒时间戳）
// <root>/<name>/events-YYYYMMDD.log  事件流（签名命中 + 采集器生命周期标记）
// 轮转：日期变更开新文件；serial 超过 RotateMB 加 .001/.002 后缀继续。
type DeviceWriter struct {
	root     string
	name     string
	maxBytes int64

	mu             sync.Mutex
	day            string
	serialF        *os.File
	eventsF        *os.File
	serialSize     int64
	eventsSize     int64
	serialSuffix   int
	eventsSuffix   int
	eventsMaxBytes int64 // events 通道大小轮转阈值（默认同 maxBytes）
	// tap 可选：每行落盘后的转发回调（sink 分发）。契约：非阻塞。
	// 在锁内调用以保证行序，但不能做慢操作（入队即返回）。
	tap    func(channel, line string, at time.Time)
	closed bool // Close 后拒绝一切写入——否则 ensureDayLocked 会把
	// 文件重新打开且再无人关闭：fd 泄漏 + Windows 上被占文件让留存清扫
	// 静默删不掉（Flash 进行中拔板后 LogEvent 落在已 Close 的 writer 上，
	// #58）
}

func NewDeviceWriter(root, name string, maxMB int) (*DeviceWriter, error) {
	// 契约：name 需为目录安全名（由 device.SanitizeName 统一生成）
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return &DeviceWriter{root: root, name: name, maxBytes: int64(maxMB) * 1024 * 1024}, nil
}

func (w *DeviceWriter) Dir() string  { return filepath.Join(w.root, w.name) }
func (w *DeviceWriter) Name() string { return w.name }

// SetTap: 安装行级转发回调（nil = 关闭）。回调在写锁内按行序调用，
// 实现必须非阻塞（sink 队列满时丢弃，见 internal/sink）。
func (w *DeviceWriter) SetTap(tap func(channel, line string, at time.Time)) {
	w.mu.Lock()
	w.tap = tap
	w.mu.Unlock()
}

// FileName: 单通道日志文件名（kind-YYYYMMDD[.NNN].log）。导出是给跨包消费
// 方对齐命名用的——cli/selftest 的文件扫描正则以它做契约测试（issue #53）。
func FileName(kind, day string, suffix int) string {
	base := fmt.Sprintf("%s-%s", kind, day)
	if suffix > 0 {
		base += fmt.Sprintf(".%03d", suffix)
	}
	return base + ".log"
}

func (w *DeviceWriter) filePath(kind, day string, suffix int) string {
	return filepath.Join(w.root, w.name, FileName(kind, day, suffix))
}

// highestSuffix: 某通道当日既有文件的最大轮转后缀（0 = 只有基础文件/无）。
// 重启后续写要从这里续起，否则轮转会 O_APPEND 到旧编号文件上（issue #5）。
func (w *DeviceWriter) highestSuffix(kind, day string) int {
	best := 0
	for i := 1; ; i++ {
		if _, err := os.Stat(w.filePath(kind, day, i)); err != nil {
			return best
		}
		best = i
	}
}

func (w *DeviceWriter) ensureDayLocked(now time.Time) error {
	if w.closed {
		return ErrClosed
	}
	day := now.Format("20060102")
	if w.day == day && w.serialF != nil {
		return nil
	}
	if w.serialF != nil {
		_ = w.serialF.Close()
		w.serialF = nil
	}
	if w.eventsF != nil {
		_ = w.eventsF.Close()
		w.eventsF = nil
	}
	sf, err := os.OpenFile(w.filePath("serial", day, 0), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	ef, err := os.OpenFile(w.filePath("events", day, 0), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		_ = sf.Close()
		return err
	}
	if fi, err := sf.Stat(); err == nil {
		w.serialSize = fi.Size()
	} else {
		w.serialSize = 0
	}
	if fi, err := ef.Stat(); err == nil {
		w.eventsSize = fi.Size()
	} else {
		w.eventsSize = 0
	}
	// 重启续写：suffix 从既有最大编号续起，避免轮转时撞车（issue #5）
	w.day, w.serialF, w.eventsF = day, sf, ef
	w.serialSuffix = w.highestSuffix("serial", day)
	w.eventsSuffix = w.highestSuffix("events", day)
	return nil
}

// WriteLine: 写一行全量日志（内部加时间戳）。
func (w *DeviceWriter) WriteLine(line string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	now := time.Now()
	if err := w.ensureDayLocked(now); err != nil {
		return err
	}
	if w.maxBytes > 0 && w.serialSize >= w.maxBytes {
		_ = w.serialF.Close()
		w.serialSuffix++
		nf, err := os.OpenFile(w.filePath("serial", w.day, w.serialSuffix), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			w.serialF = nil
			return err
		}
		w.serialF = nf
		w.serialSize = 0
	}
	n, err := fmt.Fprintf(w.serialF, "[%s] %s\n", Stamp(now), line)
	w.serialSize += int64(n)
	if w.tap != nil {
		// 落盘失败也转发：磁盘坏掉时远端日志系统反而是唯一留痕
		w.tap("serial", line, now)
	}
	return err
}

// WriteEvent: 写一行事件流（调用方已格式化好内容）。事件量低，
// 但刷屏型故障（如复位循环）下同样需要大小轮转兜底（issue #5）。
func (w *DeviceWriter) WriteEvent(line string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	now := time.Now()
	if err := w.ensureDayLocked(now); err != nil {
		return err
	}
	maxB := w.eventsMaxBytes
	if maxB == 0 {
		maxB = w.maxBytes
	}
	if maxB > 0 && w.eventsSize >= maxB {
		_ = w.eventsF.Close()
		w.eventsSuffix++
		nf, err := os.OpenFile(w.filePath("events", w.day, w.eventsSuffix), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			w.eventsF = nil
			return err
		}
		w.eventsF = nf
		w.eventsSize = 0
	}
	n, err := fmt.Fprintf(w.eventsF, "[%s] %s\n", Stamp(now), line)
	w.eventsSize += int64(n)
	if w.tap != nil {
		w.tap("events", line, now)
	}
	return err
}

func (w *DeviceWriter) Close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.closed = true
	if w.serialF != nil {
		_ = w.serialF.Close()
		w.serialF = nil
	}
	if w.eventsF != nil {
		_ = w.eventsF.Close()
		w.eventsF = nil
	}
}

// SweepStats: 保留期清理结果。Failed/FailedPaths 把逐文件删除失败暴露
// 出来（文件被占用、路径是目录等）——此前静默吞错，"删了但没删成"磁盘
// 逐日膨胀却无人知晓（issue #64）。
type SweepStats struct {
	Removed     int
	Failed      int
	FailedPaths []string
}

// SweepRetention: 删除 mtime 早于 N 天前的 <root>/*/*.log。名为 *.log 的
// 非空目录（异常产物）删除失败会计入 Failed——可见化而非跳过。
func SweepRetention(root string, days int) (SweepStats, error) {
	var st SweepStats
	if days <= 0 {
		return st, nil
	}
	cutoff := time.Now().AddDate(0, 0, -days)
	entries, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			return st, nil
		}
		return st, err
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(root, e.Name())
		files, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, f := range files {
			if !strings.HasSuffix(f.Name(), ".log") {
				continue
			}
			info, err := f.Info()
			if err != nil || !info.ModTime().Before(cutoff) {
				continue
			}
			p := filepath.Join(dir, f.Name())
			if err := os.Remove(p); err != nil {
				st.Failed++
				st.FailedPaths = append(st.FailedPaths, p)
			} else {
				st.Removed++
			}
		}
	}
	return st, nil
}
