package sink

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/mickeyzzc/serialtap/internal/config"
)

// vlExporter: VictoriaLogs 的 JSON lines 摄取
// （POST /insert/jsonline，原生格式，无需额外依赖）。
type vlExporter struct {
	h      *httpPost
	url    string
	host   string
	labels map[string]string
	tenant string
}

func newVictoriaLogs(spec config.SinkConfig, host string) (*vlExporter, error) {
	base, err := requireURL(spec, "victorialogs 需要 url（如 http://127.0.0.1:9428）")
	if err != nil {
		return nil, err
	}
	u := concatURL(base, "/insert/jsonline") + "?_stream_fields=host,device,channel"
	return &vlExporter{
		h: newHTTPPost(spec), url: u, host: host,
		labels: spec.Labels, tenant: spec.Tenant,
	}, nil
}

func (e *vlExporter) Send(ctx context.Context, recs []Record) error {
	var b strings.Builder
	for _, r := range recs {
		m := map[string]any{
			"_time": r.Time.UTC().Format(time.RFC3339Nano),
			"_msg":  r.Message,
			"host":  e.host, "device": r.Device, "channel": r.Channel,
		}
		for k, v := range e.labels {
			m[k] = v
		}
		line, err := json.Marshal(m)
		if err != nil {
			return err
		}
		b.Write(line)
		b.WriteByte('\n')
	}
	var hdr map[string]string
	if e.tenant != "" {
		// VictoriaLogs 多租户：AccountID 头（enterprise / vlagent 部署）
		hdr = map[string]string{"AccountID": e.tenant}
	}
	return e.h.post(ctx, e.url, "application/stream+json", []byte(b.String()), hdr)
}
