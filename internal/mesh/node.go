package mesh

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/mickeyzzc/serialtap/internal/authority"
	"github.com/mickeyzzc/serialtap/internal/ctl"
)

// ProxyAPI: 节点为远端隧道提供本地代理端点的能力（由 daemon 实现——
// mesh 不 import daemon，依赖单向）。
type ProxyAPI interface {
	ProxyStart(pattern string) (endpoint, device, key string, err error)
	ProxyStop(pattern string) (n int, err error)
}

// Options: 节点配置与注入缝（测试注 BeaconTargets/NoUDP，生产走广播）。
type Options struct {
	Name        string
	Port        int         // 0 = 随机端口（测试）
	Key         string      // 预共享密钥口令
	AnnounceS   int         // beacon 间隔秒（0 = 5）
	StaticPeers []string    // 静态种子 "host:port"
	Root        string      // 日志根（node id 持久化 + 上传落盘 + 尾随源）
	Forward     ctl.Handler // 本机业务分发（cli 的 handler 闭包）——mesh 是它的第三个前端
	Proxy       ProxyAPI    // 隧道用（daemon 的 ProxyStart/Stop）
	Logf        func(string, ...any)
	AutoApprove bool   // 配对自动批准（PSK-only 旧行为；默认 false=需显式 mesh approve）
	AccessMode  string // 本节点接入权限："ro" = 只读（远端仅读），其余 = 可写（默认）

	// authority：最高权限节点。PubKey 是全网唯一的 Ed25519 公钥 pin；
	// KeyFile 只在 authority 节点配置（私钥），其余节点留空。
	AuthorityPubKey   string
	AuthorityKeyFile  string
	NewPeerAccess     string // 新批准 peer 的默认接入级别："ro"（配置默认）/ 其余 = rw
	AutoApproveAccess string // auto_approve 授予的接入级别：ro/rw；空 = 跟随 NewPeerAccess

	// 测试缝
	BeaconTargets   func(port int) []string // nil = 定向广播（生产）
	NoUDP           bool                    // 纯 TCP 节点（测试）
	PairRetryWait   time.Duration           // 未授权重试间隔（0=30s；测试缩短）
	LinkDialBackoff time.Duration           // 链接拨号退避基数（0=5s）
}

// Node: mesh 节点 = TCP 服务端 + UDP beacon + 客户端拨号器 + 注册表。
type Node struct {
	opt  Options
	sec  *Secrets
	self Ident
	reg  *Registry

	ln     net.Listener
	udp    *net.UDPConn
	ann    *Announcer
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	connMu sync.Mutex
	closed bool
	conns  map[net.Conn]struct{} // Close 时逐个关闭，解除 serveConn 的 Recv 阻塞（同 ctl.Server #18 纪律）

	mu      sync.Mutex
	uploads map[string]map[string]string // sid → name → 已落盘绝对路径
	upBytes map[string]int64             // sid → 累计落盘字节（#69 单会话上限）
	dlAuth  map[string]dlGrant           // token → 一次性下载授权（只登记本节点自建产物，#70 带 TTL）
	tunnels map[string]*tunnel           // pattern → 隧道
	callSeq uint64

	pairs        *PairStore         // 配对授权表（被链侧闸门）
	authorityPub ed25519.PublicKey  // pin 的最高权限节点公钥（nil = 未启用）
	authorityKey ed25519.PrivateKey // 仅 authority 节点持有
	authorityMu  sync.Mutex
	authority    AuthorityState // 已应用 epoch/策略/审计（持久化）
	policyMu     sync.Mutex     // 签名+应用串行（防并发 grant 抢同一 epoch）
	claimMu      sync.Mutex     // 一次性配对码（只存哈希）
	claim        pairCode

	pairConnMu sync.Mutex
	pairConns  map[string]map[net.Conn]struct{} // peer id → 活动连接（撤销授权立即断链）

	linkMu sync.Mutex
	links  map[string]*linkLoop // peer id → 自动链接循环（发现即拨、心跳保活、断线重连）
	linkSt map[string]linkState // peer id → 对端是否已授权本节点（Call 快速失败提示）

	salts saltCache // 近期已见 hello salt（#71 会话重放防线；进程内有效，不持久化）
}

