// Package ctl 实现守护进程的本地控制通道：unix socket + JSON 行协议。
// 供 CLI（flash/release/status/pause/resume）与守护进程通信。
package ctl

import (
	"bufio"
	"encoding/json"
	"fmt"
	"github.com/mickeyzzc/serialtap/internal/facts"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mickeyzzc/serialtap/internal/authority"
	"github.com/mickeyzzc/serialtap/internal/board"
	"github.com/mickeyzzc/serialtap/internal/config"
	"github.com/mickeyzzc/serialtap/internal/flash"
)

// sunPathLimit: unix socket 路径字节上限（sockaddr_un 布局：Linux 108，darwin/*BSD 104）。
func sunPathLimit() int {
	if runtime.GOOS == "linux" {
		return 108
	}
	return 104
}

// Request: 客户端请求（一行 JSON）。
type Request struct {
	Cmd       string                  `json:"cmd"`                  // status | pause | resume | release | flash | proxy | reopen | reset | mesh
	Pattern   string                  `json:"pattern,omitempty"`    // 设备匹配正则（tty/name/key/by-id 任一）
	Peer      string                  `json:"peer,omitempty"`       // mesh 远端节点（名字/ID/唯一前缀/host:port）——非空 = 本地守护经 mesh 转发到该节点执行
	Target    string                  `json:"target,omitempty"`     // mesh-authority grant/revoke: 被授权方节点（不能用 Peer——Peer 会触发 mesh 转发）
	ForMs     int64                   `json:"for_ms,omitempty"`     // release: 限时自动回采
	UntilIdle bool                    `json:"until_idle,omitempty"` // release: 端口空闲后自动回采
	Spec      flash.Spec              `json:"spec,omitempty"`       // flash: 刷写参数
	Action    string                  `json:"action,omitempty"`     // proxy: start | stop；fleet: get | set | clear
	Listen    string                  `json:"listen,omitempty"`     // proxy start: 监听地址（空 = 127.0.0.1:0；非空 = 网络串口桥）
	Token     string                  `json:"token,omitempty"`      // proxy start: 接入令牌（客户端连上后须先发一行令牌；空 = 免鉴权）
	All       bool                    `json:"all,omitempty"`        // flash/reopen/reset/board: 模式匹配多台仍逐台执行（默认拒绝，防误伤在测设备）
	Board     *board.Spec             `json:"board,omitempty"`      // board: 读侧操作（info/partitions/nvs/dump）
	Fleet     *config.FleetConfig     `json:"fleet,omitempty"`      // fleet set: 下发的热配置文档
	Access    string                  `json:"access,omitempty"`     // mesh-approve: 该 peer 的接入级别 ro/rw（空 = 默认 rw）
	Policy    *authority.SignedPolicy `json:"policy,omitempty"`     // mesh-authority apply: 待应用策略
}

// DevState: status 返回的设备状态。
type DevState struct {
	Name          string            `json:"name"`
	Tty           string            `json:"tty"`
	Key           string            `json:"key"`
	State         string            `json:"state"`                    // collecting | paused | suspended | flashing
	Proxy         string            `json:"proxy,omitempty"`          // 透传会话客户端地址（空 = 无会话）
	ProxyEndpoint string            `json:"proxy_endpoint,omitempty"` // 透传监听端点（空 = 未开端点；注意与 Proxy 客户端地址区分）
	Opens         int64             `json:"opens,omitempty"`          // 成功 open 次数（健康：1 = 从未断线重开）
	LastData      int64             `json:"last_data,omitempty"`      // 最近读到字节的 UnixMilli（0 = 尚无数据）
	Info          map[string]string `json:"info,omitempty"`           // 身份摘要（facts：芯片/型号/IP…随 mesh 广播）
}

// PeerStatus: mesh 节点状态（cmd:"mesh" 聚合查询返回）。
type PeerStatus struct {
	ID              string     `json:"id"`
	Name            string     `json:"name"`
	Addr            string     `json:"addr"`
	State           string     `json:"state"` // online | offline
	Static          bool       `json:"static,omitempty"`
	LatencyMs       int64      `json:"latency_ms,omitempty"`
	Devices         []DevState `json:"devices,omitempty"`
	Err             string     `json:"err,omitempty"`
	Auth            string     `json:"auth,omitempty"`              // 本机视角的入站授权
	Access          string     `json:"access,omitempty"`            // 对端接入模式（ro=只读 / rw=可写）: approved（其余见 mesh pair）
	PeerAuthed      bool       `json:"peer_authed,omitempty"`       // 对端是否已授权本节点（链接 ack 得知）
	PeerAuthedKnown bool       `json:"peer_authed_known,omitempty"` // 对端授权状态是否已知（false 与"未知"区分）
	At              int64      `json:"at,omitempty"`                // mesh-pair: 敲门/批准时间（UnixMilli）
}

