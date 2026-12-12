# 控制协议

[English](../en/control-protocol.md) | [简体中文](control-protocol.md)

守护进程（`serialtap run`）提供一个本地 unix 流式 socket，CLI 子命令
`status` / `pause` / `resume` / `release` / `flash` / `proxy` / `reopen` /
`reset` 都走它（Web 面板的操作按钮也经同一条处理路径）。你也可以直接说
这门协议 —— 做仪表盘、CI 任务或刷写脚本 —— 任何能往 socket 写一行的
语言都行。

## 传输

- **路径解析**（取第一个非空）：`run --sock` 参数 → 配置 `control_socket`
  → 平台默认。Linux/macOS：`$XDG_RUNTIME_DIR/serialtap.sock` →
  `/tmp/serialtap-<uid>.sock`；Windows：`%LOCALAPPDATA%\serialtap\serialtap.sock`
  （AF_UNIX，Win10 1803+）。客户端同样接受 `--sock`，默认走同一套解析。
- **权限**：socket 文件以 mode `0600` 创建 —— 仅同用户可连。
- **帧**：双向每行一个 JSON 对象（UTF-8、`\n` 结尾）。
- **会话**：一条连接可发多个请求，按序应答。`flash` 在最终响应前会流式
  回传多行。
- **单实例**：socket 被活守护持有时，第二个 `run` 拒绝启动。无监听者的
  残留 socket 文件（崩溃遗留）会在启动时清掉重建。
- 请求行 JSON 非法时返回 `{"ok":false,"error":"bad request: …"}`，连接
  不断。

## 请求

```json
{
  "cmd": "status | pause | resume | release | flash | proxy | reopen | reset | mesh",
  "peer": "bench-a",         // 可选：经 mesh 加密信道转发到该节点执行
  "action": "stop",
  "access": "ro",           // 可选：mesh-approve / authority grant 的接入级别
  "target": "bench-b",      // 可选：authority grant/revoke 的被授权方          // 仅 proxy：停止透传（缺省 = 开启）
  "pattern": "正则，匹配 tty / 设备名 / by-path key / by-id",
  "for_ms": 300000,
  "until_idle": true,
  "spec": { "刷写参数，仅 cmd=flash" }
}
```

| 字段 | 使用者 | 含义 |
|---|---|---|
| `cmd` | 全部 | 命令名。未知命令得到 `ok:false` 与 `unknown cmd`。 |
| `peer` | 全部 | mesh 节点名 / 节点 id / 唯一前缀 / `host:port`。非空 = **本地守护**经它的 mesh 加密信道转发执行（本地须 `mesh_enabled` 且同 `mesh_key`）；响应（含 `flash` 的流式多行）原样回传。带 `peer` 的 `proxy` 返回**本地**隧道端点（而非对端回环端点）。远程 `flash` 会先把本机可读的镜像上传过去；远程 `board dump` 带 `OutPath` 时产物自动取回写本机该路径。 |
| `pattern` | pause/resume/release/flash/proxy/reopen/reset | 设备正则。pause/resume 省略 = 全部设备。其余命令必填且须命中至少一个在线采集器。 |
| `action` | proxy | `stop` = 停止匹配设备的透传；缺省 = 开启透传。 |
| `target` | mesh-authority | authority `grant`/`revoke` 的被授权方节点（`pattern` = 授权方）。**不能复用 `peer`**：`peer` 会触发 mesh 转发。 |
| `access` | mesh-approve / mesh-authority grant | 该 peer 的接入级别 `ro` / `rw`（省略 = 默认 rw；节点级 `mesh_access` 仍是上限）。 |
| `policy` | mesh-authority apply | 已签名的策略文档 `{policy, sig}`，用于离线导入。 |
| `all` | flash/reopen/reset | 模式匹配多台时仍逐台执行（默认拒绝并列出设备名，防误伤在测设备）。 |
| `for_ms` | release | 这些毫秒后回采（替代空闲检测）。 |
| `until_idle` | release | 端口连续空闲（无其他进程持有）3 秒后回采。`for_ms` 缺省时使用。 |
| `spec` | flash | 见下。 |

### flash 的 `spec`

```json
{
  "esptool": "/path/to/esptool",
  "chip": "esp32s3",
  "baud": 921600,
  "bins":   [ { "path": "build/app.bin", "offset": "0x10000" } ],
  "args_file": "build/flasher_args.json"
}
```

