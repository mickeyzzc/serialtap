package sink

import (
	"context"
	"encoding/json"

	"github.com/mickeyzzc/serialtap/internal/config"
)

// ddExporter: Datadog Logs intake（HTTP JSON 数组，DD-API-KEY 认证）。
type ddExporter struct {
	h      *httpPost
	url    string
	host   string
	token  string
	labels map[string]string
}

const ddDefaultURL = "https://http-intake.logs.datadoghq.com/api/v2/logs"

func newDatadog(spec config.SinkConfig, host string) (*ddExporter, error) {
	u := spec.URL
	if u == "" {
		u = ddDefaultURL
	}
	return &ddExporter{
		h: newHTTPPost(spec), url: u, host: host,
		token: spec.Token, labels: spec.Labels,
	}, nil
}

func (e *ddExporter) Send(ctx context.Context, recs []Record) error {
	arr := make([]map[string]any, 0, len(recs))
	for _, r := range recs {
		m := map[string]any{
			"ddsource": "serialtap",
			"service":  "serialtap",
			"hostname": e.host,
			"message":  r.Message,
			"device":   r.Device,
			"channel":  r.Channel,
		}
		for k, v := range e.labels {
			m[k] = v
		}
		arr = append(arr, m)
	}
	body, err := json.Marshal(arr)
	if err != nil {
		return err
	}
	var hdr map[string]string
	if e.token != "" {
		hdr = map[string]string{"DD-API-KEY": e.token}
	}
	return e.h.post(ctx, e.url, "application/json", body, hdr)
}
