package cli

import (
	"os"
	"path/filepath"
	"testing"
)

// logs 子命令：真实日志目录走全链路（文件列表/尾部/过滤/JSON）。
func TestLogsCommand(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "alpha")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "serial-20260101.log"), []byte("hello\nworld\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cases := [][]string{
		{"logs", "--root", root},
		{"logs", "alpha", "--lines", "1", "--root", root},
		{"logs", "--grep", "wor", "--root", root},
		{"logs", "--files", "--root", root},
		{"logs", "--files", "--json", "--root", root},
		{"logs", "--json", "--root", root},
		{"logs", "--json", "--root", root, "--config", filepath.Join(root, "nope.json")}, // 配置不存在 → 报错
		{"list", "--json"},
	}
	wantCodes := []int{0, 0, 0, 0, 0, 0, 1, 0}
	for i, args := range cases {
		if code := Run(args); code != wantCodes[i] {
			t.Fatalf("%v 退出码 %d, want %d", args, code, wantCodes[i])
		}
	}

	// 坏正则 / 坏 --lines 由 flag 兜底
	if code := Run([]string{"logs", "(", "--root", root}); code != 1 {
		t.Fatalf("坏设备正则应退出码 1: %d", code)
	}
	if code := Run([]string{"logs", "--grep", "(", "--root", root}); code != 1 {
		t.Fatalf("坏 grep 正则应退出码 1: %d", code)
	}
	// 空根目录：正常返回（无匹配）
	if code := Run([]string{"logs", "--root", t.TempDir()}); code != 0 {
		t.Fatalf("空目录应退出码 0: %d", code)
	}
}
