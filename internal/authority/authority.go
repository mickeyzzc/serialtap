// Package authority: mesh 最高权限节点的身份与签名策略。
//
// 全网只认一个 Ed25519 公钥（每个节点配置里是单值 pin，因此单节点内不可能
// 同时信任两个 authority）；私钥只保存在 authority 节点本机。authority 签名的
// 策略文档可以修改任意节点之间的配对授权，节点只按签名和单调 epoch 验收，
// 不依赖 authority 节点自己是否已被配对（否则它无法修复"尚未配对"的节点）。
package authority

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// PolicyVersion: 策略文档版本。未知版本一律拒绝（不猜字段语义）。
const PolicyVersion = 1

// maxActions: 单份策略的动作上限（防超大文档与误操作）。
const maxActions = 256

// Action: 一条授权变更。Approver 的授权表被修改，Peer 是被批准/撤销对象。
type Action struct {
	Op       string `json:"op"`               // approve | revoke
	Approver string `json:"approver"`         // 节点 ID：谁的授权表被修改
	Peer     string `json:"peer"`             // 节点 ID：被批准/撤销的对象
	Access   string `json:"access,omitempty"` // approve 时的接入级别：ro | rw（空 = 节点默认）
}

// Payload: 被签名的策略正文。字段顺序固定，json.Marshal 的输出即规范字节。
type Payload struct {
	V        int      `json:"v"`
	Epoch    uint64   `json:"epoch"`               // 单调递增：节点持久化已见最大值，旧文档直接丢弃
	IssuedAt int64    `json:"issued_at"`           // UnixMilli，仅审计
	IssuedBy string   `json:"issued_by,omitempty"` // authority 节点展示名，仅审计
	Actions  []Action `json:"actions"`
}

// SignedPolicy: 策略正文 + Ed25519 签名（base64）。
type SignedPolicy struct {
	Policy Payload `json:"policy"`
	Sig    string  `json:"sig"`
}

// Status: authority 运行状态（ctl/Web 展示用）。
type Status struct {
	Configured  bool   `json:"configured"`             // 本节点是否 pin 了 authority 公钥
	Fingerprint string `json:"fingerprint,omitempty"`  // 公钥指纹（sha256 前 16 hex）
	IsAuthority bool   `json:"is_authority"`           // 本节点持有匹配私钥
	Epoch       uint64 `json:"epoch"`                  // 已应用的最大 epoch
	AppliedAt   int64  `json:"applied_at,omitempty"`   // 最近应用时间（UnixMilli）
	LastActions int    `json:"last_actions,omitempty"` // 最近一份策略的动作数
}

// Canonical: 策略正文的规范字节（签名/验签共用同一序列化）。
func Canonical(p Payload) ([]byte, error) {
	if p.V == 0 {
		p.V = PolicyVersion
	}
	return json.Marshal(p)
}

// Sign: 校验并签名一份策略。Epoch 必须 > 0；IssuedAt 为空时补当前时间。
func Sign(priv ed25519.PrivateKey, p Payload) (SignedPolicy, error) {
	if len(priv) != ed25519.PrivateKeySize {
		return SignedPolicy{}, errors.New("authority 私钥无效")
	}
	p.V = PolicyVersion
	if p.Epoch == 0 {
		return SignedPolicy{}, errors.New("authority 策略 epoch 必须 > 0")
	}
	if p.IssuedAt == 0 {
		p.IssuedAt = time.Now().UnixMilli()
	}
	if err := Validate(p); err != nil {
		return SignedPolicy{}, err
	}
	b, err := Canonical(p)
	if err != nil {
		return SignedPolicy{}, err
	}
	sig := ed25519.Sign(priv, b)
	return SignedPolicy{Policy: p, Sig: base64.StdEncoding.EncodeToString(sig)}, nil
}

