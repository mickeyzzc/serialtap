// proxy.go — 透明代理端点的生命周期：ctl proxy start/stop 为设备开/关
// TCP 监听，客户端接入即挂到对应采集器的透传桥（单客户端）。
// 默认监听 127.0.0.1:0（本机业务程序）；网络串口桥（issue #93）经
// ProxyStartBridge 指定非本机监听并可选令牌鉴权。
// 纯基础设施：只搬字节，不理解协议；设备移除/守护退出时联动收口。
package daemon

import (
	"bytes"
	"crypto/subtle"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/mickeyzzc/serialtap/internal/collector"
)

// bridgeAuthTimeout: 令牌首行的最长等待。期间连接未完成握手即拒。
const bridgeAuthTimeout = 5 * time.Second

// ProxyStart: 为匹配设备各开一个回环 TCP 监听（原行为，网络串口桥的
// 缺省形态），返回第一个端点及其所属设备 name/key。多设备匹配时
// 全部开通，端点以 status 为准。
func (d *daemon) ProxyStart(pattern string) (string, string, string, error) {
	return d.ProxyStartBridge(pattern, "", "")
}

// ProxyStartBridge: 网络串口桥（issue #93）——listen 为空 = 127.0.0.1:0
// （与本机代理一致）；非空（如 ":7788"）即对局域网开放。token 非空时
// 客户端接入须先发送一行令牌（恒定时间比较；令牌本体绝不入日志）。
// 已开的监听复用（幂等）；重复调用以最后一次的 token 为准。回报设备
// 身份供客户端校验"拨的就是选中的那台"——多板同名场景下这是防连错
// 板的关键一环。
func (d *daemon) ProxyStartBridge(pattern, listen, token string) (string, string, string, error) {
	keys, cs := d.matches(pattern)
	if len(cs) == 0 {
		return "", "", "", fmt.Errorf("没有匹配 %q 的采集设备", pattern)
	}
	if listen == "" {
		listen = "127.0.0.1:0"
	}
	d.proxyMu.Lock()
	defer d.proxyMu.Unlock()
	first, devName, devKey := "", "", ""
	for i := range keys { // 已有监听的匹配设备：复用端点，令牌以最新为准
		if ln, ok := d.proxies[keys[i]]; ok && first == "" {
			first = ln.Addr().String()
			devName, devKey = cs[i].DeviceName(), keys[i]
		}
	}
	for i := range keys {
		key := keys[i]
		if _, ok := d.proxies[key]; ok {
			d.proxyTokens[key] = token
			continue
		}
		ln, err := net.Listen("tcp", listen)
		if err != nil {
			d.logf("[proxy] 监听创建失败 %s: %v", cs[i].DeviceName(), err)
			continue
		}
		d.proxies[key] = ln
		d.proxyTokens[key] = token
		if first == "" {
			first = ln.Addr().String()
			devName, devKey = cs[i].DeviceName(), key
		}
		go d.acceptLoop(ln, cs[i], key)
		auth := ""
		if token != "" {
			auth = "（令牌鉴权）"
		}
		cs[i].LogEvent("proxy endpoint open: %s%s", ln.Addr().String(), auth)
		d.logf("[proxy] %s 透传端点 %s%s", cs[i].DeviceName(), ln.Addr().String(), auth)
	}
	if first == "" {
		return "", "", "", fmt.Errorf("代理监听创建失败（详见守护日志）")
	}
	return first, devName, devKey, nil
}

// ProxyStop: 关闭匹配设备的监听并摘除活跃代理会话。返回关停数。
func (d *daemon) ProxyStop(pattern string) (int, error) {
	keys, cs := d.matches(pattern)
	if len(cs) == 0 {
		return 0, fmt.Errorf("没有匹配 %q 的采集设备", pattern)
	}
	d.proxyMu.Lock()
	defer d.proxyMu.Unlock()
	n := 0
	for i, key := range keys {
		if ln, ok := d.proxies[key]; ok {
			_ = ln.Close()
			delete(d.proxies, key)
			delete(d.proxyTokens, key)
			cs[i].DetachProxy()
			cs[i].LogEvent("proxy endpoint closed: %s", ln.Addr().String())
			n++
		}
	}
	return n, nil
}

