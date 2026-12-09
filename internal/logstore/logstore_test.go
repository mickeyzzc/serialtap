package logstore

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSizeRotation(t *testing.T) {
	root := t.TempDir()
	w, err := NewDeviceWriter(root, "sizedev", 1)
	if err != nil {
		t.Fatal(err)
	}
	w.maxBytes = 200 // 直接压小阈值触发轮转
	for i := 0; i < 20; i++ {
		if err := w.WriteLine(strings.Repeat("a", 30)); err != nil {
			t.Fatal(err)
		}
	}
	w.Close()
	m, _ := filepath.Glob(filepath.Join(root, "sizedev", "serial-*.log"))
	if len(m) < 2 {
		t.Fatalf("大小轮转未触发: %v", m)
	}
}

func TestDualChannelFiles(t *testing.T) {
	root := t.TempDir()
	w, _ := NewDeviceWriter(root, "evdev", 64)
	defer w.Close()
	if err := w.WriteLine("hello world"); err != nil {
		t.Fatal(err)
	}
	if err := w.WriteEvent("[collector] started"); err != nil {
		t.Fatal(err)
	}
	day := time.Now().Format("20060102")
	ser, err := os.ReadFile(filepath.Join(root, "evdev", "serial-"+day+".log"))
	if err != nil || !strings.Contains(string(ser), "hello world") {
		t.Fatalf("serial 日志缺失: %v %q", err, ser)
	}
	if !strings.HasPrefix(string(ser), "[") {
		t.Fatalf("serial 行缺时间戳前缀: %q", ser)
	}
	ev, err := os.ReadFile(filepath.Join(root, "evdev", "events-"+day+".log"))
	if err != nil || !strings.Contains(string(ev), "[collector] started") {
		t.Fatalf("events 日志缺失: %v %q", err, ev)
	}
	if w.Name() != "evdev" || !strings.HasSuffix(w.Dir(), "evdev") {
		t.Fatalf("Dir/Name 错误: %q %q", w.Name(), w.Dir())
	}
}

