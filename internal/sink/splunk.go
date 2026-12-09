package sink

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/mickeyzzc/serialtap/internal/config"
)

// splunkExporter: Splunk HTTP Event Collector（JSON 事件流）。
type splunkExporter struct {
	h      *httpPost
	url    string
	host   string
	token  string
	labels map[string]string
}

func newSplunk(spec config.SinkConfig, host string) (*splunkExporter, error) {
	base, err := requireURL(spec, "splunk-hec 需要 url（如 https://splunk:8088）")
	if err != nil {
		return nil, err
	}
	return &splunkExporter{
		h: newHTTPPost(spec), url: concatURL(base, "/services/collector/event"),
		host: host, token: spec.Token, labels: spec.Labels,
	}, nil
}

func (e *splunkExporter) Send(ctx context.Context, recs []Record) error {
	var b strings.Builder
	for _, r := range recs {
		ev := map[string]any{"message": r.Message, "device": r.Device, "channel": r.Channel}
		for k, v := range e.labels {
			ev[k] = v
		}
		m := map[string]any{
			"time":       float64(r.Time.UnixNano()) / 1e9,
			"host":       e.host,
			"source":     "serialtap",
			"sourcetype": "serialtap",
			"event":      ev,
		}
		line, err := json.Marshal(m)
		if err != nil {
			return err
		}
		b.Write(line)
		b.WriteByte('\n')
	}
	var hdr map[string]string
	if e.token != "" {
		hdr = map[string]string{"Authorization": "Splunk " + e.token}
	}
	return e.h.post(ctx, e.url, "application/json", []byte(b.String()), hdr)
}