// NewNode: 构造并启动（监听 + beacon + 注册表清扫）。Close 时全停。
func NewNode(opt Options) (*Node, error) {
	if opt.Key == "" {
		return nil, fmt.Errorf("mesh_key 为空：mesh 需要预共享密钥（serialtap mesh keygen 生成后配到所有 PC）")
	}
	sec, err := DeriveSecrets(opt.Key)
	if err != nil {
		return nil, err
	}
	announce := time.Duration(opt.AnnounceS) * time.Second
	if opt.AnnounceS <= 0 {
		announce = 5 * time.Second
	}
	name := opt.Name
	if name == "" {
		if h, herr := os.Hostname(); herr == nil {
			name = h
		} else {
			name = "serialtap"
		}
	}
	n := &Node{
		opt:       opt,
		sec:       sec,
		reg:       NewRegistry(3 * announce),
		uploads:   map[string]map[string]string{},
		upBytes:   map[string]int64{},
		dlAuth:    map[string]dlGrant{},
		tunnels:   map[string]*tunnel{},
		conns:     map[net.Conn]struct{}{},
		pairConns: map[string]map[net.Conn]struct{}{},
		links:     map[string]*linkLoop{},
		linkSt:    map[string]linkState{},
	}
	n.ctx, n.cancel = context.WithCancel(context.Background())

	id, err := loadOrCreateID(opt.Root)
	if err != nil {
		return nil, err
	}
	n.pairs, err = LoadPairStore(opt.Root)
	if err != nil {
		return nil, err
	}
	if opt.AuthorityPubKey != "" {
		pub, aerr := authority.ParsePublicKey(opt.AuthorityPubKey)
		if aerr != nil {
			return nil, fmt.Errorf("mesh_authority_pubkey 非法: %w", aerr)
		}
		n.authorityPub = pub
	}
	if opt.AuthorityKeyFile != "" {
		if n.authorityPub == nil {
			return nil, fmt.Errorf("配置了 authority 私钥（%s）但缺少 mesh_authority_pubkey", opt.AuthorityKeyFile)
		}
		priv, aerr := authority.LoadKey(opt.AuthorityKeyFile)
		if aerr != nil {
			return nil, fmt.Errorf("authority 私钥加载失败: %w", aerr)
		}
		pub, _ := priv.Public().(ed25519.PublicKey)
		if !pub.Equal(n.authorityPub) {
			return nil, fmt.Errorf("authority 私钥（%s）与 mesh_authority_pubkey 不匹配", opt.AuthorityKeyFile)
		}
		n.authorityKey = priv
	}
	n.authority, err = LoadAuthorityState(opt.Root)
	if err != nil {
		return nil, err
	}
	if n.authority.Fingerprint != n.authorityFingerprint() {
		// pin 换过（轮换/首次启用）：旧 epoch 与旧策略作废，不能挡新 authority。
		n.authority = AuthorityState{}
	}
	n.self = Ident{ID: id, Name: name, Port: opt.Port}

	if err := n.start(announce); err != nil {
		n.Close()
		return nil, err
	}
	return n, nil
}

func (n *Node) logf(format string, args ...any) {
	if n.opt.Logf != nil {
		n.opt.Logf(format, args...)
	}
}

// listen: 绑定 TCP 服务与 UDP beacon。两者必须同端口——beacon 广播目标端口
// 就是 TCP 端口（对端学到 addr 后直接拨 TCP），不能各自 :0。固定端口直接绑、
// 失败即报错；自动端口（:0）先经 UDP :0 探测再成对绑定，见下。
func (n *Node) listen() error {
	if n.opt.Port != 0 || n.opt.NoUDP {
		return n.listenPort(n.opt.Port)
	}
	// Windows 坑：TCP :0 临时分配的端口可能落在系统的 UDP 排除段（Hyper-V/WSL
	// 保留区间），同端口再显式绑 UDP 报 WSAEACCES——CI runner 与桌面环境都实际
	// 发生过。先拿一个 UDP 分配器给出的端口（天然避开 UDP 排除段），再 TCP/UDP
	// 显式绑同号；探测与显式绑之间端口被抢的竞态，换一个探测端口重试兜底。
	var lastErr error
	for i := 0; i < 5; i++ {
		probe, err := net.ListenUDP("udp", &net.UDPAddr{Port: 0})
		if err != nil {
			return fmt.Errorf("mesh beacon 端口探测失败: %w", err)
		}
		port := probe.LocalAddr().(*net.UDPAddr).Port
		_ = probe.Close()
		if err := n.listenPort(port); err != nil {
			lastErr = err
			n.logf("[mesh] 端口 %d 成对绑定失败（UDP 排除段嫌疑），换端口重试: %v", port, err)
			continue
		}
		return nil
	}
	return lastErr
}

