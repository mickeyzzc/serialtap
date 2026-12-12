package authority

import (
	"crypto/ed25519"
	"encoding/json"
	"path/filepath"
	"testing"
)

func TestKeySignVerifyAndTamper(t *testing.T) {
	path := filepath.Join(t.TempDir(), "authority.key")
	pub, err := GenerateKey(path)
	if err != nil {
		t.Fatal(err)
	}
	priv, err := LoadKey(path)
	if err != nil {
		t.Fatal(err)
	}
	if !pub.Equal(priv.Public()) {
		t.Fatal("加载的私钥与生成公钥不匹配")
	}
	sp, err := Sign(priv, Payload{Epoch: 1, Actions: []Action{{Op: "approve", Approver: "aaaa", Peer: "bbbb", Access: "ro"}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(pub, sp); err != nil {
		t.Fatalf("合法策略验签失败: %v", err)
	}
	// 篡改动作必须验签失败
	bad := sp
	bad.Policy.Actions = append([]Action{}, sp.Policy.Actions...)
	bad.Policy.Actions[0].Peer = "cccc"
	if err := Verify(pub, bad); err == nil {
		t.Fatal("篡改后的策略必须验签失败")
	}
	// 另一把钥匙不能验过
	otherPub, _ := GenerateKey(filepath.Join(t.TempDir(), "other.key"))
	if err := Verify(otherPub, sp); err == nil {
		t.Fatal("非 pin 公钥必须验签失败")
	}
}

func TestValidateRejectsBadActions(t *testing.T) {
	cases := []Payload{
		{Epoch: 1},
		{Epoch: 0, Actions: []Action{{Op: "approve", Approver: "a", Peer: "b"}}},
		{Epoch: 1, Actions: []Action{{Op: "nope", Approver: "a", Peer: "b"}}},
		{Epoch: 1, Actions: []Action{{Op: "approve", Approver: "a", Peer: "a"}}},
		{Epoch: 1, Actions: []Action{{Op: "approve", Approver: "a", Peer: "b", Access: "admin"}}},
		{Epoch: 1, Actions: []Action{{Op: "revoke", Approver: "a", Peer: "b", Access: "ro"}}},
	}
	for i, p := range cases {
		p.V = PolicyVersion
		if err := Validate(p); err == nil {
			t.Fatalf("case %d 应被拒绝: %+v", i, p)
		}
	}
}

func TestSignedPolicyJSONRoundTrip(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	_ = pub
	sp, err := Sign(priv, Payload{Epoch: 7, Actions: []Action{{Op: "approve", Approver: "a", Peer: "b"}}})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(sp)
	var back SignedPolicy
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if err := Verify(priv.Public().(ed25519.PublicKey), back); err != nil {
		t.Fatalf("JSON 往返后验签失败: %v", err)
	}
}
