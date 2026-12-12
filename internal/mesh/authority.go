package mesh

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"time"

	"github.com/mickeyzzc/serialtap/internal/authority"
)

// authority 策略的节点侧：持久化已应用 epoch、验签、落到本机配对表、
// 以及 authority 节点的签名与分发。身份/签名格式见 internal/authority。

const (
	authorityStateFileName = ".mesh-authority.json"
	authorityHistoryMax    = 50
	authorityPushTimeout   = 5 * time.Second
)

// AuthorityAudit: 最近一次策略中涉及本节点的动作与结果（持久化，供面板展示）。
type AuthorityAudit struct {
	Epoch    uint64             `json:"epoch"`
	At       time.Time          `json:"at"`
	IssuedBy string             `json:"issued_by,omitempty"`
	Actions  []authority.Action `json:"actions,omitempty"`
	Results  []string           `json:"results,omitempty"`
}

// AuthorityState: <root>/.mesh-authority.json 的持久化形状。
// Fingerprint 与当前 pin 不一致时整份作废（轮换 authority 后旧 epoch 不能挡新密钥）。
type AuthorityState struct {
	Fingerprint string                  `json:"fingerprint,omitempty"`
	Epoch       uint64                  `json:"epoch,omitempty"`
	AppliedAt   time.Time               `json:"applied_at,omitempty"`
	LastActions int                     `json:"last_actions,omitempty"` // 最近一份策略的动作数（展示用）
	Policy      *authority.SignedPolicy `json:"policy,omitempty"`       // authority 节点保存的当前策略（重启后重新广播）
	History     []AuthorityAudit        `json:"history,omitempty"`
}

// LoadAuthorityState: 读取策略状态（不存在 = 空状态）。
func LoadAuthorityState(root string) (AuthorityState, error) {
	var st AuthorityState
	if root == "" {
		return st, nil
	}
	data, err := os.ReadFile(filepath.Join(root, authorityStateFileName))
	if os.IsNotExist(err) {
		return st, nil
	}
	if err != nil {
		return st, err
	}
	if err := json.Unmarshal(data, &st); err != nil {
		return st, fmt.Errorf("mesh authority 状态损坏: %w", err)
	}
	if len(st.History) > authorityHistoryMax {
		st.History = st.History[len(st.History)-authorityHistoryMax:]
	}
	return st, nil
}

