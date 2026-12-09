package sink

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/mickeyzzc/serialtap/internal/config"
)

// esExporter: Elasticsearch / OpenSearch 的 _bulk 摄取（NDJSON）。
type esExporter struct {
	h      *httpPost
	url    string
	index  string
	host   string
	labels map[string]string
}

func newElasticsearch(spec config.SinkConfig, host string) (*esExporter, error) {
	base, err := requireURL(spec, "elasticsearch 需要 url（如 http://localhost:9200）")
	if err != nil {
		return nil, err
	}
	idx := spec.Index
	if idx == "" {
		idx = "serialtap"
	}
	return &esExporter{
		h: newHTTPPost(spec), url: concatURL(base, "/_bulk"),
		index: idx, host: host, labels: spec.Labels,
	}, nil
}

func (e *esExporter) Send(ctx context.Context, recs []Record) error {
	var b strings.Builder
	for _, r := range recs {
		meta, err := json.Marshal(map[string]any{"create": map[string]any{"_index": e.index}})
		if err != nil {
			return err
		}
		doc := map[string]any{
			"@timestamp": r.Time.UTC().Format(time.RFC3339Nano),
			"message":    r.Message,
			"host":       e.host,
			"device":     r.Device,
			"channel":    r.Channel,
		}
		for k, v := range e.labels {
			doc[k] = v
		}
		d, err := json.Marshal(doc)
		if err != nil {
			return err
		}
		b.Write(meta)
		b.WriteByte('\n')
		b.Write(d)
		b.WriteByte('\n')
	}
	return e.h.post(ctx, e.url, "application/x-ndjson", []byte(b.String()), nil)
}
