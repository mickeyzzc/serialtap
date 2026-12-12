package mesh

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mickeyzzc/serialtap/internal/authority"
	"github.com/mickeyzzc/serialtap/internal/ctl"
	"github.com/mickeyzzc/serialtap/internal/testutil"
)

// authNode: 起一个带 authority pin/私钥的节点（NoUDP，可带静态种子）。
func authNode(t *testing.T, name, root, pubB64, keyFile string, static []string) *Node {
	t.Helper()
	n, err := NewNode(Options{
		Name: name, Key: "k", Root: root, NoUDP: true,
		AuthorityPubKey: pubB64, AuthorityKeyFile: keyFile,
		StaticPeers:     static,
		Forward:         func(req ctl.Request, respond func(ctl.Response)) { respond(ctl.Response{OK: true}) },
		PairRetryWait:   100 * time.Millisecond,
		LinkDialBackoff: 50 * time.Millisecond,
		Logf:            func(string, ...any) {},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(n.Close)
	return n
}

func TestAuthorityPolicyAppliesRejectsReplayAndPersists(t *testing.T) {
	keyDir := t.TempDir()
	keyPath := filepath.Join(keyDir, "authority.key")
	pub, err := authority.GenerateKey(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	pubB64 := base64.StdEncoding.EncodeToString(pub)
	rootA, rootB := t.TempDir(), t.TempDir()
	a := authNode(t, "bench-a", rootA, pubB64, keyPath, nil)
	b := authNode(t, "bench-b", rootB, pubB64, "", nil)

	sp, err := a.SignAuthorityPolicy([]authority.Action{
		{Op: "approve", Approver: a.Self().ID, Peer: b.Self().ID, Access: "ro"},
		{Op: "approve", Approver: b.Self().ID, Peer: a.Self().ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !a.pairs.Approved(b.Self().ID) {
		t.Fatal("authority 本机动作未生效")
	}
	if e, ok := a.pairs.Entry(b.Self().ID); !ok || e.Access != "ro" {
		t.Fatalf("access 未落表: %+v", e)
	}
	if err := b.ApplyAuthorityPolicy(sp); err != nil {
		t.Fatal(err)
	}
	if !b.pairs.Approved(a.Self().ID) {
		t.Fatal("远端动作未生效")
	}
	// 重放同一 epoch 必须拒绝
	if err := b.ApplyAuthorityPolicy(sp); err == nil {
		t.Fatal("同 epoch 重放应被拒绝")
	}
	// epoch 已持久化
	if st, err := LoadAuthorityState(rootB); err != nil || st.Epoch != sp.Policy.Epoch {
		t.Fatalf("epoch 未持久化: %+v %v", st, err)
	}
	// 篡改后验签失败
	bad := sp
	bad.Policy.Epoch++
	if err := b.ApplyAuthorityPolicy(bad); err == nil {
		t.Fatal("篡改策略应验签失败")
	}
}

func TestAuthorityPolicyPushBeforePairing(t *testing.T) {
	keyPath := filepath.Join(t.TempDir(), "authority.key")
	pub, err := authority.GenerateKey(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	pubB64 := base64.StdEncoding.EncodeToString(pub)
	a := authNode(t, "bench-a", t.TempDir(), pubB64, keyPath, nil)
	b := authNode(t, "bench-b", t.TempDir(), pubB64, "", nil)

	// 双方未配对：策略帧必须先于配对闸门被接受（引导场景）
	sp, err := a.SignAuthorityPolicy([]authority.Action{
		{Op: "approve", Approver: b.Self().ID, Peer: a.Self().ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	addr := fmt.Sprintf("127.0.0.1:%d", b.Self().Port)
	if err := a.pushPolicyOnce(addr, sp); err != nil {
		t.Fatalf("未配对节点应接受 authority 策略: %v", err)
	}
	testutil.WaitFor(t, 3*time.Second, func() bool { return b.pairs.Approved(a.Self().ID) }, "策略落表")
}

func TestAuthorityRejectsPolicyWhenNotPinned(t *testing.T) {
	keyPath := filepath.Join(t.TempDir(), "authority.key")
	_, err := authority.GenerateKey(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	plain := authNode(t, "bench-a", t.TempDir(), "", "", nil)
	priv, err := authority.LoadKey(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	sp, err := authority.Sign(priv, authority.Payload{
		Epoch: 1, Actions: []authority.Action{{Op: "approve", Approver: "aaaa", Peer: "bbbb"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := plain.ApplyAuthorityPolicy(sp); err == nil {
		t.Fatal("未 pin 的节点必须拒绝 authority 策略")
	}
}

func TestPairCodeRoundTripAndSingleUse(t *testing.T) {
	a, b := pairNodePair(t, false, false)
	code, exp, err := a.GeneratePairCode()
	if err != nil {
		t.Fatal(err)
	}
	if time.Now().After(exp) {
		t.Fatal("配对码不应立即过期")
	}
	who, err := b.ClaimPairCode(code)
	if err != nil {
		t.Fatalf("认领失败: %v", err)
	}
	if who == "" {
		t.Fatal("认领应返回节点")
	}
	if !a.pairs.Approved(b.Self().ID) || !b.pairs.Approved(a.Self().ID) {
		t.Fatal("配对码应完成双向批准")
	}
	// 单次使用
	if _, err := b.ClaimPairCode(code); err == nil {
		t.Fatal("同一配对码不能二次使用")
	}
}

func TestPairCodeWrongThenRight(t *testing.T) {
	a, b := pairNodePair(t, false, false)
	code, _, err := a.GeneratePairCode()
	if err != nil {
		t.Fatal(err)
	}
	bad := []byte(code)
	if bad[0] == 'A' {
		bad[0] = 'B'
	} else {
		bad[0] = 'A'
	}
	if _, err := b.ClaimPairCode(string(bad)); err == nil {
		t.Fatal("错误配对码必须失败")
	}
	if _, err := b.ClaimPairCode(code); err != nil {
		t.Fatalf("一次输错不应作废正确码: %v", err)
	}
}

func TestPerPeerAccess(t *testing.T) {
	n := authNode(t, "bench-access", t.TempDir(), "", "", nil)
	if _, err := n.ApprovePeerID("dead01", "ro"); err != nil {
		t.Fatal(err)
	}
	if got := n.accessFor("dead01"); got != "ro" {
		t.Fatalf("per-peer ro 未生效: %s", got)
	}
	if _, err := n.ApprovePeerID("dead01", "rw"); err != nil {
		t.Fatal(err)
	}
	if got := n.accessFor("dead01"); got != "rw" {
		t.Fatalf("per-peer rw 未生效: %s", got)
	}
	// 节点级 ro 是上限
	ro := authNode(t, "bench-ro", t.TempDir(), "", "", nil)
	ro.opt.AccessMode = "ro"
	if got := ro.accessFor("dead01"); got != "ro" {
		t.Fatalf("节点级 ro 未被遵守: %s", got)
	}
}

func TestNewPeerDefaultAccess(t *testing.T) {
	n := authNode(t, "bench-def", t.TempDir(), "", "", nil)
	// 未配置（库/测试直用 Options）：保持历史 rw 语义（空 access）。
	if _, err := n.ApprovePeerID("a0a0a0a0"); err != nil {
		t.Fatal(err)
	}
	if e, _ := n.pairs.Entry("a0a0a0a0"); e.Access != "" {
		t.Fatalf("未配置默认值时不应写 access: %+v", e)
	}
	// 配置 ro：新 peer（含待授权敲门）默认只读。
	n.opt.NewPeerAccess = "ro"
	n.pairs.Knock("d3d3d3d3", "pending", "1.2.3.4:1", false)
	if _, err := n.ApprovePeerID("d3d3d3d3"); err != nil {
		t.Fatal(err)
	}
	if e, _ := n.pairs.Entry("d3d3d3d3"); e.Access != "ro" {
		t.Fatalf("新 peer 默认应为 ro: %+v", e)
	}
	// 显式 rw 覆盖默认。
	if _, err := n.ApprovePeerID("b1b1b1b1", "rw"); err != nil {
		t.Fatal(err)
	}
	if e, _ := n.pairs.Entry("b1b1b1b1"); e.Access != "rw" {
		t.Fatalf("显式 rw 应覆盖默认: %+v", e)
	}
	// 已有 rw 的 peer 无参重批不得被降级为 ro。
	if _, err := n.ApprovePeerID("a0a0a0a0"); err != nil {
		t.Fatal(err)
	}
	if e, _ := n.pairs.Entry("a0a0a0a0"); e.Access != "" {
		t.Fatalf("已有 peer 不应被无参重批降级: %+v", e)
	}
}

func TestAutoApproveAccessNarrowing(t *testing.T) {
	st, err := LoadPairStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if !st.Knock("ab12", "bench-a", "1.2.3.4:1", true, "ro") {
		t.Fatal("auto_approve 应直接批准")
	}
	if e, _ := st.Entry("ab12"); e.Access != "ro" {
		t.Fatalf("auto_approve 应收窄为 ro: %+v", e)
	}
	// 未指定时保持空（= rw），兼容旧行为。
	st.Knock("cd34", "bench-b", "1.2.3.4:1", true)
	if e, _ := st.Entry("cd34"); e.Access != "" {
		t.Fatalf("未指定 auto access 时应为空: %+v", e)
	}
}

func TestPairCodeExpiryAndAttempts(t *testing.T) {
	n := authNode(t, "bench-code", t.TempDir(), "", "", nil)
	code, _, err := n.GeneratePairCode()
	if err != nil {
		t.Fatal(err)
	}
	n.claimMu.Lock()
	n.claim.expires = time.Now().Add(-time.Second)
	n.claimMu.Unlock()
	if err := n.consumePairCode(code); err == nil {
		t.Fatal("过期配对码必须失败")
	}
	code, _, _ = n.GeneratePairCode()
	for i := 0; i < pairCodeAttempts; i++ {
		_ = n.consumePairCode("BADCODE1")
	}
	if err := n.consumePairCode(code); err == nil {
		t.Fatal("超过尝试次数后必须作废")
	}
}

func TestClaimPairCodeErrors(t *testing.T) {
	n := authNode(t, "bench-claim", t.TempDir(), "", "", nil)
	if _, err := n.ClaimPairCode("SHORT"); err == nil {
		t.Fatal("长度不对的配对码必须失败")
	}
	if _, err := n.ClaimPairCode("ABCD2345"); err == nil {
		t.Fatal("没有已知节点时必须失败")
	}
}

func TestAuthorityInfoAndPolicyLifecycle(t *testing.T) {
	keyPath := filepath.Join(t.TempDir(), "authority.key")
	pub, err := authority.GenerateKey(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	pubB64 := base64.StdEncoding.EncodeToString(pub)
	a := authNode(t, "bench-auth", t.TempDir(), pubB64, keyPath, nil)
	if st := a.AuthorityInfo(); !st.Configured || !st.IsAuthority || st.Fingerprint == "" {
		t.Fatalf("authority 状态错误: %+v", st)
	}
	sp, err := a.SignAuthorityPolicy([]authority.Action{{Op: "approve", Approver: a.Self().ID, Peer: "abcdef01"}})
	if err != nil {
		t.Fatal(err)
	}
	if cur := a.CurrentAuthorityPolicy(); cur == nil || cur.Policy.Epoch != sp.Policy.Epoch {
		t.Fatalf("authority 应保存当前策略: %+v", cur)
	}
	// 无 peer 时推送是空操作。
	if fails := a.PushAuthorityPolicy(sp); len(fails) != 0 {
		t.Fatalf("无 peer 不应有失败: %v", fails)
	}
	// 不可达地址：推送报错而不是静默成功。
	if err := a.pushPolicyOnce("127.0.0.1:1", sp); err == nil {
		t.Fatal("不可达地址应返回错误")
	}
	// 非 authority 节点不保存策略。
	b := authNode(t, "bench-plain", t.TempDir(), pubB64, "", nil)
	if err := b.ApplyAuthorityPolicy(sp); err != nil {
		t.Fatal(err)
	}
	if b.CurrentAuthorityPolicy() != nil {
		t.Fatal("非 authority 节点不应保存可广播策略")
	}
}

func TestAuthorityStateCorruptAndPinReset(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, authorityStateFileName), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadAuthorityState(root); err == nil {
		t.Fatal("损坏的状态文件必须报错")
	}
	// 换 pin：旧 epoch 必须作废，不能挡住新 authority。
	root2 := t.TempDir()
	if err := SaveAuthorityState(root2, AuthorityState{Fingerprint: "deadbeefdeadbeef", Epoch: 9}); err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(t.TempDir(), "authority.key")
	pub, _ := authority.GenerateKey(keyPath)
	n := authNode(t, "bench-reset", root2, base64.StdEncoding.EncodeToString(pub), keyPath, nil)
	if st := n.AuthorityInfo(); st.Epoch != 0 {
		t.Fatalf("换 pin 后 epoch 应清零: %+v", st)
	}
}

func TestPushAuthorityPolicyToPeer(t *testing.T) {
	keyPath := filepath.Join(t.TempDir(), "authority.key")
	pub, err := authority.GenerateKey(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	pubB64 := base64.StdEncoding.EncodeToString(pub)
	a := authNode(t, "bench-push-a", t.TempDir(), pubB64, keyPath, nil)
	b := authNode(t, "bench-push-b", t.TempDir(), pubB64, "",
		[]string{fmt.Sprintf("127.0.0.1:%d", a.Self().Port)})
	sp, err := a.SignAuthorityPolicy([]authority.Action{
		{Op: "approve", Approver: b.Self().ID, Peer: a.Self().ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	testutil.WaitFor(t, 5*time.Second, func() bool {
		for _, p := range a.Peers() {
			if p.ID == b.Self().ID {
				return true
			}
		}
		return false
	}, "A 应发现 B")
	if fails := a.PushAuthorityPolicy(sp); len(fails) != 0 {
		t.Fatalf("推送不应失败: %v", fails)
	}
	testutil.WaitFor(t, 3*time.Second, func() bool { return b.pairs.Approved(a.Self().ID) }, "B 应应用策略")
}