// SaveAuthorityState: 原子写入（0600）。
func SaveAuthorityState(root string, st AuthorityState) error {
	if root == "" {
		return errors.New("mesh authority 状态：日志根目录为空")
	}
	if len(st.History) > authorityHistoryMax {
		st.History = st.History[len(st.History)-authorityHistoryMax:]
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	path := filepath.Join(root, authorityStateFileName)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// authorityFingerprint: 当前 pin 的公钥指纹（未配置 = 空）。
func (n *Node) authorityFingerprint() string {
	if n.authorityPub == nil {
		return ""
	}
	return authority.Fingerprint(n.authorityPub)
}

// isAuthority: 本节点是否持有与 pin 匹配的私钥（"最高权限节点"的判定）。
func (n *Node) isAuthority() bool {
	if n.authorityKey == nil || n.authorityPub == nil {
		return false
	}
	pub, ok := n.authorityKey.Public().(ed25519.PublicKey)
	return ok && bytes.Equal(pub, n.authorityPub)
}

// AuthorityInfo: authority 运行状态快照。
func (n *Node) AuthorityInfo() authority.Status {
	n.authorityMu.Lock()
	defer n.authorityMu.Unlock()
	st := authority.Status{
		Configured:  n.authorityPub != nil,
		Fingerprint: n.authorityFingerprint(),
		IsAuthority: n.isAuthority(),
		Epoch:       n.authority.Epoch,
		LastActions: n.authority.LastActions,
	}
	if !n.authority.AppliedAt.IsZero() {
		st.AppliedAt = n.authority.AppliedAt.UnixMilli()
	}
	return st
}

// ApplyAuthorityPolicy: 验签 → epoch 单调检查 → 只执行涉及本节点的动作。
// 任何节点都可以中继策略文档：合法性来自签名，不来自发送者是否已被配对。
func (n *Node) ApplyAuthorityPolicy(sp authority.SignedPolicy) error {
	if n.authorityPub == nil {
		return errors.New("本节点未配置 mesh_authority_pubkey，拒绝 authority 策略")
	}
	if err := authority.Verify(n.authorityPub, sp); err != nil {
		return err
	}
	n.authorityMu.Lock()
	if sp.Policy.Epoch <= n.authority.Epoch {
		cur := n.authority.Epoch
		n.authorityMu.Unlock()
		return fmt.Errorf("authority 策略 epoch %d 不新于已应用 %d", sp.Policy.Epoch, cur)
	}
	n.authority.Fingerprint = n.authorityFingerprint()
	n.authority.Epoch = sp.Policy.Epoch
	n.authority.AppliedAt = time.Now()
	n.authority.LastActions = len(sp.Policy.Actions)
	if n.isAuthority() {
		cp := sp
		n.authority.Policy = &cp
	}
	audit := AuthorityAudit{Epoch: sp.Policy.Epoch, At: time.Now(), IssuedBy: sp.Policy.IssuedBy}
	for _, a := range sp.Policy.Actions {
		if a.Approver != n.self.ID {
			continue
		}
		audit.Actions = append(audit.Actions, a)
		var err error
		switch a.Op {
		case "approve":
			_, err = n.ApprovePeerID(a.Peer, a.Access)
		case "revoke":
			_, err = n.RevokePeerID(a.Peer)
		}
		if err != nil {
			audit.Results = append(audit.Results, a.Op+" "+a.Peer+": "+err.Error())
		} else {
			audit.Results = append(audit.Results, a.Op+" "+a.Peer+": ok")
		}
	}
	if len(audit.Actions) > 0 {
		n.authority.History = append(n.authority.History, audit)
		if len(n.authority.History) > authorityHistoryMax {
			n.authority.History = n.authority.History[len(n.authority.History)-authorityHistoryMax:]
		}
	}
	err := SaveAuthorityState(n.opt.Root, n.authority)
	n.authorityMu.Unlock()
	if err != nil {
		n.logf("[mesh] authority 策略已应用但状态落盘失败: %v", err)
	} else {
		n.logf("[mesh] authority 策略 epoch=%d 已应用（%d 个动作，%d 个涉及本节点）",
			sp.Policy.Epoch, len(sp.Policy.Actions), len(audit.Actions))
	}
	return nil
}

// SignAuthorityPolicy: authority 节点签一份新策略（epoch = 已应用 + 1），
// 先应用到本机再返回；调用方负责广播。
func (n *Node) SignAuthorityPolicy(actions []authority.Action) (authority.SignedPolicy, error) {
	n.policyMu.Lock()
	defer n.policyMu.Unlock()
	if !n.isAuthority() {
		return authority.SignedPolicy{}, errors.New("本节点不是最高权限节点（authority 私钥未配置或与 pin 不匹配）")
	}
	n.authorityMu.Lock()
	epoch := n.authority.Epoch + 1
	n.authorityMu.Unlock()
	sp, err := authority.Sign(n.authorityKey, authority.Payload{
		Epoch:    epoch,
		IssuedBy: n.self.Name,
		Actions:  actions,
	})
	if err != nil {
		return authority.SignedPolicy{}, err
	}
	if err := n.ApplyAuthorityPolicy(sp); err != nil {
		return authority.SignedPolicy{}, err
	}
	return sp, nil
}

// CurrentAuthorityPolicy: authority 节点当前应广播的策略（非 authority = nil）。
func (n *Node) CurrentAuthorityPolicy() *authority.SignedPolicy {
	n.authorityMu.Lock()
	defer n.authorityMu.Unlock()
	if n.authority.Policy == nil {
		return nil
	}
	cp := *n.authority.Policy
	return &cp
}

// policyAckFrame: 策略帧的应答（被推送节点→推送方）。
type policyAckFrame struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
	Epoch uint64 `json:"epoch,omitempty"`
}

// handleAuthorityPolicy: 服务端收到策略帧（在配对闸门之前处理，见 serveConn）。
func (n *Node) handleAuthorityPolicy(ch *Channel, peer Ident, payload []byte) error {
	var sp authority.SignedPolicy
	var ack policyAckFrame
	if err := json.Unmarshal(payload, &sp); err != nil {
		ack.Error = "authority 策略解析失败"
	} else if err := n.ApplyAuthorityPolicy(sp); err != nil {
		ack.Error = err.Error()
		n.logf("[mesh] 拒绝 %s(%s) 的 authority 策略: %v", peer.Name, peer.ID, err)
	} else {
		ack.OK, ack.Epoch = true, sp.Policy.Epoch
	}
	return ch.Send(ftPolicyA, mustJSON(ack))
}

// pushPolicyOnce: 向一个地址推送策略并等应答（不要求对端已配对）。
func (n *Node) pushPolicyOnce(addr string, sp authority.SignedPolicy) error {
	conn, err := net.DialTimeout("tcp", addr, 3*time.Second)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	ch, _, err := DialChannel(conn, n.sec, n.self)
	if err != nil {
		return err
	}
	if err := ch.Send(ftPolicy, mustJSON(sp)); err != nil {
		return err
	}
	_ = conn.SetReadDeadline(time.Now().Add(authorityPushTimeout))
	t, payload, err := ch.Recv()
	if err != nil {
		return fmt.Errorf("等待策略应答超时/失败: %w", err)
	}
	if t != ftPolicyA {
		return fmt.Errorf("策略应答帧类型意外: %q", t)
	}
	var ack policyAckFrame
	if err := json.Unmarshal(payload, &ack); err != nil {
		return err
	}
	if !ack.OK {
		return fmt.Errorf("%s", orDefault(ack.Error, "对端拒绝策略"))
	}
	return nil
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// PushAuthorityPolicy: 把策略并发推给注册表里的全部 peer（尽力而为，
// 离线/拒绝的节点会在链接循环下一次敲门时补收）。返回 "peer: err" 列表。
func (n *Node) PushAuthorityPolicy(sp authority.SignedPolicy) []string {
	type target struct{ name, addr string }
	seen := map[string]bool{}
	var targets []target
	for _, p := range n.reg.List() {
		if p.Addr == "" || seen[p.Addr] {
			continue
		}
		seen[p.Addr] = true
		targets = append(targets, target{name: p.NameOrAddr(), addr: p.Addr})
	}
	if len(targets) == 0 {
		return nil
	}
	type result struct {
		name string
		err  error
	}
	ch := make(chan result, len(targets))
	for _, t := range targets {
		go func(t target) {
			ch <- result{name: t.name, err: n.pushPolicyOnce(t.addr, sp)}
		}(t)
	}
	var failures []string
	for range targets {
		r := <-ch
		if r.err != nil {
			failures = append(failures, r.name+": "+r.err.Error())
		} else {
			n.logf("[mesh] authority 策略已推送到 %s", r.name)
		}
	}
	return failures
}