// Response: 服务端响应（一行 JSON；flash 会流式多行）。
type Response struct {
	OK        bool                    `json:"ok"`
	Error     string                  `json:"error,omitempty"`
	Event     string                  `json:"event,omitempty"` // flash-log | flash-done | board-log | board-done
	Line      string                  `json:"line,omitempty"`
	Code      int                     `json:"code,omitempty"`
	Devices   []DevState              `json:"devices,omitempty"`
	Peers     []PeerStatus            `json:"peers,omitempty"` // mesh: 聚合的远端节点状态
	Endpoint  string                  `json:"endpoint,omitempty"`
	Device    string                  `json:"device,omitempty"`
	DeviceKey string                  `json:"device_key,omitempty"`
	Facts     map[string]facts.Fact   `json:"facts,omitempty"`  // facts: 全量身份事实（含证据行）
	Access    string                  `json:"access,omitempty"` // status 响应携带的本节点接入模式（ro/rw）——mesh 聚合透传
	Fleet     *config.FleetConfig     `json:"fleet,omitempty"`  // fleet: 当前热配置
	FleetRev  string                  `json:"fleet_rev,omitempty"`
	FleetBy   string                  `json:"fleet_by,omitempty"`
	FleetAt   int64                   `json:"fleet_at,omitempty"`  // UnixMilli
	Pairs     []PeerStatus            `json:"pairs,omitempty"`     // mesh-admin: 本机配对表（approved/pending/revoked）
	Authority *authority.Status       `json:"authority,omitempty"` // authority 状态
	Self      *PeerStatus             `json:"self,omitempty"`      // mesh-admin: 本节点身份/接入级别
	PairCode  string                  `json:"pair_code,omitempty"` // mesh-code: 一次性配对码
	CodeExp   int64                   `json:"code_exp,omitempty"`  // 配对码过期时间（UnixMilli）
	Policy    *authority.SignedPolicy `json:"policy,omitempty"`    // mesh-authority export: 当前签名策略
}

// Handler: 请求处理。respond 可多次调用（flash 流式输出），最后一次带总结性状态。
type Handler func(req Request, respond func(Response))

// Server: unix socket 控制服务。
type Server struct {
	ln     net.Listener
	wg     sync.WaitGroup
	stopCh chan struct{}

	mu     sync.Mutex
	closed bool                  // Close 已开始（Serve 不得再注册新连接：wg.Add 与 wg.Wait 并发是数据竞争，#14）
	conns  map[net.Conn]struct{} // 已接受连接：Close 时逐个关闭，解除 handleConn 的 Scan 阻塞（#18）

	// Logf 可选：关闭兜底超时的告警进守护日志（空 = 静默放弃）。
	Logf func(format string, args ...any)
}

// closeGrace: Close 等待在途 handler 的兜底时限（在途 flash 等长操作不受
// 连接关闭影响；超时放弃等待 —— 进程即将退出，泄漏 goroutine 随进程消亡）。
// 变量供测试缩短。
var closeGrace = 3 * time.Second

// DefaultSocketPath: 平台相关（socketpath_unix.go / socketpath_windows.go）。

// Listen: 建立监听（socket 权限 0600，同用户专用）。
// socket 已被活着的实例持有 → 拒绝（防止第二实例偷走控制通道）；
// 仅残留文件（上次异常退出，无人监听）才清理接管。
func Listen(path string) (*Server, error) {
	if n := sunPathLimit(); len(path) >= n {
		// 提前拦截：超限路径在 BSD 系 bind 只报 "invalid argument"，没法排查
		return nil, fmt.Errorf("控制 socket 路径过长（本平台上限 %d 字节，建议放 /tmp 下）: %s", n, path)
	}
	if _, err := os.Stat(path); err == nil {
		if c, derr := net.DialTimeout("unix", path, time.Second); derr == nil {
			_ = c.Close()
			return nil, fmt.Errorf("控制 socket 已被另一个 serialtap 实例占用: %s", path)
		}
		_ = os.Remove(path) // 死 socket
	}
	// Windows 默认路径在 %LOCALAPPDATA%\serialtap 下，父目录可能不存在
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("控制 socket 目录创建失败: %w", err)
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, fmt.Errorf("控制 socket 监听失败: %w", err)
	}
	// Windows 的 AF_UNIX 无文件权限语义，Chmod 仅在类 Unix 上有实际效果
	if err := os.Chmod(path, 0o600); err != nil {
		_ = ln.Close()
		return nil, err
	}
	return &Server{ln: ln, stopCh: make(chan struct{}), conns: map[net.Conn]struct{}{}}, nil
}

