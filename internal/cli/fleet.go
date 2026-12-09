// fleet 子命令：单点配置、全网生效的热配置（sinks/signatures_extra/
// proxy_tap_exclude/exclude/names）。其余配置仍需改 config.json 并重启。
package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/mickeyzzc/serialtap/internal/config"
	"github.com/mickeyzzc/serialtap/internal/ctl"
	"github.com/mickeyzzc/serialtap/internal/daemon"
)

// handleFleet: 守护进程侧的 fleet ctl 处理（本机或经 mesh 转发到达）。
func handleFleet(d *daemon.Daemon, req ctl.Request, respond func(ctl.Response)) {
	switch req.Action {
	case "", "get":
		info := d.FleetInfo()
		fc := info.Config
		respond(ctl.Response{OK: true, Fleet: &fc, FleetRev: info.Rev,
			FleetBy: info.By, FleetAt: info.At,
			Line: fmt.Sprintf("rev=%s source=%s", info.Rev, info.Source)})
	case "set":
		if req.Fleet == nil {
			respond(ctl.Response{OK: false, Error: "fleet set 需要配置文档"})
			return
		}
		rev, err := d.ApplyFleet(*req.Fleet, d.SelfName())
		if err != nil {
			respond(ctl.Response{OK: false, Error: err.Error(), FleetRev: rev})
			return
		}
		respond(ctl.Response{OK: true, Fleet: req.Fleet, FleetRev: rev, Line: "applied"})
	case "clear":
		if err := d.ClearFleet(d.SelfName()); err != nil {
			respond(ctl.Response{OK: false, Error: err.Error()})
			return
		}
		respond(ctl.Response{OK: true, Line: "cleared"})
	default:
		respond(ctl.Response{OK: false, Error: "未知 fleet action: " + req.Action})
	}
}

func cmdFleet(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("用法: fleet <status|set|push|clear>（见 serialtap 用法）")
	}
	switch args[0] {
	case "status":
		return cmdFleetStatus(args[1:])
	case "set":
		return cmdFleetSet(args[1:])
	case "push":
		return cmdFleetPush(args[1:])
	case "clear":
		return cmdFleetClear(args[1:])
	}
	return fmt.Errorf("未知 fleet 子命令: %s（status | set | push | clear）", args[0])
}

// ctlFleet: 发一条 fleet 请求，收集首个响应（含远端经 mesh 转发的响应）。
func ctlFleet(sock string, req ctl.Request) (ctl.Response, error) {
	var resp ctl.Response
	err := ctlSend(sock, req, func(r ctl.Response) bool {
		resp = r
		return true
	})
	return resp, err
}

// loadFleetFile: 接受裸 FleetConfig，或 fleet status --json / 落盘文档的
// {"config": {...}} 形态（方便把某节点的快照直接推到全网）。
func loadFleetFile(path string) (config.FleetConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return config.FleetConfig{}, err
	}
	var probe struct {
		Config *config.FleetConfig `json:"config"`
	}
	if err := json.Unmarshal(data, &probe); err == nil && probe.Config != nil {
		return *probe.Config, nil
	}
	var fc config.FleetConfig
	if err := json.Unmarshal(data, &fc); err != nil {
		return config.FleetConfig{}, fmt.Errorf("fleet 配置解析失败（%s）: %w", path, err)
	}
	return fc, nil
}

func printFleet(fc config.FleetConfig, rev, by string, at int64) {
	fmt.Printf("rev      %s\n", rev)
	if by != "" {
		fmt.Printf("来源     %s @ %s\n", by, time.UnixMilli(at).Format("2006-01-02 15:04:05"))
	}
	if len(fc.Sinks) == 0 {
		fmt.Println("sinks    （无外发目标）")
	}
	for i, s := range fc.Sinks {
		fmt.Printf("sinks[%d] %-14s %s\n", i, s.Type, s.URL)
	}
	fmt.Printf("签名追加  %s\n", orNone(strings.Join(fc.ExtraSigs, " | ")))
	fmt.Printf("透传剔除  %s\n", orNone(fc.ProxyTapExclude))
	fmt.Printf("排除设备  %s\n", orNone(strings.Join(fc.Exclude, " | ")))
	for _, n := range fc.Names {
		fmt.Printf("命名      %-40s → %s\n", n.Match, n.Name)
	}
}

func orNone(s string) string {
	if s == "" {
		return "（无）"
	}
	return s
}

func cmdFleetStatus(args []string) error {
	fs := flag.NewFlagSet("fleet status", flag.ExitOnError)
	sock := fs.String("sock", "", "控制 socket 路径")
	jsonOut := fs.Bool("json", false, "输出 JSON")
	parseFlags(fs, args)

	resp, err := ctlFleet(*sock, ctl.Request{Cmd: "fleet", Action: "get"})
	if err != nil {
		return err
	}
	if !resp.OK {
		return fmt.Errorf("%s", resp.Error)
	}
	if *jsonOut {
		out, _ := json.Marshal(map[string]any{
			"config": resp.Fleet, "rev": resp.FleetRev, "by": resp.FleetBy, "at": resp.FleetAt,
		})
		fmt.Println(string(out))
		return nil
	}
	if resp.Fleet == nil {
		fmt.Println("（无 fleet 配置）")
		return nil
	}
	printFleet(*resp.Fleet, resp.FleetRev, resp.FleetBy, resp.FleetAt)
	return nil
}