// listenPort: 在给定端口上先 TCP 后 UDP 成对绑定（NoUDP 时只绑 TCP）。
// 任何一步失败都会关掉已绑的 socket 并原样返回，不改动 n.ln/n.udp/n.self.Port。
func (n *Node) listenPort(port int) error {
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
	if err != nil {
		return fmt.Errorf("mesh TCP 监听失败（端口 %d）: %w", port, err)
	}
	bindPort := ln.Addr().(*net.TCPAddr).Port
	if n.opt.NoUDP {
		n.ln = ln
		n.self.Port = bindPort
		return nil
	}
	udp, err := ListenBeacons(bindPort, n.self.ID, n.sec, func(b Beacon, from net.Addr) {
		if ua, ok := from.(*net.UDPAddr); ok {
			n.reg.UpsertBeacon(b, ua.IP)
			n.ensureLink(b.ID, net.JoinHostPort(ua.IP.String(), fmt.Sprintf("%d", b.Port)))
		}
	}, n.logf)
	if err != nil {
		_ = ln.Close()
		return err
	}
	n.ln = ln
	n.udp = udp
	n.self.Port = bindPort
	return nil
}

func (n *Node) start(announce time.Duration) error {
	n.startupSweep() // 陈旧产物清扫（#70）：上次运行遗留的超龄目录先清再服务
	if err := n.listen(); err != nil {
		return err
	}
	port := n.self.Port

	if !n.opt.NoUDP {
		targets := n.opt.BeaconTargets
		if targets == nil {
			targets = func(port int) []string {
				var out []string
				for _, a := range broadcastAddrs() {
					out = append(out, net.JoinHostPort(a, fmt.Sprintf("%d", port)))
				}
				return out
			}
		}
		self := Beacon{ID: n.self.ID, Name: n.self.Name, FP: n.sec.Fingerprint(n.self.ID)}
		n.ann = NewAnnouncer(self, port, announce, func() []string { return targets(port) }, n.logf)
	}
	n.reg.SetStatic(n.opt.StaticPeers)
	// 静态种子：无 beacon 也要主动链接（身份在握手时学到）
	for _, a := range n.opt.StaticPeers {
		n.ensureLink("static:"+a, a)
	}

	n.wg.Add(2)
	go func() {
		defer n.wg.Done()
		n.acceptLoop()
	}()
	go func() {
		defer n.wg.Done()
		sweep := time.NewTicker(announce)
		defer sweep.Stop()
		for {
			select {
			case <-n.ctx.Done():
				return
			case <-sweep.C:
				for _, id := range n.reg.Expire() {
					n.logf("[mesh] peer %s 过期摘除（连续 %s 未见 beacon）", id, 3*announce)
				}
				n.pruneDlAuth() // 过期下载 token 连带产物目录（#70），挂在同一清扫节拍上
			}
		}
	}()
	n.logf("[mesh] 节点 %s(%s) 监听 :%d", n.self.Name, n.self.ID, port)
	return nil
}

// Close: 全停（幂等）。
func (n *Node) Close() {
	if n.cancel == nil {
		return
	}
	n.cancel()
	if n.ln != nil {
		_ = n.ln.Close()
	}
	n.connMu.Lock()
	n.closed = true
	for c := range n.conns {
		_ = c.Close()
	}
	n.connMu.Unlock()
	if n.udp != nil {
		_ = n.udp.Close()
	}
	if n.ann != nil {
		n.ann.Close()
	}
	n.mu.Lock()
	for _, t := range n.tunnels {
		t.close()
	}
	n.tunnels = map[string]*tunnel{}
	leftover := make([]dlGrant, 0, len(n.dlAuth)) // 停机兜底（#70）：未下载的产物目录随 token 一起清
	for _, g := range n.dlAuth {
		leftover = append(leftover, g)
	}
	n.dlAuth = map[string]dlGrant{}
	n.mu.Unlock()
	for _, g := range leftover {
		n.removeArtifact(g.path)
	}
	n.linkMu.Lock()
	links := make([]*linkLoop, 0, len(n.links))
	for _, l := range n.links {
		links = append(links, l)
	}
	n.linkMu.Unlock()
	for _, l := range links {
		n.stopLink(l.key)
	}
	n.wg.Wait()
	n.cancel = nil
}

