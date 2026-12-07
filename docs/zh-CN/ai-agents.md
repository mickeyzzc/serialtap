# AI agent 接入（MCP + skill）

serialtap 既给人用，也给 agent 调研。仓库提供两种接入方式，均为**只读**：

1. **MCP 服务**（`serialtap mcp`）—— 支持 Model Context Protocol 的 agent 直接调用工具。
2. **Agent skill**（`integrations/skills/serialtap.md`）—— 只有 shell 的 agent 也能学会 CLI。

两种方式都不会打开串口、不会改变现场：不刷写、不暂停、不复位、不开代理。
需要写操作时由人执行。

## 1. MCP 服务

```bash
serialtap mcp [--config F] [--root DIR] [--sock F]
```

stdio 传输的 MCP 服务：JSON-RPC 2.0、一行一条消息；stdout 只输出协议帧，
诊断信息走 stderr。

### 客户端配置

opencode（`opencode.json`；可直接让 CLI 写入：
`opencode mcp add serialtap --global -- serialtap mcp`）：

```json
{
  "mcp": {
    "servers": {
      "serialtap": { "type": "local", "command": ["serialtap", "mcp"] }
    }
  }
}
```

Claude Desktop（`claude_desktop_config.json`）：

```json
{
  "mcpServers": {
    "serialtap": { "command": "serialtap", "args": ["mcp"] }
  }
}
```

其它 MCP 客户端：把 `serialtap mcp` 当 stdio server 拉起即可。服务端声明支持
协议版本 `2024-11-05`、`2025-03-26`、`2025-06-18`（回显客户端选择，缺省用最新）。

### 工具

| 工具 | 参数 | 返回 |
|---|---|---|
| `serialtap_list_devices` | — | 本机 USB 串口设备：tty、名字、VID:PID、by-id、by-path key |
| `serialtap_daemon_status` | `peer?` | 守护进程里各设备状态（collecting/paused/flashing…）、代理会话、身份摘要；`peer` 查 mesh 远端 |
| `serialtap_mesh_status` | — | 全部 mesh 节点（在线/离线、延迟）及其设备 |
| `serialtap_list_logs` | `device?`、`kind?` | 已归档日志文件：设备、通道（`serial`/`events`）、日期、轮转后缀、大小 |
| `serialtap_tail_logs` | `device?`、`kind?`、`lines?`、`grep?` | 各设备最新日志尾部（默认 100 行，上限 2000） |
| `serialtap_search_logs` | `pattern`、`device?`、`kind?`、`max?` | 正则命中行（含文件与行号；默认 200，上限 500） |
| `serialtap_analyze_logs` | `device?`、`show_lines?` | 错误签名汇总（复位 banner、Guru Meditation、WDT…）含首末时间 |
| `serialtap_decode_backtrace` | `device?`、`log?`、`elf?`、`addr2line?` | `Backtrace:` 地址帧经 addr2line 解码为 `函数 / 文件:行号` |

`device` 是匹配设备目录名的 Go 正则（即 `serialtap list` 打印的 `NAME`），
省略 = 全部设备。`kind` 选择 tail/search 读取的日志通道：`serial`（默认，
全量串口流）或 `events`（签名命中 + 采集器生命周期）。`decode_backtrace`
的 `log` 可以是绝对路径或相对日志根目录，省略则取 `device` 的最新日志；
`elf` 省略时回退到配置的 `elf_map`。
执行失败（守护未运行、无日志、正则非法）以
`isError: true` 加可读消息返回，agent 可自行纠正。

### 典型调研流程

```
serialtap_list_devices      → 现在接了哪些板子
serialtap_daemon_status     → 是否在采集（还是被暂停/刷写中）
serialtap_tail_logs         → 刚刚发生了什么（grep 收窄）
serialtap_search_logs       → 在归档里搜 "Guru Meditation|rst:0x|WDT"
serialtap_analyze_logs      → 每台设备的崩溃签名汇总
serialtap_mesh_status       → 扩展到整个机架
```

日志位于 `root`（`~/.config/serialtap/config.json`，默认相对目录 `logs`，
通常是绝对路径）。MCP 客户端的工作目录和守护进程不同时，显式传 `--root`。

### 已知边界

- tail 从文件尾部回读，单文件最多 8 MB
- analyze 单次最多扫描最新的 50 个匹配文件
- 日志行原样返回（含毫秒时间戳）
- MCP 工具面继承守护进程的本地信任模型：控制 socket 仅同用户可访问，且本服务本身只读

## 2. Agent skill

skill 是一个 Markdown 文件，agent 在任务涉及串口、日志或崩溃时加载：

```bash
mkdir -p ~/.agents/skills/serialtap      # 或 ~/.claude/skills/serialtap
cp integrations/skills/serialtap.md ~/.agents/skills/serialtap/SKILL.md
```

它教 agent 常用命令（`list`、`status`、`logs`、`search`、`analyze`、
`mesh status`、`selftest`），以及安全规则：未经人确认，不得对可能在测的板子
执行刷写、暂停、复位。

## 3. 机器可读的 CLI 输出

预期被 agent 脚本化的命令都有 JSON 形态：

```bash
serialtap list --json            # {"devices":[{tty,key,by_path,by_id,vid,pid,name}]}
serialtap status --json          # {"access","peer","devices":[...]}
serialtap mesh status --json     # {"peers":[...]}
serialtap logs --json            # {"root","lines":[{device,file,text}]}
serialtap logs --files --json    # {"root","files":[{device,kind,day,suffix,size,path}]}
serialtap logs --root DIR --grep ERROR --lines 50
```

退出码：`0` 成功、`1` 运行错误（消息在 stderr）、`2` 用法错误。
