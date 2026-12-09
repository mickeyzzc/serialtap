package sink

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/mickeyzzc/serialtap/internal/config"
)

// syslogExporter: RFC5424 syslog over UDP/TCP（通用兜底：rsyslog、journald、
// Graylog syslog 输入、各类采集器都收）。
type syslogExporter struct {
	network string
	addr    string
	host    string
	timeout time.Duration
}

// sdEscape: RFC5424 STRUCTURED-DATA 参数转义（\ " ]）。
func sdEscape(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, `]`, `\]`)
	return r.Replace(s)
}

func newSyslog(spec config.SinkConfig, host string) (*syslogExporter, error) {
	if spec.URL == "" {
		return nil, fmt.Errorf("syslog 需要 url（host:port 或 udp://host:port / tcp://host:port）")
	}
	network, addr := spec.Network, spec.URL
	// 只把显式 "scheme://" 形式当传输协议；"localhost:514" 不能被
	// url.Parse 误判成 scheme=localhost
	if u, err := url.Parse(spec.URL); err == nil && strings.Contains(spec.URL, "://") {
		if u.Scheme != "udp" && u.Scheme != "tcp" {
			return nil, fmt.Errorf("syslog url scheme 只支持 udp/tcp（收到 %q）", u.Scheme)
		}
		network, addr = u.Scheme, u.Host
	}
	if network == "" {
		network = "udp"
	}
	if network != "udp" && network != "tcp" {
		return nil, fmt.Errorf("syslog network 只支持 udp|tcp（收到 %q）", network)
	}
	if addr == "" {
		return nil, fmt.Errorf("syslog 地址为空")
	}
	if _, _, err := net.SplitHostPort(addr); err != nil {
		return nil, fmt.Errorf("syslog 地址需 host:port: %w", err)
	}
	return &syslogExporter{
		network: network, addr: addr, host: host, timeout: timeoutOf(spec),
	}, nil
}

func (e *syslogExporter) Send(ctx context.Context, recs []Record) error {
	d := net.Dialer{Timeout: e.timeout}
	conn, err := d.DialContext(ctx, e.network, e.addr)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	for _, r := range recs {
		if _, err := io.WriteString(conn, e.format(r)); err != nil {
			return err
		}
	}
	return nil
}

// format: RFC5424。PRI：serial=user.info(14)，events=user.warning(12)；
// 结构化数据带设备与通道。
func (e *syslogExporter) format(r Record) string {
	sev := 6 // informational
	if r.Channel == "events" {
		sev = 4 // warning
	}
	pri := 1*8 + sev // facility user
	sd := fmt.Sprintf(`[serialtap@32473 device="%s" channel="%s"]`,
		sdEscape(r.Device), sdEscape(r.Channel))
	msg := r.Message
	// TCP 用换行分帧（RFC6587 non-transparent-framing）；UDP 一并保留，接收端会剥掉
	return fmt.Sprintf("<%d>1 %s %s serialtap - - %s %s\n",
		pri, r.Time.UTC().Format(time.RFC3339Nano), e.host, sd, msg)
}
