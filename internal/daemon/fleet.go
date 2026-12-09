// fleet 热配置：单点下发、全网生效的配置子集应用与持久化。
package daemon

import (
	"fmt"
	"regexp"
	"time"

	"github.com/mickeyzzc/serialtap/internal/config"
	"github.com/mickeyzzc/serialtap/internal/device"
	"github.com/mickeyzzc/serialtap/internal/sink"
)

// fleetRuntime: fleet 文档的已编译形态（原子替换，读者无锁）。
type fleetRuntime struct {
	fc         config.FleetConfig
	excl       []*regexp.Regexp
	tapExclude *regexp.Regexp
	by         string
	at         time.Time
}

// FleetInfo: 当前热配置状态（CLI fleet status / mesh 聚合可见）。
type FleetInfo struct {
	Config config.FleetConfig `json:"config"`
	Rev    string             `json:"rev"`
	Source string             `json:"source"` // fleet（覆盖文档）| config（基线）
	By     string             `json:"by,omitempty"`
	At     int64              `json:"at,omitempty"` // UnixMilli
}

// compileFleet: 预编译 fleet 文档里的全部正则（非法即整体拒绝）。
func compileFleet(fc config.FleetConfig) (*fleetRuntime, error) {
	excl, bad := device.CompilePatterns(fc.Exclude)
	if len(bad) > 0 {
		return nil, fmt.Errorf("exclude 正则无效: %v", bad)
	}
	for _, r := range fc.Names {
		if _, err := regexp.Compile(r.Match); err != nil {
			return nil, fmt.Errorf("names 规则正则无效 %q: %w", r.Match, err)
		}
	}
	var tap *regexp.Regexp
	if fc.ProxyTapExclude != "" {
		re, err := regexp.Compile(fc.ProxyTapExclude)
		if err != nil {
			return nil, fmt.Errorf("proxy_tap_exclude 正则无效: %w", err)
		}
		tap = re
	}
	return &fleetRuntime{fc: fc, excl: excl, tapExclude: tap}, nil
}

func compileTapExclude(pattern string) *regexp.Regexp {
	if pattern == "" {
		return nil
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil
	}
	return re
}

// currentExcl / currentNames / currentTapExclude: fleet 覆盖优先，否则基线。
func (d *daemon) currentExcl() []*regexp.Regexp {
	if rt := d.fleetRT.Load(); rt != nil {
		return rt.excl
	}
	return d.excl
}

func (d *daemon) currentNames() []config.NameRule {
	if rt := d.fleetRT.Load(); rt != nil {
		return rt.fc.Names
	}
	return d.cfg.Names
}

func (d *daemon) currentTapExclude() *regexp.Regexp {
	if rt := d.fleetRT.Load(); rt != nil {
		return rt.tapExclude
	}
	return compileTapExclude(d.cfg.ProxyTapExclude)
}

// effectiveCfg: 新采集器使用的配置视图（热键取 fleet 当前值）。
func (d *daemon) effectiveCfg() config.Config {
	c := d.cfg
	if rt := d.fleetRT.Load(); rt != nil {
		rt.fc.Apply(&c)
	}
	return c
}

// tapFor: 设备行转发回调——每行按当前 sinks 实例分发，fleet 热切换即时生效。
func (d *daemon) tapFor(deviceName string) func(channel, line string, at time.Time) {
	return func(channel, line string, at time.Time) {
		if m := d.sinks.Load(); m != nil {
			m.Forward(deviceName, channel, line, at)
		}
	}
}

// FleetInfo: 当前生效的热配置（fleet 覆盖或基线）。
func (d *daemon) FleetInfo() FleetInfo {
	if rt := d.fleetRT.Load(); rt != nil {
		return FleetInfo{Config: rt.fc, Rev: rt.fc.Rev(), Source: "fleet",
			By: rt.by, At: rt.at.UnixMilli()}
	}
	excl := make([]string, 0, len(d.excl))
	for _, re := range d.excl {
		excl = append(excl, re.String())
	}
	fc := config.FleetConfig{
		Sinks:           d.cfg.Sinks,
		ExtraSigs:       d.cfg.ExtraSigs,
		ProxyTapExclude: d.cfg.ProxyTapExclude,
		Exclude:         excl,
		Names:           d.cfg.Names,
	}
	return FleetInfo{Config: fc, Rev: fc.Rev(), Source: "config"}
}