// Self: 本节点身份（id/name/port）。
func (n *Node) Self() Ident { return n.self }

// Peers: 注册表快照。
func (n *Node) Peers() []Peer { return n.reg.List() }

// —— 服务端 ——

func (n *Node) acceptLoop() {
	for {
		conn, err := n.ln.Accept()
		if err != nil {
			select {
			case <-n.ctx.Done():
				return
			default:
				time.Sleep(10 * time.Millisecond)
				continue
			}
		}
		n.connMu.Lock()
		if n.closed {
			n.connMu.Unlock()
			_ = conn.Close()
			continue
		}
		n.wg.Add(1)
		n.conns[conn] = struct{}{}
		n.connMu.Unlock()
		go func() {
			defer func() {
				n.connMu.Lock()
				delete(n.conns, conn)
				n.connMu.Unlock()
				n.wg.Done()
			}()
			n.serveConn(conn)
		}()
	}
}

// serveConn: 单连接生命周期 = 握手 → 帧分发。审计纪律：只记命令名/对端/
// 字节数，帧体（可能含 NVS 值）永不落日志。
func (n *Node) serveConn(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	ch, peer, err := AcceptChannel(conn, n.sec, n.self, &n.salts)
	if err != nil {
		n.logf("[mesh] 拒绝连接 %s: %v", conn.RemoteAddr(), err)
		return
	}
	n.registerIncoming(ch, peer)
	// 任何持钥来话本身就是一次敲门：未知 peer 记 pending（或按
	// auto_approve 直接批准），授权状态随 Knock 落定，下方闸门复查。
	n.pairs.Knock(peer.ID, peer.Name, ch.PeerAddr(), n.opt.AutoApprove, n.autoApproveAccess())
	n.trackPairConn(peer.ID, conn)
	defer n.untrackPairConn(peer.ID, conn)
	n.logf("[mesh] peer %s(%s) 接入 %s", peer.Name, peer.ID, ch.PeerAddr())
	ctx, cancel := context.WithCancel(n.ctx)
	defer cancel()
	var tail tailGuard // 本连接的尾随闸（单连接单流，#71）

	for {
		t, payload, err := ch.Recv()
		if err != nil {
			return
		}
		switch t {
		case ftPing:
			if err := ch.Send(ftPong, payload); err != nil {
				return
			}
		case ftPair:
			if err := n.handlePair(ch, peer, payload); err != nil {
				return
			}
		case ftPolicy:
			if err := n.handleAuthorityPolicy(ch, peer, payload); err != nil {
				return
			}
		case ftClaim:
			if err := n.handleClaim(ch, peer, payload); err != nil {
				return
			}
		case ftReq:
			if !n.pairs.Approved(peer.ID) {
				// 第二道门：持钥但未授权——操作帧一律拒绝并说明出路
				resp := ctl.Response{OK: false, Error: fmt.Sprintf(
					"本节点未授权 %s(%s) —— 在本机执行 serialtap mesh approve %s 后重试", peer.Name, peer.ID, peer.ID)}
				_ = ch.Send(ftResp, mustJSON(respFrame{ID: 1, Resp: &resp, End: true}))
				return
			}
			if err := n.handleReq(ch, payload); err != nil {
				return
			}
		case ftUp, ftDown, ftTail, ftDial:
			if !n.pairs.Approved(peer.ID) {
				n.logf("[mesh] 拒绝未授权 peer %s(%s) 的 %q 帧", peer.Name, peer.ID, string(t))
				if t == ftDial {
					_ = ch.Send(ftDialA, mustJSON(dialAckFrame{OK: false,
						Err: fmt.Sprintf("本节点未授权 %s(%s) —— serialtap mesh approve %s", peer.Name, peer.ID, peer.ID)}))
				}
				return
			}
			// fallthrough 原分发逻辑（保持原 case 体，见下重排）
			switch t {
			case ftUp:
				if err := n.handleUpload(ch, payload); err != nil {
					return
				}
			case ftDown:
				if err := n.handleDownload(ch, ctx, payload); err != nil {
					return
				}
			case ftTail:
				if !tail.begin() {
					// 单连接单尾随（#71）：第二条流会与第一条交错 ftBlock，
					// 客户端无法区分归属——回 EOF 空块拒绝，不起新 goroutine
					n.logf("[mesh] 拒绝同连接的重复尾随请求（%s）", peer.Name)
					_ = ch.Send(ftBlock, mustJSON(blockFrame{EOF: true}))
					break
				}
				n.wg.Add(1)
				go func() {
					defer n.wg.Done()
					defer tail.end()
					_ = n.handleTail(ch, ctx, payload)
				}()
			case ftDial:
				n.handleDial(ch, payload) // 占用连接直到隧道结束
				return
			}
		}
	}
}