func TestSweepRetention(t *testing.T) {
	root := t.TempDir()
	old := filepath.Join(root, "dev1", "serial-20200101.log")
	os.MkdirAll(filepath.Dir(old), 0o755)
	os.WriteFile(old, []byte("x"), 0o644)
	past := time.Now().AddDate(0, 0, -30)
	if err := os.Chtimes(old, past, past); err != nil {
		t.Fatal(err)
	}
	fresh := filepath.Join(root, "dev1", "serial-today.log")
	os.WriteFile(fresh, []byte("x"), 0o644)

	if st, err := SweepRetention(root, 0); err != nil || st.Removed != 0 {
		t.Fatalf("retention=0 应为无操作: st=%+v err=%v", st, err)
	}
	st, err := SweepRetention(root, 14)
	if err != nil || st.Removed != 1 {
		t.Fatalf("清理数量错误: st=%+v err=%v", st, err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatal("旧文件未删除")
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Fatal("新文件被误删")
	}
	if st, err := SweepRetention(filepath.Join(root, "nope"), 14); err != nil || st.Removed != 0 {
		t.Fatalf("不存在根目录应安静返回: st=%+v err=%v", st, err)
	}
}

// —— issue #64：删除失败必须可见（Failed/FailedPaths），不再静默吞掉 ——
// 名为 *.log 的非空子目录：Remove 在全平台都失败（directory not empty）。
func TestSweepRetentionReportsFailures(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "dev1", "stuck.log")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	inner := filepath.Join(dir, "nested.txt")
	if err := os.WriteFile(inner, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	past := time.Now().AddDate(0, 0, -30)
	if err := os.Chtimes(dir, past, past); err != nil {
		t.Fatal(err)
	}

	st, err := SweepRetention(root, 14)
	if err != nil {
		t.Fatal(err)
	}
	if st.Failed != 1 || len(st.FailedPaths) != 1 || st.FailedPaths[0] != dir {
		t.Fatalf("失败应被上报: %+v", st)
	}
	if st.Removed != 0 {
		t.Fatalf("失败的不应计入 Removed: %+v", st)
	}
	if _, err := os.Stat(inner); err != nil {
		t.Fatal("非空目录内部文件不应被误删")
	}
}

func TestStampFormat(t *testing.T) {
	ts := Stamp(time.Date(2026, 9, 20, 11, 22, 33, 444000000, time.UTC))
	if len(ts) != len("2026-09-20 11:22:33.444") {
		t.Fatalf("Stamp 格式长度异常: %q", ts)
	}
}

// —— issue #5：重启后大小轮转后缀不得与既有文件撞车 ——
func TestSizeRotationSuffixSkipsExistingAfterRestart(t *testing.T) {
	root := t.TempDir()
	day := time.Now().Format("20060102")
	dir := filepath.Join(root, "rdev")
	os.MkdirAll(dir, 0o755)
	// 模拟"上次运行遗留的 .001"
	os.WriteFile(filepath.Join(dir, "serial-"+day+".001.log"), []byte("OLD"), 0o644)

	w, _ := NewDeviceWriter(root, "rdev", 1)
	w.maxBytes = 50
	for i := 0; i < 10; i++ {
		if err := w.WriteLine(strings.Repeat("a", 20)); err != nil {
			t.Fatal(err)
		}
	}
	w.Close()

	old, err := os.ReadFile(filepath.Join(dir, "serial-"+day+".001.log"))
	if err != nil || string(old) != "OLD" {
		t.Fatalf("遗留 .001 被污染: %q err=%v", old, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "serial-"+day+".002.log")); err != nil {
		t.Fatalf("新轮转文件应为 .002: %v", err)
	}
}

// —— issue #5：events 通道也要按大小轮转 ——
func TestEventsRotateBySize(t *testing.T) {
	root := t.TempDir()
	w, _ := NewDeviceWriter(root, "evrot", 1)
	w.eventsMaxBytes = 60 // 直接压小阈值
	for i := 0; i < 10; i++ {
		if err := w.WriteEvent(strings.Repeat("e", 20)); err != nil {
			t.Fatal(err)
		}
	}
	w.Close()
	day := time.Now().Format("20060102")
	m, _ := filepath.Glob(filepath.Join(root, "evrot", "events-"+day+"*.log"))
	if len(m) < 2 {
		t.Fatalf("events 未按大小轮转: %v", m)
	}
}

// Close 后的写入必须被拒绝且不得重开文件（#58 回归——Flash 中途拔板后
// 迟到的 LogEvent 曾把已关闭的 events 文件重新打开，fd 再无人关闭）。
func TestClosedWriterRejectsWrites(t *testing.T) {
	root := t.TempDir()
	w, err := NewDeviceWriter(root, "dev", 64)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.WriteLine("before close"); err != nil {
		t.Fatal(err)
	}
	w.Close()
	if err := w.WriteLine("after close"); err != ErrClosed {
		t.Fatalf("Close 后 WriteLine 应回 ErrClosed: %v", err)
	}
	if err := w.WriteEvent("after close"); err != ErrClosed {
		t.Fatalf("Close 后 WriteEvent 应回 ErrClosed: %v", err)
	}
	// 不应新建任何额外文件
	entries, _ := filepath.Glob(filepath.Join(root, "dev", "*.log"))
	if len(entries) != 2 { // serial + events 当日文件
		t.Fatalf("Close 后不应新增文件: %v", entries)
	}
}

// Tap: 行级转发回调（sink 分发接点）必须收到两条通道的原始行 + 时间，
// 且 SetTap(nil) 后立即停止。
func TestTapForwardsBothChannels(t *testing.T) {
	w, err := NewDeviceWriter(t.TempDir(), "tapdev", 1)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()

	type hit struct {
		channel, line string
		at            time.Time
	}
	var hits []hit
	w.SetTap(func(channel, line string, at time.Time) {
		hits = append(hits, hit{channel, line, at})
	})
	if err := w.WriteLine("raw serial line"); err != nil {
		t.Fatal(err)
	}
	if err := w.WriteEvent("[sig] event line"); err != nil {
		t.Fatal(err)
	}
	if len(hits) != 2 {
		t.Fatalf("hits = %+v", hits)
	}
	if hits[0].channel != "serial" || hits[0].line != "raw serial line" {
		t.Fatalf("serial hit = %+v", hits[0])
	}
	if hits[1].channel != "events" || hits[1].line != "[sig] event line" {
		t.Fatalf("events hit = %+v", hits[1])
	}
	if hits[0].at.IsZero() || hits[1].at.Before(hits[0].at) {
		t.Fatalf("timestamps = %v %v", hits[0].at, hits[1].at)
	}

	w.SetTap(nil)
	if err := w.WriteLine("ignored"); err != nil {
		t.Fatal(err)
	}
	if len(hits) != 2 {
		t.Fatalf("nil tap 后仍有回调: %+v", hits)
	}
}
