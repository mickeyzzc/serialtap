# 日志外发到中心日志系统

serialtap 可以把采集到的每一行和每个事件镜像到一个或多个中心日志后端，
同时保留本地双通道文件（Web 面板、`logs`、`analyze`、MCP 工具照常工作）。

外发是**异步且有界**的——采集绝不等待网络：

- 每个目标独立 worker：有界队列（默认 4096）、批量（默认 200）、
  刷新间隔（默认 1s）
- 队列满时**丢弃最新记录**并计数；发送失败按指数退避重试 3 次
  （200ms → 600ms → 1.8s），仍失败则整批丢弃
- 一个后端挂掉不影响其它后端，更不影响串口采集
- 守护进程退出时尽量把已入队的数据发完（有界）

没有磁盘缓冲：后端长时间不可用会丢记录（队列有限）。需要可靠投递时，
可把 OTLP 指向本机 collector，或继续用本地日志文件（它们是完整记录）
配合 Vector/Fluent Bit 等转发器。

## 配置

在 `config.json` 里加 `sinks` 数组（默认 `sinks: []` 即不外发）：

```json
{
  "sinks": [
    { "type": "loki", "url": "http://loki:3100", "labels": { "env": "bench" } }
  ]
}
```

| 字段 | 类型 | 默认 | 含义 |
|---|---|---|---|
| `type` | string | — | `loki` \| `victorialogs` \| `elasticsearch` \| `graylog` \| `splunk-hec` \| `otlp-http` \| `syslog` \| `datadog` \| `prometheus` |
| `url` | string | — | 服务基地址（syslog 为 `host:port` 或 `udp://host:port` / `tcp://host:port`；prometheus 为 Pushgateway 基地址）。已含完整端点路径的 URL 原样使用 |
| `listen` | string | `""` | prometheus 拉模式：本机 `/metrics` 监听地址（如 `127.0.0.1:9109`）。与 `url` 同时配置时 `url`（推模式）优先 |
| `network` | string | `udp` | syslog 传输：`udp` \| `tcp`（TCP 用换行分帧，RFC6587 non-transparent） |
| `index` | string | `serialtap` | Elasticsearch 索引 |
| `token` | string | `""` | Splunk HEC token / Datadog API key |
| `tenant` | string | `""` | Loki `X-Scope-OrgID` / VictoriaLogs `AccountID` |
| `labels` | {k: v} | `{}` | 额外静态标签/字段（Loki 进 stream labels，其余进结构化字段） |
| `headers` | {k: v} | `{}` | 额外 HTTP 头（自定义认证等） |
| `username` / `password` | string | `""` | HTTP Basic 认证 |
| `insecure_skip_verify` | bool | `false` | 跳过 TLS 校验（仅自签内网端点） |
| `timeout_s` | int | `10` | 单次发送超时 |
| `batch` | int | `200` | 每批条数 |
| `flush_ms` | int | `1000` | 一条记录最长等待多久成批 |
| `queue` | int | `4096` | 每目标队列深度（满则丢弃） |
| `events` | bool | `true` | 是否同时外发 `events` 通道（签名命中 + 采集器生命周期）。`false` = 只要全量流 |

每条记录自带 `host`（主机名）、`device`（日志目录名）、`channel`
（`serial` / `events`），加上配置的 `labels` 和原始带毫秒时间戳的行文本。

## 各后端示例

### Grafana Loki

```json
{ "type": "loki", "url": "http://loki:3100", "labels": { "env": "bench" } }
```

JSON POST 到 `/loki/api/v1/push`。stream 标签为 `job=serialtap`、`device`、
`channel` 加 `labels`。标签值请保持低基数；事件流太吵可设
`events: false`。`tenant` 对应 `X-Scope-OrgID`。

### VictoriaLogs

```json
{ "type": "victorialogs", "url": "http://127.0.0.1:9428" }
```