// Verify: 用 pin 住的公钥验签并校验策略语义。
func Verify(pub ed25519.PublicKey, sp SignedPolicy) error {
	if len(pub) != ed25519.PublicKeySize {
		return errors.New("authority 公钥无效")
	}
	if sp.Policy.V != PolicyVersion {
		return fmt.Errorf("authority 策略版本不支持: %d（本节点支持 %d）", sp.Policy.V, PolicyVersion)
	}
	if err := Validate(sp.Policy); err != nil {
		return err
	}
	b, err := Canonical(sp.Policy)
	if err != nil {
		return err
	}
	sig, err := base64.StdEncoding.DecodeString(sp.Sig)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return errors.New("authority 策略签名格式无效")
	}
	if !ed25519.Verify(pub, b, sig) {
		return errors.New("authority 策略签名无效（不是本节点 pin 的最高权限节点）")
	}
	return nil
}

// Validate: 策略语义校验（不涉及密钥）。
func Validate(p Payload) error {
	if p.V != PolicyVersion {
		return fmt.Errorf("authority 策略版本不支持: %d", p.V)
	}
	if p.Epoch == 0 {
		return errors.New("authority 策略 epoch 必须 > 0")
	}
	if len(p.Actions) == 0 {
		return errors.New("authority 策略没有动作")
	}
	if len(p.Actions) > maxActions {
		return fmt.Errorf("authority 策略动作过多（%d > %d）", len(p.Actions), maxActions)
	}
	for i, a := range p.Actions {
		switch a.Op {
		case "approve", "revoke":
		default:
			return fmt.Errorf("动作 %d: 未知 op %q（approve | revoke）", i, a.Op)
		}
		if a.Approver == "" || a.Peer == "" {
			return fmt.Errorf("动作 %d: approver/peer 不能为空", i)
		}
		if a.Approver == a.Peer {
			return fmt.Errorf("动作 %d: approver 与 peer 相同（%s）", i, a.Approver)
		}
		if a.Access != "" && a.Access != "ro" && a.Access != "rw" {
			return fmt.Errorf("动作 %d: access 只能是 ro/rw（得到 %q）", i, a.Access)
		}
		if a.Op == "revoke" && a.Access != "" {
			return fmt.Errorf("动作 %d: revoke 不接受 access", i)
		}
	}
	return nil
}

// ParsePublicKey: 解析 base64 公钥（配置里的 mesh_authority_pubkey）。
func ParsePublicKey(s string) (ed25519.PublicKey, error) {
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(b) != ed25519.PublicKeySize {
		return nil, errors.New("mesh_authority_pubkey 必须是 base64 的 Ed25519 公钥")
	}
	return ed25519.PublicKey(b), nil
}

// Fingerprint: 公钥指纹（sha256 前 8 字节 hex，16 字符）。
func Fingerprint(pub ed25519.PublicKey) string {
	sum := sha256.Sum256(pub)
	return hex.EncodeToString(sum[:8])
}

// keyFile: 私钥文件形状（JSON，0600）。Public 冗余保存用于加载时交叉校验。
type keyFile struct {
	Version int    `json:"version"`
	Public  string `json:"public"`
	Private string `json:"private"`
}

// GenerateKey: 生成密钥对并原子写入 path（父目录 0700、文件 0600）。
func GenerateKey(path string) (ed25519.PublicKey, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	kf := keyFile{
		Version: 1,
		Public:  base64.StdEncoding.EncodeToString(pub),
		Private: base64.StdEncoding.EncodeToString(priv),
	}
	data, err := json.MarshalIndent(kf, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return nil, err
	}
	if err := os.Rename(tmp, path); err != nil {
		return nil, err
	}
	return pub, nil
}

// LoadKey: 读取并校验私钥文件（公钥必须与文件内记录一致）。
func LoadKey(path string) (ed25519.PrivateKey, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var kf keyFile
	if err := json.Unmarshal(data, &kf); err != nil {
		return nil, fmt.Errorf("authority 私钥文件损坏（%s）: %w", path, err)
	}
	pub, err := ParsePublicKey(kf.Public)
	if err != nil {
		return nil, err
	}
	privBytes, err := base64.StdEncoding.DecodeString(kf.Private)
	if err != nil || len(privBytes) != ed25519.PrivateKeySize {
		return nil, errors.New("authority 私钥文件里的 private 无效")
	}
	priv := ed25519.PrivateKey(privBytes)
	if !pub.Equal(priv.Public()) {
		return nil, errors.New("authority 私钥文件自相矛盾（public 与 private 不匹配）")
	}
	return priv, nil
}