// SelfName: 节点名（fleet 文档的 UpdatedBy；空则主机名）。
func (d *daemon) SelfName() string { return d.selfName }

// applyFleetLocked: 全量预构建成功后才切换（sinks 建不起来 → 现状不动）。
// 调用方持有 fleetMu。
func (d *daemon) applyFleetLocked(fc config.FleetConfig, by string, at time.Time) error {
	rt, err := compileFleet(fc)
	if err != nil {
		return err
	}
	newSinks, err := sink.New(fc.Sinks, d.logf)
	if err != nil {
		return fmt.Errorf("sinks 配置无效: %w", err)
	}
	rt.by, rt.at = by, at

	if old := d.sinks.Swap(newSinks); old != nil {
		old.Close() // 冲刷旧队列（有界）
	}
	d.fleetRT.Store(rt)
	d.eng.Reload(fc.ExtraSigs)
	d.colMu.RLock()
	for _, c := range d.collectors {
		c.SetProxyTapExclude(rt.tapExclude)
	}
	d.colMu.RUnlock()
	return nil
}

// loadFleetState: 启动时应用已持久化的覆盖文档（不重复写盘）。
func (d *daemon) loadFleetState(st *config.FleetState) error {
	d.fleetMu.Lock()
	defer d.fleetMu.Unlock()
	return d.applyFleetLocked(st.Config, st.UpdatedBy, st.UpdatedAt)
}

// ApplyFleet: 应用并持久化 fleet 热配置，返回文档版本号。
// 运行期全部生效后才写盘；写盘失败会返回错误（但内存中已生效）。
func (d *daemon) ApplyFleet(fc config.FleetConfig, by string) (string, error) {
	d.fleetMu.Lock()
	defer d.fleetMu.Unlock()
	at := time.Now()
	if err := d.applyFleetLocked(fc, by, at); err != nil {
		return "", err
	}
	rev := fc.Rev()
	st := config.FleetState{Rev: rev, UpdatedAt: at, UpdatedBy: by, Config: fc}
	if err := config.SaveFleet(d.cfg.Root, st); err != nil {
		return rev, fmt.Errorf("已生效但持久化失败: %w", err)
	}
	d.logf("[fleet] 应用热配置 rev=%s by=%s sinks=%d extra_sigs=%d exclude=%d names=%d",
		rev, by, len(fc.Sinks), len(fc.ExtraSigs), len(fc.Exclude), len(fc.Names))
	return rev, nil
}

// ClearFleet: 删除覆盖文档并恢复 config.json（含启动 flag）基线。
func (d *daemon) ClearFleet(by string) error {
	d.fleetMu.Lock()
	defer d.fleetMu.Unlock()

	baseSinks, err := sink.New(d.cfg.Sinks, d.logf)
	if err != nil {
		return fmt.Errorf("基线 sinks 配置无效: %w", err)
	}
	if old := d.sinks.Swap(baseSinks); old != nil {
		old.Close()
	}
	d.fleetRT.Store(nil)
	d.eng.Reload(d.cfg.ExtraSigs)
	tap := compileTapExclude(d.cfg.ProxyTapExclude)
	d.colMu.RLock()
	for _, c := range d.collectors {
		c.SetProxyTapExclude(tap)
	}
	d.colMu.RUnlock()

	if err := config.RemoveFleet(d.cfg.Root); err != nil {
		return fmt.Errorf("已恢复基线但删除覆盖文件失败: %w", err)
	}
	d.logf("[fleet] 已清除覆盖配置，恢复基线 by=%s", by)
	return nil
}
