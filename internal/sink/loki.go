package sink

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/mickeyzzc/serialtap/internal/config"
)

// lokiExporter: Grafana Loki HTTP push（JSON 编码，免 snappy/protobuf 依赖）。
// 每设备/通道一条 stream，静态 labels 并入标签集。
type lokiExporter struct {
	h      *httpPost
	url    string
	labels map[string]string
	tenant string
}

func newLoki(spec config.SinkConfig) (*lokiExporter, error) {
	base, err := requireURL(spec, "loki 需要 url（如 http://loki:3100）")
	if err != nil {
		return nil, err
	}
	return &lokiExporter{
		h:      newHTTPPost(spec),
		url:    concatURL(base, "/loki/api/v1/push"),
		labels: spec.Labels,
		tenant: spec.Tenant,
	}, nil
}

type lokiStream struct {
	Stream map[string]string `json:"stream"`
	Values [][2]string       `json:"values"`
}

func (e *lokiExporter) Send(ctx context.Context, recs []Record) error {
	idx := map[string]int{}
	var streams []lokiStream
	for _, r := range recs {
		lbl := map[string]string{"job": "serialtap", "device": r.Device, "channel": r.Channel}
		for k, v := range e.labels {
			lbl[k] = v
		}
		key := labelKey(lbl)
		i, ok := idx[key]
		if !ok {
			i = len(streams)
			idx[key] = i
			streams = append(streams, lokiStream{Stream: lbl})
		}
		streams[i].Values = append(streams[i].Values,
			[2]string{strconv.FormatInt(r.Time.UnixNano(), 10), r.Message})
	}
	body, err := json.Marshal(map[string]any{"streams": streams})
	if err != nil {
		return err
	}
	var hdr map[string]string
	if e.tenant != "" {
		hdr = map[string]string{"X-Scope-OrgID": e.tenant}
	}
	return e.h.post(ctx, e.url, "application/json", body, hdr)
}

// labelKey: 标签集的稳定分组键（排序后 k=v 拼接）。
func labelKey(lbl map[string]string) string {
	keys := make([]string, 0, len(lbl))
	for k := range lbl {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		fmt.Fprintf(&b, "%s=%q,", k, lbl[k])
	}
	return b.String()
}
