package mesh

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net"
	"strings"
	"time"
)

// 一次性配对码：一台节点生成短码，另一台输入即完成双向批准。
// 码是 bearer secret（8 位、5 分钟、单次、限次），不替代 mesh_key：
// 信道仍由预共享密钥加密，码只证明"操作者同时掌握两台机器的现场信息"。

const (
	pairCodeTTL      = 5 * time.Minute
	pairCodeLen      = 8
	pairCodeAttempts = 5
	pairCodeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789" // 去掉 I/O/0/1 易混字符
)

// pairCode: 本机当前有效的配对码（只存哈希，不存明文）。
type pairCode struct {
	hash     [32]byte
	expires  time.Time
	attempts int
}

// GeneratePairCode: 生成并登记一个新配对码（旧的立即作废）。返回明文与过期时间。
func (n *Node) GeneratePairCode() (string, time.Time, error) {
	b := make([]byte, pairCodeLen)
	max := big.NewInt(int64(len(pairCodeAlphabet)))
	for i := range b {
		v, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", time.Time{}, err
		}
		b[i] = pairCodeAlphabet[v.Int64()]
	}
	code := string(b)
	exp := time.Now().Add(pairCodeTTL)
	n.claimMu.Lock()
	n.claim = pairCode{hash: sha256.Sum256([]byte(code)), expires: exp}
	n.claimMu.Unlock()
	return code, exp, nil
}

// consumePairCode: 校验并消耗配对码（成功后立即失效）。
func (n *Node) consumePairCode(code string) error {
	code = strings.ToUpper(strings.TrimSpace(code))
	n.claimMu.Lock()
	defer n.claimMu.Unlock()
	if n.claim.expires.IsZero() || time.Now().After(n.claim.expires) {
		return errors.New("配对码不存在或已过期（在另一台机器重新生成）")
	}
	if n.claim.attempts >= pairCodeAttempts {
		return errors.New("配对码尝试次数过多，已作废（重新生成）")
	}
	n.claim.attempts++
	sum := sha256.Sum256([]byte(code))
	if subtle.ConstantTimeCompare(sum[:], n.claim.hash[:]) != 1 {
		return errors.New("配对码不正确")
	}
	n.claim = pairCode{} // 单次使用
	return nil
}

type claimFrame struct {
	Code string `json:"code"`
}
type claimAckFrame struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
	ID    string `json:"id,omitempty"`
	Name  string `json:"name,omitempty"`
}

// handleClaim: 服务端收到配对码认领（在配对闸门之前处理）。
// 码正确 = 对方现场可证 → 直接批准对方；对方收到 ack 后再批准本机。
func (n *Node) handleClaim(ch *Channel, peer Ident, payload []byte) error {
	var cf claimFrame
	var ack claimAckFrame
	if err := json.Unmarshal(payload, &cf); err != nil || cf.Code == "" {
		ack.Error = "配对码帧非法"
	} else if err := n.consumePairCode(cf.Code); err != nil {
		ack.Error = err.Error()
		n.logf("[mesh] 配对码认领失败 %s(%s): %v", peer.Name, peer.ID, err)
	} else if _, err := n.ApprovePeerID(peer.ID, "rw"); err != nil {
		ack.Error = err.Error()
	} else {
		ack.OK, ack.ID, ack.Name = true, n.self.ID, n.self.Name
		n.logf("[mesh] 配对码认领成功：已批准 %s(%s)", peer.Name, peer.ID)
	}
	return ch.Send(ftClaimA, mustJSON(ack))
}

// claimOn: 向一个地址发起认领并等应答。
func (n *Node) claimOn(addr, code string) (id, name string, err error) {
	conn, err := net.DialTimeout("tcp", addr, 3*time.Second)
	if err != nil {
		return "", "", err
	}
	defer func() { _ = conn.Close() }()
	ch, _, err := DialChannel(conn, n.sec, n.self)
	if err != nil {
		return "", "", err
	}
	if err := ch.Send(ftClaim, mustJSON(claimFrame{Code: code})); err != nil {
		return "", "", err
	}
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	t, payload, err := ch.Recv()
	if err != nil {
		return "", "", fmt.Errorf("等待认领应答失败: %w", err)
	}
	if t != ftClaimA {
		return "", "", fmt.Errorf("认领应答帧类型意外: %q", t)
	}
	var ack claimAckFrame
	if err := json.Unmarshal(payload, &ack); err != nil {
		return "", "", err
	}
	if !ack.OK {
		return "", "", errors.New(orDefault(ack.Error, "对端拒绝配对码"))
	}
	return ack.ID, ack.Name, nil
}

// ClaimPairCode: 向全部已知 peer 广播认领；第一个接受者即配对对象。
// 成功后本机也批准对方（双向一次完成）。
func (n *Node) ClaimPairCode(code string) (string, error) {
	code = strings.ToUpper(strings.TrimSpace(code))
	if len(code) != pairCodeLen {
		return "", fmt.Errorf("配对码应为 %d 位", pairCodeLen)
	}
	peers := n.reg.List()
	if len(peers) == 0 {
		return "", errors.New("没有已知 mesh 节点（确认 beacon 或静态种子）")
	}
	type res struct {
		addr, id, name string
		err            error
	}
	ch := make(chan res, len(peers))
	for _, p := range peers {
		go func(p Peer) {
			id, name, err := n.claimOn(p.Addr, code)
			ch <- res{addr: p.Addr, id: id, name: name, err: err}
		}(p)
	}
	var errs []string
	for range peers {
		r := <-ch
		if r.err != nil {
			errs = append(errs, r.addr+": "+r.err.Error())
			continue
		}
		if _, err := n.ApprovePeerID(r.id, "rw"); err != nil {
			return "", err
		}
		return r.name + "(" + r.id + ")", nil
	}
	return "", fmt.Errorf("没有节点接受配对码: %s", strings.Join(errs, " | "))
}