JSON lines POST 到 `/insert/jsonline`，字段 `_time`、`_msg`，stream 字段
`host,device,channel`。`tenant` 对应 `AccountID` 头。

### Elasticsearch / OpenSearch

```json
{ "type": "elasticsearch", "url": "http://localhost:9200", "index": "serialtap" }
```

NDJSON `_bulk` 文档，含 `@timestamp`、`message`、`device`、`channel`、
`host` 与 `labels`。

### Graylog（GELF HTTP）

```json
{ "type": "graylog", "url": "http://graylog:12201" }
```

每行一条 GELF JSON POST 到 `/gelf`（`_app`、`_device`、`_channel`，
`labels` 加 `_` 前缀）。

### Splunk HEC

```json
{ "type": "splunk-hec", "url": "https://splunk:8088", "token": "xxxx" }
```

POST 到 `/services/collector/event`，带 `Authorization: Splunk <token>`。

### OpenTelemetry（OTLP/HTTP）

```json
{ "type": "otlp-http", "url": "http://localhost:4318" }
```

OTLP/JSON POST 到 `/v1/logs`：`service.name=serialtap`、`host.name`，日志记录
带 `device`/`channel` 属性，`severityText` 为 INFO（串口流）或 WARN（事件）。
最通用：OTel Collector 可再分发到 Loki、VictoriaLogs、Elasticsearch 等。

### Syslog（RFC5424）

```json
{ "type": "syslog", "url": "udp://192.168.1.10:514" }
```

facility `user`；串口流 severity `info`（PRI 14），事件流 `warning`
（PRI 12）。结构化数据携带 `device` 与 `channel`（`[serialtap@32473 ...]`）。
适配 rsyslog、journald 远程、Graylog syslog 输入等。

### Datadog

```json
{ "type": "datadog", "token": "your-api-key" }
```

POST 到 `https://http-intake.logs.datadoghq.com/api/v2/logs`（或自定义
`url`），带 `DD-API-KEY`。

### Prometheus

指标导出（issue #92）：只导出**计数器**（行数 / 字节数，按 `device` ×
`channel` 维度），不含行内容——行内容外发请用上面其它后端。两种形态
二选一：

拉模式（常规用法，Prometheus 主动抓）：

```json
{ "type": "prometheus", "listen": "127.0.0.1:9109", "labels": { "env": "bench" } }
```

本机起 `/metrics` 端点（任意路径都响应），Prometheus 抓取配置：

```yaml
scrape_configs:
  - job_name: serialtap
    static_configs:
      - targets: ["采集机:9109"]
```

推模式（Pushgateway，`url` 优先于 `listen`）：

```json
{ "type": "prometheus", "url": "http://pushgateway:9091" }
```

按批把**累计快照** POST 到
`<url>/metrics/job/serialtap/instance/<主机名>`（Pushgateway 语义为
后值覆盖前值，推累计值而非增量）。job 固定 `serialtap`，`instance`
用主机名区分多台采集机。

暴露的指标：

| 指标 | 类型 | 标签 | 含义 |
|---|---|---|---|
| `serialtap_lines_total` | counter | `device`, `channel` + `labels` | 转发的行数 |
| `serialtap_bytes_total` | counter | `device`, `channel` + `labels` | 转发的字节数 |

`events` 通道关闭（`events: false`）时对应行不计入。与其它后端共用
worker 骨架：拉模式下 Send 只是原子累加，永不阻塞采集。

## 运维注意

- **token 在 `config.json` 里**：保持 `chmod 600`，绝不提交仓库
- 默认校验 TLS；`insecure_skip_verify` 仅用于内网自签端点
- 外发错误只在状态切换时记日志（首次失败与恢复），不是逐条记录；
  每目标计数器（`sent`/`dropped`/`errors`）保存在内存中
- `root` 下的本地文件仍是完整记录：外发是镜像而非替代。落盘与外发互相
  独立（外发失败不打断采集；磁盘故障时外发仍然继续）