`args_file` 优先于 `bins`。偏移是十六进制字符串。`esptool` 空 = 自动发现
（PATH 上 `esptool` → `esptool.py`）；`chip` 空 = 自动识别（esptool，或
`flasher_args.json` 的 `extra_esptool_args["--chip"]`）。

## 响应

```json
{
  "ok": true,
  "error": "仅失败时出现",
  "event": "flash-log | flash-done，仅 flash",
  "line": "esptool 输出行，仅 flash-log 事件",
  "devices": [ { "name", "tty", "key", "state" } ]
}
```

| 字段 | 含义 |
|---|---|
| `ok` | 本条响应的成功与否。 |
| `error` | 人类可读的失败原因（守护进程消息为中文）。 |
| `event` | `flash-log`：每行流式回传的 esptool 输出一条（内容在 `line`）；命令以恰好一条 `flash-done` 收尾。 |
| `devices` | 仅 `status`：每设备 `{name, tty, key, state}`，state 为 `collecting` / `paused` / `suspended` / `flashing`。 |
| `peers` | 仅 `mesh`：每 peer `{id, name, addr, state(online/offline), static, latency_ms, devices[], err}` —— `serialtap mesh status` 与面板 mesh 区背后的聚合视图。 |
| `line` | `release` 成功时把让出的采集器数量以字符串放在这里。 |
| `pairs` | 仅 `mesh-admin`：配对表，每项 `{id, name, addr, state(approved/pending/revoked), access, at}`。 |
| `authority` | 仅 `mesh-admin` / `mesh-authority`：`{configured, fingerprint, is_authority, epoch, applied_at, last_actions}`。 |
| `self` | 仅 `mesh-admin`：本节点 `{id, name, state, access}`。 |
| `pair_code` / `code_exp` | 仅 `mesh-code`：一次性配对码与过期时间（UnixMilli）。 |
| `policy` | 仅 `mesh-authority export`：当前签名策略。 |

## 命令详解

### `mesh-pair` / `mesh-approve` / `mesh-revoke`（仅本机节点）

`mesh-pair` 返回 `peers`，`state` = `pending`（敲门待授权）/ `approved` /
`revoked`，每项带 `{id, name, addr, at}`。`mesh-approve`/`mesh-revoke` 的
选择器放 `pattern`（节点 id 前缀或名字），解析出的 id 回在 `line`。
面板配对按钮发的就是这几条。

### `mesh-admin` / `mesh-authority` / `mesh-code` / `mesh-claim`（仅本机节点）

`mesh-admin` 一次返回配对表（`pairs`）、authority 状态（`authority`）与本机身份（`self`），面板 mesh 视图每轮拉它。`mesh-authority` 用 `action` 分派：`status`（默认）、`grant`/`revoke`（`pattern` = 授权方、`target` = 被授权方、`access` 可选）、`push`（重播当前策略）、`export`、`apply`（`policy`）。只有持有 authority 私钥的节点能签发。

`mesh-code` 生成 8 位一次性配对码（5 分钟、单次、最多 5 次尝试），`mesh-claim` 在另一节点用 `pattern` 输入它：双方同时批准。码不替代 `mesh_key`。

### `mesh`（仅本机节点）

聚合全部已知 peer：并行拨号、每个 5 秒预算、收集其 `status`；不可达的
peer 以 `state:"offline"` + `err` 返回，不拖垮整体查询。此命令忽略
`peer` 字段（它描述的是**本节点**的视野）。要求 `mesh_enabled`，否则
`ok:false` 并附提示。

### `status`

返回 `devices`。无设备时该字段整体省略。

### `pause` / `resume`

与 CLI 编辑同一份 `PAUSED` 文件语义：`pause` 不带模式 = 全部暂停（`.*`）；
`resume` 不带模式 = 清空文件 —— 同时撤销未到期的 `release`。带模式时，
pause 追加该条；resume 移除与其相等的条目。对运行中的守护立即生效。

### `release`

挂起匹配的采集器并**等端口真正关闭**后才应答，`ok` 且数量在 `line`。此后
外部工具即可打开该口。回采发生在 `for_ms` 到期，或（`until_idle` 时）该
tty 连续 3 秒无其他进程持有之后。模式命中不到任何采集器则失败。

### `flash`