// registerIncoming: 来话握手成功 → 刷新注册表（beacon 学过的 Touch；
// 静态种子的按源 IP 回填身份；未知节点按自报端口登记——对端 beacon 我们
// 可能还没收到，先能按名找到它）。
func (n *Node) registerIncoming(ch *Channel, peer Ident) {
	host, _, err := net.SplitHostPort(ch.PeerAddr())
	if err != nil {
		host = ch.PeerAddr()
	}
	n.reg.Touch(peer.ID)
	for _, sp := range n.reg.List() {
		h, port, serr := net.SplitHostPort(sp.Addr)
		if serr != nil || h != host {
			continue
		}
		// 同 IP 多节点（本机多实例/NAT 后双节点，#71）：只回填端口与对端
		// 自报一致（或对端未报端口无法核对时不回填）的条目——按 IP 段盲
		// 回填会把 peers[X] 的地址改写成 Y 的端口。
		if peer.Port <= 0 || fmt.Sprintf("%d", peer.Port) != port {
			continue
		}
		n.reg.LearnedIdent(sp.Addr, peer)
	}
	if peer.Port > 0 {
		addr := net.JoinHostPort(host, fmt.Sprintf("%d", peer.Port))
		if _, ok := n.reg.ByAddr(addr); !ok {
			n.reg.LearnedIdent(addr, peer)
		}
	}
}

// reqFrame/respFrame: 请求/响应信封（v1 一连接一请求，id 恒为 1；留字段供演进）。
type reqFrame struct {
	ID  uint64      `json:"id"`
	Req ctl.Request `json:"req"`
}
type respFrame struct {
	ID   uint64        `json:"id"`
	Resp *ctl.Response `json:"resp,omitempty"`
	End  bool          `json:"end"`
	File *fileRef      `json:"file,omitempty"` // board dump 等产物（token 限定本节点自建产物）
}
type fileRef struct {
	Token string `json:"token"`
	Name  string `json:"name"`
	Size  int64  `json:"size"`
}

// handleReq: 转发进本机 Forward（respond 多次=流式），handler 返回后发 End 帧。
// board dump 的 OutPath 为空 = mesh 远端模式：产物落在 .mesh-share/<随机>/，
// 随 End 帧下发一次性下载 token（下载只认 token 登记过的路径——持钥者不能
// 借此读 daemon 用户的任意文件）。
func (n *Node) handleReq(ch *Channel, payload []byte) error {
	var rf reqFrame
	if err := json.Unmarshal(payload, &rf); err != nil {
		resp := ctl.Response{OK: false, Error: "mesh 请求解析失败"}
		return ch.Send(ftResp, mustJSON(respFrame{ID: 1, Resp: &resp, End: true}))
	}
	n.logf("[mesh] 转发本机执行: cmd=%s peer=%s", rf.Req.Cmd, ch.PeerAddr())

	req := rf.Req
	req.Peer = "" // 链路终点：剥掉 peer 字段再进本机 handler，防对端二次转发/成环
	if req.Cmd == "flash" {
		// mesh 刷机会话目录随命令结束清理（#70）——目录建在 flash 命令到达
		// 之前，成功失败皆清；flash 永不到达则由启动清扫兜底。
		defer n.cleanupFlashUploads(req.Spec)
	}
	var file *fileRef
	cleanup := func() {}
	if req.Cmd == "board" && req.Board != nil && req.Board.Action == "dump" && req.Board.OutPath == "" {
		dir := filepath.Join(n.opt.Root, ".mesh-share", randomHex(8))
		if err := os.MkdirAll(dir, 0o700); err != nil {
			resp := ctl.Response{OK: false, Error: "mesh 产物目录创建失败: " + err.Error()}
			return ch.Send(ftResp, mustJSON(respFrame{ID: rf.ID, Resp: &resp, End: true}))
		}
		p := filepath.Join(dir, "dump.bin")
		req.Board.OutPath = p
		cleanup = func() {
			fi, serr := os.Stat(p)
			if serr != nil {
				_ = os.RemoveAll(dir)
				return
			}
			token := randomHex(16)
			n.mu.Lock()
			n.dlAuth[token] = dlGrant{path: p, at: time.Now()}
			n.mu.Unlock()
			file = &fileRef{Token: token, Name: filepath.Base(p), Size: fi.Size()}
		}
	}
	if n.accessFor(ch.PeerID()) == "ro" && !accessReadable(req) {
		// 只读接入：远端写命令在此咽喉统一拒绝（业务 handler 根本不被触达）
		resp := ctl.Response{OK: false, Error: "节点以只读模式接入（mesh_access=ro），写命令被拒: " + req.Cmd}
		_ = ch.Send(ftResp, mustJSON(respFrame{ID: rf.ID, Resp: &resp}))
		_ = ch.Send(ftResp, mustJSON(respFrame{ID: rf.ID, End: true}))
		return nil
	}
	n.opt.Forward(req, func(r ctl.Response) {
		if req.Cmd == "status" {
			r.Access = n.accessFor(ch.PeerID()) // 接入模式随 status 传播（对端 PeerStatus/面板徽标）
		}
		_ = ch.Send(ftResp, mustJSON(respFrame{ID: rf.ID, Resp: &r}))
	})
	cleanup()
	return ch.Send(ftResp, mustJSON(respFrame{ID: rf.ID, End: true, File: file}))
}

