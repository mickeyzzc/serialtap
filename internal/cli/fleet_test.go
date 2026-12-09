package cli

import (
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/mickeyzzc/serialtap/internal/config"
	"github.com/mickeyzzc/serialtap/internal/ctl"
)

// fleet 子命令全链路：status / set / push（含 ro 节点拒绝）/ clear --push。
func TestFleetCLI(t *testing.T) {
	sock := ctlSockPath(t, "fleet")
	srv, err := ctl.Listen(sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)

	doc := config.FleetConfig{ExtraSigs: []string{"ERR"}}
	var mu sync.Mutex
	var sets []ctl.Request
	clears := 0

	go srv.Serve(func(req ctl.Request, respond func(ctl.Response)) {
		switch req.Cmd {
		case "fleet":
			switch req.Action {
			case "", "get":
				d := doc
				respond(ctl.Response{OK: true, Fleet: &d, FleetRev: d.Rev(), FleetBy: "bench-a", Line: "rev=" + d.Rev()})
			case "set":
				if req.Peer == "ro-node" {
					respond(ctl.Response{OK: false, Error: "节点以只读模式接入（mesh_access=ro）"})
					return
				}
				mu.Lock()
				sets = append(sets, req)
				mu.Unlock()
				respond(ctl.Response{OK: true, FleetRev: req.Fleet.Rev(), Line: "applied"})
			case "clear":
				mu.Lock()
				clears++
				mu.Unlock()
				respond(ctl.Response{OK: true, Line: "cleared"})
			}
		case "mesh":
			respond(ctl.Response{OK: true, Peers: []ctl.PeerStatus{
				{Name: "rpi400", ID: "aa11", State: "online"},
				{Name: "ro-node", ID: "bb22", State: "online"},
				{Name: "offline-node", ID: "cc33", State: "offline"},
			}})
		default:
			respond(ctl.Response{OK: true})
		}
	})

	if code := Run([]string{"fleet", "status", "--sock", sock}); code != 0 {
		t.Fatalf("fleet status 退出码 %d", code)
	}
	if code := Run([]string{"fleet", "status", "--json", "--sock", sock}); code != 0 {
		t.Fatalf("fleet status --json 退出码 %d", code)
	}

	dir := t.TempDir()
	f := filepath.Join(dir, "fleet.json")
	if err := os.WriteFile(f, []byte(`{"signatures_extra":["X"],"sinks":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := Run([]string{"fleet", "set", "--file", f, "--sock", sock}); code != 0 {
		t.Fatalf("fleet set 退出码 %d", code)
	}
	// 快照形态 {"config":…} 也接受
	fs := filepath.Join(dir, "snap.json")
	if err := os.WriteFile(fs, []byte(`{"rev":"x","config":{"exclude":["^d$"]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := Run([]string{"fleet", "set", fs, "--sock", sock}); code != 0 {
		t.Fatalf("fleet set 快照形态退出码 %d", code)
	}

	// push all：rpi400 成功、ro-node 被拒、offline 跳过 → 整体失败
	if code := Run([]string{"fleet", "push", "--sock", sock}); code != 1 {
		t.Fatalf("push 有节点失败应退出码 1: %d", code)
	}
	if code := Run([]string{"fleet", "push", "--peer", "rpi", "--sock", sock}); code != 0 {
		t.Fatalf("push 单点退出码 %d", code)
	}
	if code := Run([]string{"fleet", "push", "--peer", "nope", "--sock", sock}); code != 1 {
		t.Fatalf("push 无匹配节点应退出码 1: %d", code)
	}
	if code := Run([]string{"fleet", "clear", "--sock", sock}); code != 0 {
		t.Fatalf("fleet clear 退出码 %d", code)
	}
	if code := Run([]string{"fleet", "clear", "--push", "--sock", sock}); code != 0 {
		t.Fatalf("fleet clear --push 退出码 %d", code)
	}

	// 错误路径
	if code := Run([]string{"fleet", "set", "--file", filepath.Join(dir, "none.json"), "--sock", sock}); code != 1 {
		t.Fatalf("缺失文件应退出码 1: %d", code)
	}
	bad := filepath.Join(dir, "bad.json")
	_ = os.WriteFile(bad, []byte(`{`), 0o600)
	if code := Run([]string{"fleet", "set", "--file", bad, "--sock", sock}); code != 1 {
		t.Fatalf("坏 JSON 应退出码 1: %d", code)
	}
	if code := Run([]string{"fleet", "bogus"}); code != 1 {
		t.Fatalf("未知子命令应退出码 1: %d", code)
	}

	mu.Lock()
	defer mu.Unlock()
	// set(文件) + set(快照) + push(→rpi400) + push(--peer rpi) = 4 次
	if len(sets) != 4 {
		t.Fatalf("set 次数 = %d, want 4", len(sets))
	}
	if last := sets[len(sets)-1]; last.Peer != "rpi400" {
		t.Fatalf("最后一条 set peer = %q", last.Peer)
	}
	if clears != 4 { // clear + clear --push（本机 + 2 在线节点）
		t.Fatalf("clear 次数 = %d, want 4", clears)
	}
}