// Serve: 接受循环（阻塞）。Close 后返回。
func (s *Server) Serve(h Handler) {
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			select {
			case <-s.stopCh:
				return // 正常关闭
			default:
				time.Sleep(10 * time.Millisecond) // 防 Accept 错误热自旋
				continue
			}
		}
		s.mu.Lock()
		if s.closed {
			// Close 已在进行：这条迟到连接不能注册（Add 不得与 Wait 并发），直接丢弃
			s.mu.Unlock()
			_ = conn.Close()
			continue
		}
		s.wg.Add(1)
		s.conns[conn] = struct{}{}
		s.mu.Unlock()
		go func() {
			defer func() {
				s.mu.Lock()
				delete(s.conns, conn)
				s.mu.Unlock()
				s.wg.Done()
			}()
			s.handleConn(conn, h)
		}()
	}
}

func (s *Server) handleConn(conn net.Conn, h Handler) {
	defer func() { _ = conn.Close() }()
	// 写超时 + 死连接标记：客户端停住（终端冻结/Ctrl+Z）后 socket 缓冲填满，
	// 无超时的 Write 会永久阻塞——flash 流式输出经 respond 卡住 scan 协程，
	// RunExec 的 <-done 等不到、opMu 永久被占，此后所有 flash/release 一律
	// "另一个操作进行中"直到重启守护（#56）。写失败一次即判死：后续响应
	// 丢弃、连接关闭，让 handler 正常走完退出路径。
	var dead atomic.Bool
	respond := func(r Response) {
		if dead.Load() {
			return
		}
		_ = conn.SetWriteDeadline(time.Now().Add(time.Duration(writeTimeoutMs.Load()) * time.Millisecond))
		if writeJSON(conn, r) != nil {
			dead.Store(true)
			_ = conn.Close()
		}
	}
	sc := bufio.NewScanner(conn)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		var req Request
		if err := json.Unmarshal(sc.Bytes(), &req); err != nil {
			respond(Response{OK: false, Error: "bad request: " + err.Error()})
			continue
		}
		h(req, respond)
	}
}

// Close: 停止接受，主动断开已接受的连接（解除 handleConn 的 Scan 阻塞），
// 限时等待在途 handler，删除 socket 文件。幂等。
//
// 只关 listener 不关连接的话，客户端保持连接（托盘轮询 / Web 面板 /
// flash 流式读取）期间 handleConn 永不返回，本函数就永不返回 ——
// 守护进程的退出路径（defer Close）随之挂死（#18）。
func (s *Server) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return // 幂等：重复 Close 不 panic（stopCh 只关一次）
	}
	s.closed = true
	close(s.stopCh)
	_ = s.ln.Close()
	for c := range s.conns {
		_ = c.Close()
	}
	s.mu.Unlock()

	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(closeGrace):
		// 在途 handler（如代理刷写）不受连接关闭影响 —— 兜底放弃等待
		if s.Logf != nil {
			s.Logf("[ctl] 关闭兜底：%d 个在途连接未结束，放弃等待", len(s.conns))
		}
	}
	_ = os.Remove(s.ln.Addr().String())
}

// writeTimeoutMs: 单次响应写超时（毫秒）。ctl 客户端是人/脚本终端——停住
// 属正常故障形态，守护进程侧必须能自愈（见 handleConn 注释）。atomic：
// 测试可热改，且前一个测试遗留的 handler 协程仍在读（Close 有 3s 宽限
// 期后放弃等待），普通 var 会被 -race 抓。
var writeTimeoutMs atomic.Int64

func init() { writeTimeoutMs.Store(5000) }

func writeJSON(conn net.Conn, r Response) error {
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	_, err = conn.Write(append(b, '\n'))
	return err
}

// Send: 客户端 —— 发送请求并消费响应流直到 flash-done（或首个非流响应）。
func Send(sockPath string, req Request, onEvent func(Response) bool) error {
	conn, err := net.Dial("unix", sockPath)
	if err != nil {
		return fmt.Errorf("连不上守护进程（%s）：未运行 serialtap run？%w", sockPath, err)
	}
	defer func() { _ = conn.Close() }()
	b, _ := json.Marshal(req)
	if _, err := conn.Write(append(b, '\n')); err != nil {
		return err
	}
	sc := bufio.NewScanner(conn)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		var r Response
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			continue
		}
		if onEvent == nil || onEvent(r) {
			return nil // 回调返回 true = 结束消费
		}
	}
	return sc.Err()
}