func cmdFleetSet(args []string) error {
	fs := flag.NewFlagSet("fleet set", flag.ExitOnError)
	sock := fs.String("sock", "", "控制 socket 路径")
	file := fs.String("file", "", "fleet 配置 JSON（FleetConfig 或 {\"config\":…} 快照）")
	pos := parseFlags(fs, args)
	if *file == "" && len(pos) > 0 {
		*file = pos[0]
	}
	if *file == "" {
		return fmt.Errorf("fleet set 需要配置文件：--file F（或位置参数）")
	}
	fc, err := loadFleetFile(*file)
	if err != nil {
		return err
	}
	var respErr string
	err = ctlSend(*sock, ctl.Request{Cmd: "fleet", Action: "set", Fleet: &fc}, func(r ctl.Response) bool {
		if !r.OK {
			respErr = r.Error
			return true
		}
		fmt.Printf("已应用 rev=%s（已持久化到日志根目录，重启后仍生效）\n", r.FleetRev)
		return true
	})
	if respErr != "" {
		return fmt.Errorf("%s", respErr)
	}
	return err
}

func cmdFleetClear(args []string) error {
	fs := flag.NewFlagSet("fleet clear", flag.ExitOnError)
	sock := fs.String("sock", "", "控制 socket 路径")
	push := fs.Bool("push", false, "同时清除所有在线 mesh 节点")
	parseFlags(fs, args)

	if err := fleetClearOne(*sock, ""); err != nil {
		return err
	}
	fmt.Println("本机：已清除，恢复 config.json 基线")
	if *push {
		return fleetBroadcast(*sock, ctl.Request{Cmd: "fleet", Action: "clear"}, "all")
	}
	return nil
}

func fleetClearOne(sock, peer string) error {
	var respErr string
	err := ctlSend(sock, ctl.Request{Cmd: "fleet", Action: "clear", Peer: peer}, func(r ctl.Response) bool {
		if !r.OK {
			respErr = r.Error
		}
		return true
	})
	if respErr != "" {
		return fmt.Errorf("%s", respErr)
	}
	return err
}

// cmdFleetPush: 把一份 fleet 文档推到所有（或指定）在线节点。
// --file 省略 = 推送本机当前生效的文档。
func cmdFleetPush(args []string) error {
	fs := flag.NewFlagSet("fleet push", flag.ExitOnError)
	sock := fs.String("sock", "", "控制 socket 路径")
	file := fs.String("file", "", "先在本机应用再推送的配置（省略 = 推当前生效文档）")
	peerSel := fs.String("peer", "all", "目标节点：all 或节点名/ID 前缀")
	parseFlags(fs, args)

	if *file != "" {
		fc, err := loadFleetFile(*file)
		if err != nil {
			return err
		}
		var respErr string
		err = ctlSend(*sock, ctl.Request{Cmd: "fleet", Action: "set", Fleet: &fc}, func(r ctl.Response) bool {
			if !r.OK {
				respErr = r.Error
				return true
			}
			fmt.Printf("本机：已应用 rev=%s\n", r.FleetRev)
			return true
		})
		if respErr != "" {
			return fmt.Errorf("本机应用失败: %s", respErr)
		}
		if err != nil {
			return err
		}
	}

	// 当前文档 + 版本
	resp, err := ctlFleet(*sock, ctl.Request{Cmd: "fleet", Action: "get"})
	if err != nil {
		return err
	}
	if !resp.OK || resp.Fleet == nil {
		return fmt.Errorf("读取本机 fleet 配置失败: %s", resp.Error)
	}
	doc := *resp.Fleet
	fmt.Printf("推送文档 rev=%s → %s\n", resp.FleetRev, *peerSel)
	return fleetBroadcast(*sock, ctl.Request{Cmd: "fleet", Action: "set", Fleet: &doc}, *peerSel)
}

// fleetBroadcast: 按 mesh 聚合视图逐个节点转发请求（本机由调用方处理）。
func fleetBroadcast(sock string, req ctl.Request, peerSel string) error {
	var peers []ctl.PeerStatus
	var respErr string
	err := ctlSend(sock, ctl.Request{Cmd: "mesh"}, func(r ctl.Response) bool {
		if !r.OK {
			respErr = r.Error
			return true
		}
		peers = r.Peers
		return true
	})
	if respErr != "" {
		return fmt.Errorf("%s", respErr)
	}
	if err != nil {
		return err
	}

	matched := 0
	failed := 0
	for _, p := range peers {
		if peerSel != "all" && !peerMatches(p, peerSel) {
			continue
		}
		matched++
		if p.State != "online" {
			fmt.Printf("  %-18s 跳过：离线\n", p.Name)
			continue
		}
		r2 := req
		r2.Peer = p.Name
		var perr string
		got := false
		err := ctlSend(sock, r2, func(r ctl.Response) bool {
			got = true
			switch {
			case !r.OK:
				perr = r.Error
			case req.Action == "set" && r.FleetRev == "":
				perr = "对端未返回版本号（serialtap 版本过旧？）"
			case req.Action == "clear" && r.Line != "cleared":
				perr = "对端未确认清除（serialtap 版本过旧？）"
			default:
				fmt.Printf("  %-18s ✓ %s\n", p.Name, r.Line)
			}
			return true
		})
		if err != nil {
			perr = err.Error()
		} else if !got {
			perr = "无响应（对端版本过旧？）"
		}
		if perr != "" {
			failed++
			fmt.Printf("  %-18s ✗ %s\n", p.Name, perr)
		}
	}
	if matched == 0 {
		return fmt.Errorf("没有匹配的 mesh 节点: %s", peerSel)
	}
	if failed > 0 {
		return fmt.Errorf("%d 个节点失败（详见上方输出）", failed)
	}
	return nil
}

func peerMatches(p ctl.PeerStatus, sel string) bool {
	if strings.EqualFold(p.Name, sel) || strings.EqualFold(p.ID, sel) {
		return true
	}
	return strings.HasPrefix(p.ID, sel) || strings.HasPrefix(p.Name, sel)
}
