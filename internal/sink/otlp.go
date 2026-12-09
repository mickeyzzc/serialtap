package sink

import (
	"context"
	"encoding/json"
	"strconv"

	"github.com/mickeyzzc/serialtap/internal/config"
)

// otlpExporter: OpenTelemetry OTLP/HTTP（JSON 编码）日志端点。
// 一套标准可接 OTel Collector，再落到 Loki/VictoriaLogs/ES 等任意后端。
type otlpExporter struct {
	h      *httpPost
	url    string
	host   string
	labels map[string]string
}

type otlpValue struct {
	StringValue string `json:"stringValue"`
}

type otlpAttr struct {
	Key   string    `json:"key"`
	Value otlpValue `json:"value"`
}

type otlpLogRecord struct {
	TimeUnixNano string     `json:"timeUnixNano"`
	SeverityText string     `json:"severityText,omitempty"`
	Body         otlpValue  `json:"body"`
	Attributes   []otlpAttr `json:"attributes,omitempty"`
}

func newOTLP(spec config.SinkConfig, host string) (*otlpExporter, error) {
	base, err := requireURL(spec, "otlp-http 需要 url（如 http://localhost:4318）")
	if err != nil {
		return nil, err
	}
	return &otlpExporter{
		h: newHTTPPost(spec), url: concatURL(base, "/v1/logs"),
		host: host, labels: spec.Labels,
	}, nil
}

func (e *otlpExporter) Send(ctx context.Context, recs []Record) error {
	records := make([]otlpLogRecord, 0, len(recs))
	for _, r := range recs {
		sev := "INFO"
		if r.Channel == "events" {
			sev = "WARN"
		}
		attrs := []otlpAttr{
			{Key: "device", Value: otlpValue{StringValue: r.Device}},
			{Key: "channel", Value: otlpValue{StringValue: r.Channel}},
		}
		for k, v := range e.labels {
			attrs = append(attrs, otlpAttr{Key: k, Value: otlpValue{StringValue: v}})
		}
		records = append(records, otlpLogRecord{
			TimeUnixNano: strconv.FormatInt(r.Time.UnixNano(), 10),
			SeverityText: sev,
			Body:         otlpValue{StringValue: r.Message},
			Attributes:   attrs,
		})
	}
	payload := map[string]any{
		"resourceLogs": []any{map[string]any{
			"resource": map[string]any{
				"attributes": []otlpAttr{
					{Key: "service.name", Value: otlpValue{StringValue: "serialtap"}},
					{Key: "host.name", Value: otlpValue{StringValue: e.host}},
				},
			},
			"scopeLogs": []any{map[string]any{
				"scope":      map[string]any{"name": "serialtap"},
				"logRecords": records,
			}},
		}},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	return e.h.post(ctx, e.url, "application/json", body, nil)
}