// readOnly: 本节点是否以只读模式接入。
// AccessLabel: 本节点对外的默认接入级别（per-peer 细分见 accessFor）。
func (n *Node) AccessLabel() string {
	if n.readOnly() {
		return "ro"
	}
	return "rw"
}

func (n *Node) readOnly() bool { return strings.EqualFold(n.opt.AccessMode, "ro") }

// accessFor: 某个 peer 的实际接入级别。节点级 mesh_access=ro 是硬上限；
// 配对条目可把单个 peer 再收紧到 ro（授权时选择只读）。
func (n *Node) accessFor(peerID string) string {
	if n.readOnly() {
		return "ro"
	}
	if e, ok := n.pairs.Entry(peerID); ok && strings.EqualFold(e.Access, "ro") {
		return "ro"
	}
	return "rw"
}

// accessLabel: 对外可见的接入模式标签。
func (n *Node) accessLabel() string {
	if n.readOnly() {
		return "ro"
	}
	return "rw"
}

// accessReadable: ro 模式下仍放行的读命令（日志尾随走独立帧不在此列）。
// fleet 只有 get 是读；set/clear 与其它写命令一样在 ro 节点被拒。
func accessReadable(req ctl.Request) bool {
	switch req.Cmd {
	case "status", "facts":
		return true
	case "fleet":
		return req.Action == "" || req.Action == "get"
	}
	return false
}

// —— 客户端 ——

// Call: 向 peer 转发一条 ctl 请求，流式回收响应直到 End 帧（或 onResp
// 返回 true 提前结束）。返回 End 帧携带的产物引用（通常为 nil）。
// 无整体截止（刷机等长流式命令可能耗时数分钟）。
func (n *Node) Call(peerName string, req ctl.Request, onResp func(ctl.Response) bool) (*fileRef, error) {
	return n.call(peerName, req, onResp, 0)
}