// proxyEndpointOf: 设备当前的透传监听端点（未开 = 空串）。status 暴露给
// 客户端做"端点已存在则附加、不开新的"判定（所有权语义见 homepulse link）。
func (d *daemon) proxyEndpointOf(key string) string {
	d.proxyMu.Lock()
	defer d.proxyMu.Unlock()
	if ln, ok := d.proxies[key]; ok {
		return ln.Addr().String()
	}
	return ""
}

// acceptLoop: 单客户端语义 —— 已有会话时拒绝新连接（关闭之）。
// 端点配置了令牌时先做握手：首行须等于令牌（恒定时间比较），余量字节
// 原样随桥转发（握手不吃业务首包）。拒绝也留事件痕迹：面板上能看到
// "有人抢线/令牌错误被拒"，与接入/断开构成完整记录。
func (d *daemon) acceptLoop(ln net.Listener, c *collector.Collector, key string) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return // 监听已关（stop / 设备移除 / 退出）
		}
		token := d.proxyTokenOf(key)
		var initial []byte
		if token != "" {
			var ok bool
			if initial, ok = bridgeAuth(conn, token); !ok {
				c.LogEvent("proxy: 令牌校验失败 %s，连接拒绝", conn.RemoteAddr())
				_ = conn.Close()
				continue
			}
		}
		if err := c.AttachProxyWith(conn, initial); err != nil {
			c.LogEvent("proxy: 接入被拒 %s（%v）", conn.RemoteAddr(), err)
			_ = conn.Close()
			continue
		}
	}
}

// proxyTokenOf: 设备端点当前令牌（proxyMu 保护；空 = 免鉴权）。
func (d *daemon) proxyTokenOf(key string) string {
	d.proxyMu.Lock()
	defer d.proxyMu.Unlock()
	return d.proxyTokens[key]
}

// bridgeAuth: 网络串口桥接入握手——首行须等于令牌（恒定时间比较，
// 防时序侧信道）。成功返回首行之后的余量字节（可能为空）；失败或
// 超时（5s 没送出首行）返回 false，由调用方关连接。
func bridgeAuth(conn net.Conn, token string) ([]byte, bool) {
	_ = conn.SetReadDeadline(time.Now().Add(bridgeAuthTimeout))
	defer func() { _ = conn.SetReadDeadline(time.Time{}) }()
	var buf []byte
	tmp := make([]byte, 256)
	for len(buf) <= 512 { // 令牌行长度上限：超长即拒，防恶意灌包
		n, err := conn.Read(tmp)
		buf = append(buf, tmp[:n]...)
		if i := bytes.IndexByte(buf, '\n'); i >= 0 {
			got := strings.TrimRight(string(buf[:i]), "\r")
			if subtle.ConstantTimeCompare([]byte(got), []byte(token)) == 1 {
				return buf[i+1:], true
			}
			return nil, false
		}
		if err != nil {
			return nil, false // 超时 / EOF / 重置
		}
	}
	return nil, false
}

// proxyRemove: 设备移除时收口其监听与会话（Tick 调用）。
func (d *daemon) proxyRemove(key string) {
	d.proxyMu.Lock()
	ln, ok := d.proxies[key]
	if ok {
		delete(d.proxies, key)
		delete(d.proxyTokens, key)
	}
	d.proxyMu.Unlock()
	if ok {
		_ = ln.Close()
	}
}

// proxyCloseAll: 守护退出时全量收口（Shutdown 调用）。
func (d *daemon) proxyCloseAll() {
	d.proxyMu.Lock()
	defer d.proxyMu.Unlock()
	for key, ln := range d.proxies {
		_ = ln.Close()
		delete(d.proxies, key)
	}
}