对每台命中设备依次：挂起采集器 → 跑 esptool → 恢复。流式回传 `flash-log`
响应（esptool 每输出一行一条，`\r` 分行让进度条透过来），最后一条
`flash-done` 的 `ok` 反映整体结果。esptool 失败时采集器同样恢复。**匹配
多台时默认拒绝**并列出设备名（`all:true` 才逐台执行）；要精确刷一台发
锚定模式（`^board$`）。CLI 客户端另有失败自动重试（默认 3 次 × 5s），协议
层每次请求即一次完整编排。

### `proxy`

开启时对每台命中设备挂起独占、建立 TCP 端点（`endpoint` 返回地址，
`device`/`device_key` 标识端点所属设备 —— 多板同名时以它为准），透传期间
采集照常。`action:"stop"` 停止，`line` 返回停止数量。

### `reopen`

对每台命中设备：立即关闭端口 → 采集循环读错误退出 → **跳过退避**立即重开。
`line` 返回触发台数。会打断进行中的透传会话。

### `reset`（仅 Windows）

对每台命中设备：让口 → pnputil 重启串口接口节点 → 枚举确认重枚举 → 回采。
需要管理员权限（非提权守护自动弹 UAC）。

## 示例

用 `socat` 查状态（任何支持 unix socket 的 netcat 也行）：

```bash
echo '{"cmd":"status"}' | socat - UNIX-CONNECT:"$XDG_RUNTIME_DIR/serialtap.sock"
# {"ok":true,"devices":[{"name":"board-a","tty":"/dev/ttyACM0","key":"usb-Espressif_...-if00","state":"collecting"}]}
```

让口 10 分钟：

```bash
echo '{"cmd":"release","pattern":"^board-a$","for_ms":600000}' | socat - UNIX-CONNECT:"$XDG_RUNTIME_DIR/serialtap.sock"
# {"ok":true,"line":"1"}
```

刷写并跟进流（最后一行带 `"event":"flash-done"`）：

```bash
echo '{"cmd":"flash","pattern":"^board-a$","spec":{"bins":[{"path":"build/app.bin","offset":"0x10000"}],"chip":"esp32s3"}}' \
  | socat - UNIX-CONNECT:"$XDG_RUNTIME_DIR/serialtap.sock"
# {"ok":true,"event":"flash-log","line":"esptool.py v4.8"}
# {"ok":true,"event":"flash-log","line":"Chip is ESP32-S3"}
# ...
# {"ok":true,"event":"flash-done"}
```

Windows 没有 socat，用 Python（或直接用 `serialtap status` 等子命令）：

```powershell
python -c "import socket,json; s=socket.socket(socket.AF_UNIX); s.connect(r'$env:LOCALAPPDATA\serialtap\serialtap.sock'); s.sendall(b'{\"cmd\":\"status\"}\n'); print(s.recv(65536).decode())"
```

## 远程使用

两条路，按优先级：

1. **mesh**（`--peer`）：多台机器各接板子、任意一台全管 —— 见 README
   「多 PC mesh 互联」节。加密、预共享密钥认证、自带发现。
2. **SSH socket 转发**（下文）：单台远端机器、不想配 mesh —— 反正你多半
   本来就要 SSH 过去。

### SSH 隧道

板子接在工位机/树莓派上常驻采集、从笔记本远程刷写的场景：ctl 是 unix
socket，用 SSH 把远端 socket 转发到本地即可，零额外代码：

```bash
# 笔记本上（Linux/macOS）：把远端 socket 映到本地路径
ssh -nN -L /tmp/serialtap-remote.sock:/run/user/1000/serialtap.sock user@bench &

serialtap status --sock /tmp/serialtap-remote.sock
serialtap flash '^board-a$' --args-file build/flasher_args.json --sock /tmp/serialtap-remote.sock
```

注意事项：

- **镜像与 args 文件路径在守护进程一侧（远端机器）解析** —— 先把产物放到
  远端（或用远端可访问的构建目录），再发 flash 请求
- 远端 socket 路径用 `serialtap status` 在远端确认
  （`$XDG_RUNTIME_DIR/serialtap.sock` 或 `/tmp/serialtap-<uid>.sock`）
- Windows 客户端的 OpenSSH 对 unix socket 本地转发支持不完整；可用 WSL
  里的 ssh，或远端暴露 TCP 端口经 `socat TCP-LISTEN:7332,fork
  UNIX-CONNECT:...` 中转（仅限可信网络，无认证）
