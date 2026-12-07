package logquery

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func writeLog(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDevices(t *testing.T) {
	root := t.TempDir()
	writeLog(t, filepath.Join(root, "alpha", "serial-20260101.log"), "x\n")
	writeLog(t, filepath.Join(root, "beta", "serial-20260101.log"), "x\n")
	writeLog(t, filepath.Join(root, "stray.txt"), "")
	devs, err := Devices(root)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(devs, ",") != "alpha,beta" {
		t.Fatalf("devices = %v", devs)
	}
	// root 不存在：空而非错误
	devs, err = Devices(filepath.Join(root, "nope"))
	if err != nil || len(devs) != 0 {
		t.Fatalf("missing root: %v %v", devs, err)
	}
}

func TestFilesFilterAndOrder(t *testing.T) {
	root := t.TempDir()
	for _, p := range []string{
		"alpha/serial-20260101.log",
		"alpha/serial-20260102.log",
		"alpha/serial-20260102.001.log",
		"alpha/events-20260102.log",
		"beta/serial-20260101.log",
		"alpha/notes.txt",
	} {
		writeLog(t, filepath.Join(root, p), "x\n")
	}

	all, err := Files(root, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 5 {
		t.Fatalf("all = %d, want 5 (%+v)", len(all), all)
	}

	alpha := regexp.MustCompile(`^alpha$`)
	serial, err := Files(root, alpha, "serial")
	if err != nil {
		t.Fatal(err)
	}
	if len(serial) != 3 {
		t.Fatalf("serial = %d, want 3", len(serial))
	}
	// 设备内新→旧：同日轮转后缀大的在前，然后日期降序
	want := []string{"serial-20260102.001.log", "serial-20260102.log", "serial-20260101.log"}
	for i, f := range serial {
		if f.Name != want[i] {
			t.Fatalf("order[%d] = %s, want %s", i, f.Name, want[i])
		}
		if f.Device != "alpha" || f.Kind != "serial" || f.Suffix != []int{1, 0, 0}[i] {
			t.Fatalf("meta[%d] = %+v", i, f)
		}
		if f.Size != 2 {
			t.Fatalf("size[%d] = %d", i, f.Size)
		}
	}

	events, _ := Files(root, alpha, "events")
	if len(events) != 1 || events[0].Kind != "events" {
		t.Fatalf("events = %+v", events)
	}
	if got := Paths(serial); len(got) != 3 || got[0] != serial[0].Path {
		t.Fatalf("paths = %v", got)
	}
}

func TestTailLastLines(t *testing.T) {
	root := t.TempDir()
	var b strings.Builder
	for i := 1; i <= 50; i++ {
		fmt.Fprintf(&b, "line %02d\n", i)
	}
	writeLog(t, filepath.Join(root, "alpha", "serial-20260101.log"), b.String())

	got, err := Tail(root, nil, "", 5, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 5 {
		t.Fatalf("got %d lines: %v", len(got), got)
	}
	for i, l := range got {
		want := fmt.Sprintf("line %02d", 46+i)
		if l.Text != want || l.Device != "alpha" || l.File != filepath.Join("alpha", "serial-20260101.log") {
			t.Fatalf("line[%d] = %+v, want %s", i, l, want)
		}
	}
}

func TestTailGrep(t *testing.T) {
	root := t.TempDir()
	var b strings.Builder
	for i := 1; i <= 50; i++ {
		fmt.Fprintf(&b, "line %02d\n", i)
	}
	writeLog(t, filepath.Join(root, "alpha", "serial-20260101.log"), b.String())

	got, err := Tail(root, nil, "", 3, regexp.MustCompile(`line 4[0-9]`))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"line 47", "line 48", "line 49"}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i].Text != want[i] {
			t.Fatalf("got[%d] = %s, want %s", i, got[i].Text, want[i])
		}
	}
}