// call: Call 的实现。deadline > 0 时在握手完成后给整条连接设截止——楔死
// 对端（握手后不应答）不再永久挂住调用 goroutine 与连接（#71）。
func (n *Node) call(peerName string, req ctl.Request, onResp func(ctl.Response) bool, deadline time.Duration) (*fileRef, error) {
	peer, err := n.reg.Match(peerName)
	if err != nil {
		return nil, err
	}
	// 快速失败：链接循环已知对端未授权本节点时不白拨（状态最多 2 个重试周期旧）
	if authed, known := n.peerAuthedFresh(peer.ID); known && !authed {
		return nil, fmt.Errorf("%s", gateMessage(peer.ID, peer.NameOrAddr(), n.self.ID))
	}
	conn, err := net.DialTimeout("tcp", peer.Addr, 3*time.Second)
	if err != nil {
		return nil, fmt.Errorf("连不上 peer %s(%s): %w", peer.NameOrAddr(), peer.Addr, err)
	}
	defer func() { _ = conn.Close() }()
	ch, ident, err := DialChannel(conn, n.sec, n.self)
	if err != nil {
		return nil, fmt.Errorf("与 peer %s 握手失败（密钥不一致？）: %w", peerName, err)
	}
	if deadline > 0 {
		_ = conn.SetDeadline(time.Now().Add(deadline))
	}
	n.reg.Touch(ident.ID)
	if peer.Static || peer.ID == "" {
		n.reg.LearnedIdent(peer.Addr, ident)
	}

	n.mu.Lock()
	n.callSeq++
	id := n.callSeq
	n.mu.Unlock()
	if err := ch.Send(ftReq, mustJSON(reqFrame{ID: id, Req: req})); err != nil {
		return nil, err
	}
	n.logf("[mesh] → peer %s: cmd=%s", ident.Name, req.Cmd)
	// End 帧的裁决：此前无条件 return nil——拒绝帧（OK:false+End，如未授权
	// 闸门、ro 闸门、对端业务错误）被当"成功"吞掉，调用方只见零响应与
	// nil 错误（真机表现：快速失败路径未命中时偶发"远端操作静默无效果"）
	var sawOK bool
	var lastResp *ctl.Response
	for {
		t, payload, rerr := ch.Recv()
		if rerr != nil {
			return nil, fmt.Errorf("peer %s 响应中断: %w", ident.Name, rerr)
		}
		if t != ftResp {
			continue
		}
		var rf respFrame
		if jerr := json.Unmarshal(payload, &rf); jerr != nil || rf.ID != id {
			continue
		}
		if rf.Resp != nil {
			lastResp = rf.Resp
			if rf.Resp.OK {
				sawOK = true
			}
		}
		if rf.Resp != nil && onResp != nil && onResp(*rf.Resp) {
			return rf.File, nil
		}
		if rf.End {
			if !sawOK {
				if lastResp != nil {
					return nil, fmt.Errorf("peer %s 拒绝: %s", ident.Name, lastResp.Error)
				}
				return nil, fmt.Errorf("peer %s 无响应即结束", ident.Name)
			}
			return rf.File, nil
		}

	}
}

// Forward: ctl handler 的 peer 分支入口——CLI/web 带 peer 字段的请求都走这。
// flash 在这拦截做镜像上传；board dump 拦截做产物取回；其余原样转发。
func (n *Node) Forward(peerName string, req ctl.Request, respond func(ctl.Response)) error {
	switch req.Cmd {
	case "flash":
		return n.remoteFlash(peerName, req, respond)
	case "board":
		if req.Board != nil && req.Board.Action == "dump" && req.Board.OutPath != "" {
			return n.remoteBoardDump(peerName, req, respond)
		}
	}
	_, err := n.Call(peerName, req, func(r ctl.Response) bool {
		respond(r)
		return false
	})
	return err
}

// AggregateStatus: 并行查询全部 peer 的设备状态（本机设备由调用方另行取）。
// 每 peer 独立限时，失败/超时记入 Err/State，不拖垮整体。
func (n *Node) AggregateStatus(timeout time.Duration) []ctl.PeerStatus {
	peers := n.reg.List()
	out := make([]ctl.PeerStatus, len(peers))
	var wg sync.WaitGroup
	for i, p := range peers {
		wg.Add(1)
		go func(i int, p Peer) {
			defer wg.Done()
			ps := ctl.PeerStatus{ID: p.ID, Name: p.NameOrAddr(), Addr: p.Addr, Static: p.Static}
			if p.ID != "" {
				if n.pairs.Approved(p.ID) {
					ps.Auth = "approved"
				}
				if authed, known := n.peerAuthedFresh(p.ID); known {
					ps.PeerAuthed = authed
					ps.PeerAuthedKnown = true
				}
			}
			type res struct {
				devs []ctl.DevState
				err  error
			}
			resCh := make(chan res, 1)
			go func() {
				devs := []ctl.DevState{}
				// deadline=timeout：楔死对端由连接截止兜底回收（#71），内层
				// goroutine 不会永久泄漏；其迟到写只落在 ps 上、被超时分支丢弃
				_, cerr := n.call(p.NameOrAddr(), ctl.Request{Cmd: "status"}, func(r ctl.Response) bool {
					if r.OK {
						devs = r.Devices
						ps.Access = r.Access // 对端接入模式（ro/rw）随 status 响应传播
					} else if r.Error != "" {
						ps.Err = r.Error
					}
					return false
				}, timeout)
				resCh <- res{devs: devs, err: cerr}
			}()
			start := time.Now()
			select {
			case r := <-resCh:
				ps.LatencyMs = time.Since(start).Milliseconds()
				if r.err != nil {
					ps.State, ps.Err = "offline", r.err.Error()
				} else {
					ps.State, ps.Devices = "online", r.devs
				}
				out[i] = ps
			case <-time.After(timeout):
				// 超时分支只写本地副本（#71）：共享 ps 可能仍被内层 goroutine
				// 迟到写，从 p 重建结果，避免数据竞态
				tp := ctl.PeerStatus{ID: p.ID, Name: p.NameOrAddr(), Addr: p.Addr, Static: p.Static,
					State: "offline", Err: fmt.Sprintf("查询超时（>%s）", timeout)}
				if p.ID != "" {
					if n.pairs.Approved(p.ID) {
						tp.Auth = "approved"
					}
					if authed, known := n.peerAuthedFresh(p.ID); known {
						tp.PeerAuthed = authed
						tp.PeerAuthedKnown = true
					}
				}
				out[i] = tp
			}
		}(i, p)
	}
	wg.Wait()
	// 按名稳定排序
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].Name < out[j-1].Name; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// NameOrAddr: 展示名（未学到身份的静态占位用地址）。
func (p Peer) NameOrAddr() string {
	if p.Name != "" {
		return p.Name
	}
	return p.Addr
}

