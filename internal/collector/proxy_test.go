package collector

import (
	"net"
	"regexp"
	"testing"

	"github.com/mickeyzzc/serialtap/internal/config"
	"github.com/mickeyzzc/serialtap/internal/device"
	"github.com/mickeyzzc/serialtap/internal/logstore"
	"github.com/mickeyzzc/serialtap/internal/pause"
	"github.com/mickeyzzc/serialtap/internal/signature"
)

// SetProxyTapExclude: fleet 热更新透传剔除正则，同时影响已有采集器。
func TestSetProxyTapExcludeHot(t *testing.T) {
	w, err := logstore.NewDeviceWriter(t.TempDir(), "dev", 1)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	p, _, err := pause.LoadPauseFile(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c := NewCollector(device.DeviceInfo{Tty: "/dev/fake", Key: "k", Name: "dev"},
		config.DefaultConfig(), w, signature.New(nil), p, nil)

	// proxyTapDrop 只在透传会话活跃时生效
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()
	c.proxyMu.Lock()
	c.proxyConn = server
	c.proxyMu.Unlock()

	if c.proxyTapDrop("#S1 1") {
		t.Fatal("默认不应过滤")
	}
	c.SetProxyTapExclude(regexp.MustCompile(`^#S1 `))
	if !c.proxyTapDrop("#S1 1") {
		t.Fatal("热更新后应过滤 #S1")
	}
	if c.proxyTapDrop("other") {
		t.Fatal("不匹配的行不应过滤")
	}
	c.SetProxyTapExclude(nil)
	if c.proxyTapDrop("#S1 1") {
		t.Fatal("清除后不应过滤")
	}
}