func TestTailNoTrailingNewlineAndMultiChunk(t *testing.T) {
	root := t.TempDir()
	// 超过一个 tailChunk（64KB）的文件，验证分块回读
	var b strings.Builder
	for i := 0; i < 2000; i++ {
		fmt.Fprintf(&b, "%04d %s\n", i, strings.Repeat("x", 80))
	}
	b.WriteString("partial-no-newline")
	writeLog(t, filepath.Join(root, "alpha", "serial-20260101.log"), b.String())

	got, err := Tail(root, nil, "", 2, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[1].Text != "partial-no-newline" {
		t.Fatalf("got %v", got)
	}
	if !strings.HasPrefix(got[0].Text, "1999 ") {
		t.Fatalf("got[0] = %q", got[0].Text)
	}
}

func TestTailNewestFilePerDevice(t *testing.T) {
	root := t.TempDir()
	writeLog(t, filepath.Join(root, "alpha", "serial-20260101.log"), "old\n")
	writeLog(t, filepath.Join(root, "alpha", "serial-20260102.log"), "new\n")

	got, _ := Tail(root, nil, "", 10, nil)
	if len(got) != 1 || got[0].Text != "new" {
		t.Fatalf("got %v", got)
	}
}

func TestTailEmptyRoot(t *testing.T) {
	got, err := Tail(t.TempDir(), nil, "", 10, nil)
	if err != nil || len(got) != 0 {
		t.Fatalf("got %v, %v", got, err)
	}
}

func TestSearchMatchesAndCap(t *testing.T) {
	root := t.TempDir()
	writeLog(t, filepath.Join(root, "alpha", "serial-20260101.log"),
		"boot ok\nERROR x\nboot ok\nERROR y\nERROR z\n")
	writeLog(t, filepath.Join(root, "beta", "serial-20260102.log"), "ERROR beta\n")

	pat := regexp.MustCompile(`ERROR`)
	got, err := Search(root, nil, "", pat, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d matches, want cap 2: %v", len(got), got)
	}
	// 最新文件优先（mtime 相同则顺序不保证，但条目本身必须来自已写入文件）
	for _, l := range got {
		if !strings.HasPrefix(l.Text, "ERROR") || l.LineNo == 0 || l.File == "" {
			t.Fatalf("bad match: %+v", l)
		}
	}

	if _, err := Search(root, nil, "", nil, 0); err == nil {
		t.Fatal("nil pattern 应报错")
	}

	all, _ := Search(root, regexp.MustCompile(`^alpha$`), "", pat, 100)
	if len(all) != 3 {
		t.Fatalf("alpha matches = %d, want 3", len(all))
	}
	for i, want := range []int{2, 4, 5} {
		if all[i].LineNo != want {
			t.Fatalf("lineNo[%d] = %d, want %d", i, all[i].LineNo, want)
		}
	}
}

func TestTailAndSearchEventsChannel(t *testing.T) {
	root := t.TempDir()
	writeLog(t, filepath.Join(root, "alpha", "serial-20260101.log"), "serial-line\n")
	writeLog(t, filepath.Join(root, "alpha", "events-20260101.log"), "evt one\nevt two\n")

	got, err := Tail(root, nil, "events", 1, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Text != "evt two" || got[0].Device != "alpha" {
		t.Fatalf("events tail = %+v", got)
	}

	matches, err := Search(root, nil, "events", regexp.MustCompile(`evt`), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 2 || matches[0].Text != "evt one" {
		t.Fatalf("events search = %+v", matches)
	}

	if _, err := Tail(root, nil, "bogus", 1, nil); err == nil {
		t.Fatal("非法 kind 应报错")
	}
	if _, err := Search(root, nil, "all", regexp.MustCompile(`x`), 1); err == nil {
		t.Fatal("search 不支持 all 通道")
	}
}

func TestCompile(t *testing.T) {
	if re, err := Compile("", "device"); re != nil || err != nil {
		t.Fatalf("empty: %v %v", re, err)
	}
	re, err := Compile(`^esp32`, "device")
	if err != nil || !re.MatchString("esp32s3-jtag") {
		t.Fatalf("compile: %v %v", re, err)
	}
	if _, err := Compile("(", "grep"); err == nil || !strings.Contains(err.Error(), "grep") {
		t.Fatalf("invalid regex err = %v", err)
	}
}