// —— 小工具 ——

// dlGrant: 一次性下载授权（#70）——token 只在内存，随产物目录创建时登记，
// 下载即消耗；超 TTL 未下载由周期清扫/访问懒清连带目录删除。
type dlGrant struct {
	path string
	at   time.Time
}

const (
	dlAuthTTL   = 10 * time.Minute // 下载 token 有效期（#70：此前永不过期）
	sweepMaxAge = 24 * time.Hour   // 启动清扫的产物陈旧阈值（mtime）
)

// pruneDlAuth: 摘除过期 token 并连带删产物目录。挂在注册表清扫 ticker 上
// 周期执行；下载路径访问时另有懒清。
func (n *Node) pruneDlAuth() {
	n.mu.Lock()
	var stale []dlGrant
	for tok, g := range n.dlAuth {
		if time.Since(g.at) > dlAuthTTL {
			stale = append(stale, g)
			delete(n.dlAuth, tok)
		}
	}
	n.mu.Unlock()
	for _, g := range stale {
		n.removeArtifact(g.path)
	}
}

// removeArtifact: 删除产物文件所在目录——仅限 root/.mesh-share/ 之下（防
// 恶意登记路径变删除 oracle）。
func (n *Node) removeArtifact(path string) {
	dir := filepath.Dir(path)
	share := filepath.Join(n.opt.Root, ".mesh-share")
	if strings.HasPrefix(dir, share+string(filepath.Separator)) {
		_ = os.RemoveAll(dir)
	}
}

// startupSweep: 启动清扫（#70）——上次运行遗留的 .mesh-share/* 与
// .flash-upload/* 超 sweepMaxAge（mtime）整目录删除；新近的留给可能还在
// 进行的会话（token 不跨进程存活，真正可用期只到进程结束）。
func (n *Node) startupSweep() {
	for _, sub := range []string{".mesh-share", ".flash-upload"} {
		base := filepath.Join(n.opt.Root, sub)
		entries, err := os.ReadDir(base)
		if err != nil {
			continue
		}
		for _, e := range entries {
			fi, err := e.Info()
			if err != nil || time.Since(fi.ModTime()) < sweepMaxAge {
				continue
			}
			_ = os.RemoveAll(filepath.Join(base, e.Name()))
			n.logf("[mesh] 启动清扫陈旧产物 %s", filepath.Join(base, e.Name()))
		}
	}
}

func loadOrCreateID(root string) (string, error) {
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", err
	}
	p := filepath.Join(root, ".mesh-node-id")
	if b, err := os.ReadFile(p); err == nil {
		if id := strings.TrimSpace(string(b)); len(id) == 8 {
			return id, nil
		}
	}
	id := randomHex(4)
	if err := os.WriteFile(p, []byte(id+"\n"), 0o600); err != nil {
		return "", err
	}
	return id, nil
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return strings.Repeat("0", n*2)
	}
	return hex.EncodeToString(b)
}
