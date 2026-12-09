# Shipping logs to central log systems

serialtap can mirror every captured line and every event to one or more
central backends while keeping the local dual-channel files intact (the web
panel, `logs`, `analyze` and the MCP tools keep working on local files).

Shipping is **asynchronous and bounded** — capture never waits on the
network:

- each sink has its own worker goroutine, bounded queue (default 4096),
  batch (default 200) and flush interval (default 1 s)
- a full queue **drops the newest record** and increments a counter; a failed
  batch is retried 3 times with exponential backoff (200 ms → 600 ms →
  1.8 s) and then dropped
- one broken backend never affects another backend, and never affects serial
  capture
- on shutdown the daemon flushes what is already queued (bounded)

No disk spooling: an outage longer than the queue lasts loses records. If you
need durable delivery, point the OTLP sink at a local collector, or keep
using the local log files (they are the source of truth) with a shipper such
as Vector/Fluent Bit.

## Configuration

Add a `sinks` array to `config.json` (and `sinks: []` is the default):

```json
{
  "sinks": [
    { "type": "loki", "url": "http://loki:3100", "labels": { "env": "bench" } }
  ]
}
```

| Field | Type | Default | Meaning |
|---|---|---|---|
| `type` | string | — | `loki` \| `victorialogs` \| `elasticsearch` \| `graylog` \| `splunk-hec` \| `otlp-http` \| `syslog` \| `datadog` \| `prometheus` |
| `url` | string | — | Backend base URL (syslog: `host:port` or `udp://host:port` / `tcp://host:port`; prometheus: Pushgateway base URL). A URL that already contains the full endpoint path is used as-is. |
| `listen` | string | `""` | Prometheus pull mode: local `/metrics` listen address (e.g. `127.0.0.1:9109`). `url` (push mode) wins when both are set. |
| `network` | string | `udp` | syslog transport: `udp` \| `tcp` (TCP uses newline framing, RFC6587 non-transparent). |
| `index` | string | `serialtap` | Elasticsearch index. |
| `token` | string | `""` | Splunk HEC token / Datadog API key. |
| `tenant` | string | `""` | Loki `X-Scope-OrgID` / VictoriaLogs `AccountID`. |
| `labels` | {k: v} | `{}` | Extra static labels/fields (Loki stream labels; structured fields elsewhere). |
| `headers` | {k: v} | `{}` | Extra HTTP headers (custom auth). |
| `username` / `password` | string | `""` | HTTP basic auth. |
| `insecure_skip_verify` | bool | `false` | Skip TLS verification (self-signed internal endpoints only). |
| `timeout_s` | int | `10` | Per-send timeout. |
| `batch` | int | `200` | Records per batch. |
| `flush_ms` | int | `1000` | Max time a record waits before a batch is sent. |
| `queue` | int | `4096` | Queue depth per sink (drop when full). |
| `events` | bool | `true` | Also ship the `events` channel (signature hits + collector lifecycle). `false` = full stream only. |

Every record carries `host` (hostname), `device` (log directory name) and
`channel` (`serial` or `events`), plus the `labels` you configure and the
original millisecond-timestamped line text.

## Backend examples

### Grafana Loki

```json
{ "type": "loki", "url": "http://loki:3100", "labels": { "env": "bench" } }
```

POSTs JSON to `/loki/api/v1/push`. Stream labels are `job=serialtap`,
`device`, `channel`, plus `labels`. Keep label values low-cardinality; use
`events: false` if the event stream is noisy. `tenant` sets `X-Scope-OrgID`.

### VictoriaLogs

```json
{ "type": "victorialogs", "url": "http://127.0.0.1:9428" }
```

POSTs JSON lines to `/insert/jsonline` with `_time`, `_msg`, and stream fields
`host,device,channel`. `tenant` sets the `AccountID` header.

### Elasticsearch / OpenSearch

```json
{ "type": "elasticsearch", "url": "http://localhost:9200", "index": "serialtap" }
```

POSTs NDJSON `_bulk` documents with `@timestamp`, `message`, `device`,
`channel`, `host` and `labels`.

### Graylog (GELF HTTP)

```json
{ "type": "graylog", "url": "http://graylog:12201" }
```

POSTs one GELF JSON message per line to `/gelf` (`_app`, `_device`,
`_channel`, and `_`-prefixed labels).

### Splunk HEC

```json
{ "type": "splunk-hec", "url": "https://splunk:8088", "token": "xxxx" }
```

POSTs to `/services/collector/event` with `Authorization: Splunk <token>`.

### OpenTelemetry (OTLP/HTTP)

```json
{ "type": "otlp-http", "url": "http://localhost:4318" }
```

POSTs OTLP/JSON to `/v1/logs`: `service.name=serialtap`, `host.name`, log
records with `device`/`channel` attributes and `severityText` INFO (serial) or
WARN (events). The most portable option: an OTel Collector can fan out to
Loki, VictoriaLogs, Elasticsearch, …

### Syslog (RFC5424)

```json
{ "type": "syslog", "url": "udp://192.168.1.10:514" }
```

Facility `user`; severity `info` for the serial stream (PRI 14) and `warning`
for events (PRI 12). Structured data carries `device` and `channel`
(`[serialtap@32473 ...]`). Works with rsyslog, journald remote, Graylog syslog
inputs, etc.

### Datadog

```json
{ "type": "datadog", "token": "your-api-key" }
```

POSTs to `https://http-intake.logs.datadoghq.com/api/v2/logs` (or `url` if
set) with `DD-API-KEY`.

### Prometheus

Metrics export (issue #92): **counters only** (line / byte counts per
`device` × `channel`), no line content — use one of the backends above for
content shipping. Two forms, pick one:

Pull mode (the usual setup — Prometheus scrapes you):

```json
{ "type": "prometheus", "listen": "127.0.0.1:9109", "labels": { "env": "bench" } }
```

A local `/metrics` endpoint serves every path; Prometheus config:

```yaml
scrape_configs:
  - job_name: serialtap
    static_configs:
      - targets: ["capture-host:9109"]
```

Push mode (Pushgateway — `url` wins over `listen`):

```json
{ "type": "prometheus", "url": "http://pushgateway:9091" }
```

Each batch POSTs a **cumulative snapshot** to
`<url>/metrics/job/serialtap/instance/<hostname>` (Pushgateway replaces
previous values, so we push totals rather than deltas). The job is always
`serialtap`; `instance` is the hostname, separating multiple capture hosts.

Exposed metrics:

| Metric | Type | Labels | Meaning |
|---|---|---|---|
| `serialtap_lines_total` | counter | `device`, `channel` + `labels` | Lines forwarded. |
| `serialtap_bytes_total` | counter | `device`, `channel` + `labels` | Bytes forwarded. |

Lines are not counted when the events channel is off (`events: false`).
Shares the worker skeleton with the other backends: in pull mode Send is a
pure atomic increment and never blocks capture.

## Operational notes

- **Tokens live in `config.json`** — keep it `chmod 600`, never commit it.
- TLS verification is on by default; `insecure_skip_verify` is for internal
  self-signed endpoints only.
- Sink errors are logged when the state changes (first failure and recovery),
  not per record; the per-sink counters (`sent`/`dropped`/`errors`) are kept
  in memory.
- The local files under `root` remain the complete record: a sink is a
  mirror, not a replacement. Disk writes and sink forwarding are independent
  (a sink failure never interrupts capture; a disk failure still forwards).
