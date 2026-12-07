// Package logquery 在 serialtap 日志目录上做只读检索：文件发现、尾部读取、
// 正则搜索。供 CLI（logs 子命令）与 MCP 工具层共用，不碰串口、不写日志。
package logquery

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// FileInfo: 一个已归档日志文件的元信息。
type FileInfo struct {
	Device  string    `json:"device"`
	Path    string    `json:"path"`
	Name    string    `json:"name"`
	Kind    string    `json:"kind"` // serial（全量）| events（事件流）
	Day     string    `json:"day"`  // YYYYMMDD
	Suffix  int       `json:"suffix"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"mtime"`
}

// Line: 一条命中的日志行。
type Line struct {
	Device string `json:"device"`
	File   string `json:"file"` // 相对 root 的路径
	LineNo int    `json:"line,omitempty"`
	Text   string `json:"text"`
}

const (
	// 单文件从尾部最多回读的字节数：64MB 上限的轮转文件也不会整读。
	defaultTailScan = 8 << 20
	tailChunk       = 64 << 10
	maxLineBytes    = 1 << 20 // 串口长行（JSON/base64 dump）兜底
)

// 日志文件名契约与 logstore.FileName 对齐：<kind>-YYYYMMDD[.NNN].log。
var logFileRe = regexp.MustCompile(`^(serial|events)-(\d{8})(?:\.(\d{3}))?\.log$`)

// Devices: root 下的设备目录名（排序）。root 不存在返回空。
func Devices(root string) ([]string, error) {
	ents, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range ents {
		if e.IsDir() {
			out = append(out, e.Name())
		}
	}
	return out, nil
}

// Files: 列出匹配设备的日志文件。deviceRe 为 nil = 全部设备；kind 为空或
// "all" = 两种通道都列，否则只列该通道。排序：设备名升序，设备内新→旧
// （日期降序、同日轮转后缀降序）。
func Files(root string, deviceRe *regexp.Regexp, kind string) ([]FileInfo, error) {
	devs, err := Devices(root)
	if err != nil {
		return nil, err
	}
	var out []FileInfo
	for _, dev := range devs {
		if deviceRe != nil && !deviceRe.MatchString(dev) {
			continue
		}
		dir := filepath.Join(root, dev)
		ents, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range ents {
			if e.IsDir() {
				continue
			}
			m := logFileRe.FindStringSubmatch(e.Name())
			if m == nil {
				continue
			}
			if kind != "" && kind != "all" && m[1] != kind {
				continue
			}
			suffix := 0
			if m[3] != "" {
				suffix, _ = strconv.Atoi(m[3])
			}
			fi := FileInfo{
				Device: dev, Path: filepath.Join(dir, e.Name()), Name: e.Name(),
				Kind: m[1], Day: m[2], Suffix: suffix,
			}
			if info, err := e.Info(); err == nil {
				fi.Size = info.Size()
				fi.ModTime = info.ModTime()
			}
			out = append(out, fi)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Device != b.Device {
			return a.Device < b.Device
		}
		if a.Day != b.Day {
			return a.Day > b.Day
		}
		if a.Suffix != b.Suffix {
			return a.Suffix > b.Suffix
		}
		return a.Kind < b.Kind
	})
	return out, nil
}

// Tail: 每个匹配设备取最新一份指定通道的日志（serial 或 events），从文件
// 尾部回读最后 n 行（grep 非空时只保留匹配行）。单文件最多回读
// defaultTailScan 字节。
func Tail(root string, deviceRe *regexp.Regexp, kind string, n int, grep *regexp.Regexp) ([]Line, error) {
	kind, err := NormalizeKind(kind)
	if err != nil {
		return nil, err
	}
	if n <= 0 {
		n = 100
	}
	files, err := Files(root, deviceRe, kind)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	out := []Line{}
	for _, f := range files {
		if seen[f.Device] {
			continue
		}
		seen[f.Device] = true
		lines, err := tailFile(f.Path, n, grep)
		if err != nil {
			continue
		}
		rel, _ := filepath.Rel(root, f.Path)
		for _, text := range lines {
			out = append(out, Line{Device: f.Device, File: rel, Text: text})
		}
	}
	return out, nil
}

