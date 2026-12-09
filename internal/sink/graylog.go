package sink

import (
	"context"
	"encoding/json"

	"github.com/mickeyzzc/serialtap/internal/config"
)

// gelfExporter: Graylog GELF HTTP 输入（每行一条 GELF JSON）。
type gelfExporter struct {
	h      *httpPost
	url    string
	host   string
	labels map[string]string
}

func newGraylog(spec config.SinkConfig, host string) (*gelfExporter, error) {
	base, err := requireURL(spec, "graylog 需要 url（如 http://graylog:12201）")
	if err != nil {
		return nil, err
	}
	return &gelfExporter{
		h: newHTTPPost(spec), url: concatURL(base, "/gelf"),
		host: host, labels: spec.Labels,
	}, nil
}

func (e *gelfExporter) Send(ctx context.Context, recs []Record) error {
	for _, r := range recs {
		m := map[string]any{
			"version":       "1.1",
			"host":          e.host,
			"short_message": r.Message,
			"timestamp":     float64(r.Time.UnixNano()) / 1e9,
			"_app":          "serialtap",
			"_device":       r.Device,
			"_channel":      r.Channel,
		}
		for k, v := range e.labels {
			m["_"+k] = v
		}
		body, err := json.Marshal(m)
		if err != nil {
			return err
		}
		if err := e.h.post(ctx, e.url, "application/json", body, nil); err != nil {
			return err
		}
	}
	return nil
}
