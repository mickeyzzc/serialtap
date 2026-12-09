package config

import (
	"os"
	"runtime"
	"testing"
)

func TestFleetRevStable(t *testing.T) {
	fc := FleetConfig{
		Sinks:     []SinkConfig{{Type: "loki", URL: "http://x"}},
		ExtraSigs: []string{"ERR"},
	}
	if r1, r2 := fc.Rev(), fc.Rev(); r1 == "" || r1 != r2 {
		t.Fatalf("rev 不稳定: %q %q", r1, r2)
	}
	other := fc
	other.ProxyTapExclude = "^#S1 "
	if other.Rev() == fc.Rev() {
		t.Fatal("内容不同 rev 应不同")
	}
}

func TestFleetApplyOnlyHotKeys(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Baud = 921600
	cfg.Sinks = []SinkConfig{{Type: "loki", URL: "http://base"}}
	cfg.ExtraSigs = []string{"base"}
	cfg.ProxyTapExclude = "^base "
	cfg.Exclude = []string{"^base$"}
	cfg.Names = []NameRule{{Match: "base", Name: "b"}}

	fc := FleetConfig{
		Sinks:     []SinkConfig{{Type: "syslog", URL: "udp://127.0.0.1:514"}},
		ExtraSigs: []string{"fleet"},
		Names:     []NameRule{{Match: "fleet", Name: "f"}},
	}
	fc.Apply(&cfg)
	if len(cfg.Sinks) != 1 || cfg.Sinks[0].Type != "syslog" {
		t.Fatalf("sinks = %+v", cfg.Sinks)
	}
	if len(cfg.ExtraSigs) != 1 || cfg.ExtraSigs[0] != "fleet" {
		t.Fatalf("extra = %v", cfg.ExtraSigs)
	}
	if cfg.ProxyTapExclude != "" || len(cfg.Exclude) != 0 {
		t.Fatalf("空字段应覆盖为空: %q %v", cfg.ProxyTapExclude, cfg.Exclude)
	}
	if len(cfg.Names) != 1 || cfg.Names[0].Name != "f" {
		t.Fatalf("names = %+v", cfg.Names)
	}
	if cfg.Baud != 921600 {
		t.Fatalf("非热键被改: baud=%d", cfg.Baud)
	}
}

func TestFleetSaveLoadRemove(t *testing.T) {
	root := t.TempDir()
	if st, err := LoadFleet(root); err != nil || st != nil {
		t.Fatalf("无文件应返回 nil: %v %v", st, err)
	}

	fc := FleetConfig{Sinks: []SinkConfig{{Type: "syslog", URL: "udp://127.0.0.1:514"}}}
	st := FleetState{Rev: fc.Rev(), UpdatedBy: "bench-a", Config: fc}
	if err := SaveFleet(root, st); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(FleetPath(root))
	if err != nil {
		t.Fatal(err)
	}
	// Windows 不支持 Unix 权限位（报告 0666），只在类 Unix 上校验
	if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("权限 = %o, want 600（可能含 sink token）", fi.Mode().Perm())
	}
	got, err := LoadFleet(root)
	if err != nil {
		t.Fatal(err)
	}
	if got.Rev != st.Rev || got.UpdatedBy != "bench-a" || got.Config.Sinks[0].URL != "udp://127.0.0.1:514" {
		t.Fatalf("roundtrip = %+v", got)
	}

	if err := RemoveFleet(root); err != nil {
		t.Fatal(err)
	}
	if err := RemoveFleet(root); err != nil {
		t.Fatalf("重复删除应幂等: %v", err)
	}

	// 坏 JSON 要报错（调用方决定忽略还是终止）
	if err := os.WriteFile(FleetPath(root), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadFleet(root); err == nil {
		t.Fatal("坏 JSON 应报错")
	}
}

func TestFleetOf(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Sinks = []SinkConfig{{Type: "loki", URL: "http://x"}}
	cfg.ExtraSigs = []string{"x"}
	cfg.Exclude = []string{"^d$"}
	cfg.Names = []NameRule{{Match: "d", Name: "dd"}}
	fc := FleetOf(cfg)
	if fc.Rev() != FleetOf(cfg).Rev() {
		t.Fatal("FleetOf 不稳定")
	}
	if len(fc.Sinks) != 1 || len(fc.ExtraSigs) != 1 || len(fc.Exclude) != 1 || len(fc.Names) != 1 {
		t.Fatalf("FleetOf = %+v", fc)
	}
}