// tailFile: 从尾部按块回读，凑够 n 条（过滤后）候选行即停。首行在不完整
// 边界上时丢弃（它只是被截断的半行）。
func tailFile(path string, n int, grep *regexp.Regexp) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	size := st.Size()
	var buf []byte
	pos := size
	for pos > 0 && size-pos < defaultTailScan {
		chunk := int64(tailChunk)
		if pos < chunk {
			chunk = pos
		}
		pos -= chunk
		part := make([]byte, chunk)
		if _, err := f.ReadAt(part, pos); err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
		buf = append(part, buf...)
		if countLines(buf, pos > 0, grep) >= n {
			break
		}
	}
	lines := splitLines(buf, pos > 0)
	var out []string
	for _, ln := range lines {
		if grep != nil && !grep.MatchString(ln) {
			continue
		}
		out = append(out, ln)
	}
	if len(out) > n {
		out = out[len(out)-n:]
	}
	return out, nil
}

// splitLines: 按行切分；partialHead 为真时丢弃首个不完整行。
func splitLines(buf []byte, partialHead bool) []string {
	raw := bytes.Split(buf, []byte{'\n'})
	if partialHead && len(raw) > 0 {
		raw = raw[1:]
	}
	if len(raw) > 0 && len(raw[len(raw)-1]) == 0 {
		raw = raw[:len(raw)-1] // 文件以换行结尾时的空尾段
	}
	out := make([]string, 0, len(raw))
	for _, b := range raw {
		out = append(out, strings.TrimSuffix(string(b), "\r"))
	}
	return out
}

// countLines: 统计切分后的完整行数（同样的部分首行规则）。
func countLines(buf []byte, partialHead bool, grep *regexp.Regexp) int {
	cnt := 0
	for _, ln := range splitLines(buf, partialHead) {
		if grep == nil || grep.MatchString(ln) {
			cnt++
		}
	}
	return cnt
}

// Search: 从新到旧扫描匹配设备指定通道的日志，收集最多 max 条匹配行。
func Search(root string, deviceRe *regexp.Regexp, kind string, pattern *regexp.Regexp, max int) ([]Line, error) {
	if pattern == nil {
		return nil, errors.New("search: pattern 不能为空")
	}
	kind, err := NormalizeKind(kind)
	if err != nil {
		return nil, err
	}
	if max <= 0 {
		max = 200
	}
	files, err := Files(root, deviceRe, kind)
	if err != nil {
		return nil, err
	}
	sort.Slice(files, func(i, j int) bool { return files[i].ModTime.After(files[j].ModTime) })
	out := []Line{}
	for _, fi := range files {
		if len(out) >= max {
			break
		}
		rel, _ := filepath.Rel(root, fi.Path)
		lines, err := searchFile(fi.Path, pattern, max-len(out))
		if err != nil {
			continue
		}
		for _, l := range lines {
			l.Device, l.File = fi.Device, rel
			out = append(out, l)
		}
	}
	return out, nil
}

func searchFile(path string, pattern *regexp.Regexp, max int) ([]Line, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), maxLineBytes)
	var out []Line
	no := 0
	for sc.Scan() {
		no++
		text := sc.Text()
		if !pattern.MatchString(text) {
			continue
		}
		out = append(out, Line{LineNo: no, Text: text})
		if len(out) >= max {
			break
		}
	}
	return out, sc.Err()
}

// Paths: Files 的路径列表（供 analyze 等离线命令消费）。
func Paths(files []FileInfo) []string {
	out := make([]string, len(files))
	for i, f := range files {
		out[i] = f.Path
	}
	return out
}

// Compile: 空串返回 nil（= 不过滤），否则编译正则并带字段名报错。
func Compile(pattern, field string) (*regexp.Regexp, error) {
	if pattern == "" {
		return nil, nil
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, fmt.Errorf("%s 正则无效: %w", field, err)
	}
	return re, nil
}

// NormalizeKind: 通道名归一（空 = serial）。Tail/Search 一次只读一个通道。
func NormalizeKind(kind string) (string, error) {
	switch kind {
	case "", "serial":
		return "serial", nil
	case "events":
		return "events", nil
	default:
		return "", fmt.Errorf("kind 只能是 serial | events（收到 %q）", kind)
	}
}
