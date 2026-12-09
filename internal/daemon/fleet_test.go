package daemon

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mickeyzzc/serialtap/internal/config"
	"github.com/mickeyzzc/serialtap/internal/device"
	"github.com/mickeyzzc/serialtap/internal/testutil"
)

func TestFleetApplyAndClear(t *testing.T) {
	root := t.TempDir()
	var mu sync.Mutex
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, string(b))
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	cfg := config.DefaultConfig()
	cfg.Root = root
	cfg.MeshName = "bench-a"
	cfg.ExtraSigs = []string{"BASE-SIG"}
	cfg.ProxyTapExclude = "^BASE "
	cfg.Names = []config.NameRule{{Match: "base", Name: "base"}}

	d, err := New(cfg, nil, func() ([]device.DeviceInfo, error) { return nil, nil }, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Shutdown)

	fc := config.FleetConfig{
		Sinks:           []config.SinkConfig{{Type: "loki", URL: srv.URL, Batch: 1, FlushMs: 10}},
		ExtraSigs:       []string{"FLEET-SIG"},
		ProxyTapExclude: "^#S1 ",
		Exclude:         []string{"^ignore$"},
		Names:           []config.NameRule{{Match: "fleet", Name: "f"}},
	}
	rev, err := d.ApplyFleet(fc, "bench-b")
	if err != nil {
		t.Fatal(err)
	}
	if rev != fc.Rev() {
		t.Fatalf("rev = %s, want %s", rev, fc.Rev())
	}

	info := d.FleetInfo()
	if info.Source != "fleet" || info.By != "bench-b" || info.Rev != rev || info.At == 0 {
		t.Fatalf("FleetInfo = %+v", info)
	}
	if got := d.currentNames(); len(got) != 1 || got[0].Name != "f" {
		t.Fatalf("names = %+v", got)
	}
	if got := d.currentExcl(); len(got) != 1 || !got[0].MatchString("ignore") {
		t.Fatalf("exclude = %v", got)
	}
	if _, ok := d.eng.Match("FLEET-SIG"); !ok {
		t.Fatal("新增签名未生效")
	}
	if _, ok := d.eng.Match("BASE-SIG"); ok {
		t.Fatal("旧签名应被替换")
	}
	if ex := d.currentTapExclude(); ex == nil || !ex.MatchString("#S1 x") {
		t.Fatalf("tap exclude = %v", ex)
	}
	if eff := d.effectiveCfg(); eff.ProxyTapExclude != "^#S1 " || len(eff.Sinks) != 1 {
		t.Fatalf("effectiveCfg = %+v", eff)
	}

	// 外发即时走新目标
	d.tapFor("devA")("serial", "hello fleet", time.Now())
	testutil.WaitFor(t, 3*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		for _, b := range bodies {
			if strings.Contains(b, "hello fleet") {
				return true
			}
		}
		return false
	}, "fleet sinks 未收到日志")

	// 持久化
	st, err := config.LoadFleet(root)
	if err != nil {
		t.Fatal(err)
	}
	if st == nil || st.Rev != rev || st.UpdatedBy != "bench-b" {
		t.Fatalf("持久化 = %+v", st)
	}

	// 清除：恢复基线并删除覆盖文件
	if err := d.ClearFleet("bench-b"); err != nil {
		t.Fatal(err)
	}
	if info := d.FleetInfo(); info.Source != "config" {
		t.Fatalf("clear 后 source = %s", info.Source)
	}
	if _, ok := d.eng.Match("BASE-SIG"); !ok {
		t.Fatal("基线签名未恢复")
	}
	if got := d.currentNames(); len(got) != 1 || got[0].Name != "base" {
		t.Fatalf("基线 names = %+v", got)
	}
	if ex := d.currentTapExclude(); ex == nil || !ex.MatchString("BASE x") {
		t.Fatalf("基线 tap exclude = %v", ex)
	}
	if _, err := os.Stat(config.FleetPath(root)); !os.IsNotExist(err) {
		t.Fatalf("覆盖文件应已删除: %v", err)
	}
}

func TestFleetRejectsInvalid(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Root = t.TempDir()
	d, err := New(cfg, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Shutdown)

	cases := []config.FleetConfig{
		{Exclude: []string{"("}},
		{Names: []config.NameRule{{Match: "(", Name: "x"}}},
		{ProxyTapExclude: "("},
		{Sinks: []config.SinkConfig{{Type: "nope"}}},
		{Sinks: []config.SinkConfig{{Type: "loki"}}}, // 缺 url
	}
	for _, fc := range cases {
		if _, err := d.ApplyFleet(fc, "x"); err == nil {
			t.Fatalf("%+v 应被拒绝", fc)
		}
	}
	// 全部失败 → 现状不变、不落盘
	if d.FleetInfo().Source != "config" {
		t.Fatal("失败不应改变现状")
	}
	if _, err := os.Stat(config.FleetPath(cfg.Root)); !os.IsNotExist(err) {
		t.Fatal("失败不应写盘")
	}
}

// 启动时加载已持久化的覆盖文档。
func TestFleetLoadedAtStartup(t *testing.T) {
	root := t.TempDir()
	fc := config.FleetConfig{
		ExtraSigs: []string{"BOOT-FLEET"},
		Names:     []config.NameRule{{Match: "boot", Name: "booted"}},
	}
	if err := config.SaveFleet(root, config.FleetState{
		Rev: fc.Rev(), UpdatedBy: "bench-z", UpdatedAt: time.Now(), Config: fc,
	}); err != nil {
		t.Fatal(err)
	}
	cfg := config.DefaultConfig()
	cfg.Root = root
	d, err := New(cfg, nil, func() ([]device.DeviceInfo, error) { return nil, nil }, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Shutdown)
	if info := d.FleetInfo(); info.Source != "fleet" || info.By != "bench-z" {
		t.Fatalf("启动未加载 fleet: %+v", info)
	}
	if _, ok := d.eng.Match("BOOT-FLEET"); !ok {
		t.Fatal("启动签名未生效")
	}
}
