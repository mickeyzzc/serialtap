package sink

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/mickeyzzc/serialtap/internal/config"
)

// Exporter: 一个日志后端的批量发送实现。Send 返回错误即触发上层退避重试。
type Exporter interface {
	Send(ctx context.Context, recs []Record) error
}

// newExporter: type → 导出器。新增后端只需在这里注册 + 一个文件。
func newExporter(spec config.SinkConfig, host string) (Exporter, error) {
	switch spec.Type {
	case "loki":
		return newLoki(spec)
	case "victorialogs":
		return newVictoriaLogs(spec, host)
	case "elasticsearch", "opensearch":
		return newElasticsearch(spec, host)
	case "graylog", "gelf":
		return newGraylog(spec, host)
	case "splunk-hec", "splunk":
		return newSplunk(spec, host)
	case "otlp-http", "otlp":
		return newOTLP(spec, host)
	case "syslog":
		return newSyslog(spec, host)
	case "datadog":
		return newDatadog(spec, host)
	case "prometheus":
		return newPrometheus(spec, host)
	default:
		return nil, fmt.Errorf("未知 type %q（支持 loki/victorialogs/elasticsearch/graylog/splunk-hec/otlp-http/syslog/datadog/prometheus）", spec.Type)
	}
}

// concatURL: 基地址 + 固定路径；用户已给完整路径（后缀匹配）则不重复拼接。
func concatURL(base, path string) string {
	b := strings.TrimRight(base, "/")
	if strings.HasSuffix(b, path) {
		return b
	}
	return b + path
}

// httpPost: 带认证/头/超时的 JSON POST 助手。
type httpPost struct {
	client *http.Client
	spec   config.SinkConfig
}

func newHTTPPost(spec config.SinkConfig) *httpPost {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if spec.InsecureSkipVerify {
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // 显式配置项：自签内网端点
	}
	return &httpPost{
		client: &http.Client{Transport: tr, Timeout: timeoutOf(spec)},
		spec:   spec,
	}
}

// post: 发送请求体；extra 头覆盖配置头。非 2xx 返回带响应片段的错误。
func (h *httpPost) post(ctx context.Context, url, contentType string, body []byte, extra map[string]string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for k, v := range h.spec.Headers {
		req.Header.Set(k, v)
	}
	for k, v := range extra {
		req.Header.Set(k, v)
	}
	if h.spec.Username != "" {
		req.SetBasicAuth(h.spec.Username, h.spec.Password)
	}
	resp, err := h.client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	return nil
}

// requireURL: 后端地址必填校验（带可操作提示）。
func requireURL(spec config.SinkConfig, hint string) (string, error) {
	if spec.URL == "" {
		return "", errors.New(hint)
	}
	return spec.URL, nil
}
