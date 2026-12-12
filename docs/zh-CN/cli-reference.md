# CLI 参考

[English](../en/cli-reference.md) | [简体中文](cli-reference.md)

所有命令都在唯一的 `serialtap` 二进制里。不带参数运行 `serialtap` 会打印
内置 usage 帮助（其中也含版本号）。

## 约定

**退出码**

| 码 | 含义 |
|---|---|
| `0` | 成功 |
| `1` | 运行时错误（错误信息打到 stderr，前缀 `错误:`） |
| `2` | 用法错误：缺少/未知子命令 |

**flag 可写在任意位置。** Go 的 `flag` 包遇到第一个位置参数就停止解析，
serialtap 循环剥离位置参数绕开了这一点，所以 `attach /dev/ttyACM0 --name x`
和 `attach --name x /dev/ttyACM0` 都可用。

**配置解析**（对接受 `--config`/`--root`/`--baud` 的命令）：

1. 给了 `--config FILE` 就用它；否则用 `~/.config/serialtap/config.json`，
   且仅当文件存在时才加载
2. 文件不存在则全部走内置默认值
3. `--root` / `--baud` 命令行参数覆盖配置文件中的对应值

各字段详见[配置参考](configuration.md)。

**`--peer <节点>` 把任意控制命令路由到另一台 PC。** 所有走 ctl 的命令
（`status`、`pause`/`resume`、`release`、`proxy`、`flash`、`reopen`、
`reset`、`info`/`partitions`/`nvs`/`dump`、`at`）都接受 `--peer`：由**本地
守护**经其 mesh 加密信道转发（两端都要 `mesh_enabled` + 同 `mesh_key`）。
`<节点>` 可以是 peer 名、节点 id、唯一前缀或 `host:port`。要点：

- 远程 `flash` 在**本机**读镜像并上传（`--args-file` 本地展开、逐 bin
  上传、chip 提示随迁）
- 远程 `dump` 的产物**落本机**你给的 `--out` 路径
- 远程 `at`/`proxy` 返回**本地**隧道端点——当本地串口口拨即可，字节走
  加密信道
- 带 `--peer` 的 `pause`/`resume` 没有文件直改回退：守护必须可达

**设备匹配模式（`RE`）是正则。** 凡是接受设备模式的命令，模式都是 Go 正则，
与设备的任一身份做匹配：tty 路径（`/dev/ttyUSB0`）、设备名（`ch340`、
`board-a`…）、by-path key（物理 USB 口）、by-id 字符串。**未锚定的正则按
子串匹配** —— `usb` 会命中所有 ttyUSB 设备。要精确匹配一台请加锚定
（`^board-a$`）。对 `flash` 尤其重要：它会逐台刷写所有命中的设备。

---

## `run` —— 守护模式

```
serialtap run [--config F] [--root DIR] [--baud N] [--exclude RE]... [--poll-ms N]
              [--sock PATH] [--web ADDR] [--no-tray]
```

每 `poll_interval_ms` 轮询一次 USB 串口，每设备起一个采集协程，拔走即停。
同时负责：

- 提供**控制 socket**，服务 `status`/`pause`/`resume`/`release`/`flash`/
  `proxy`/`reopen`/`reset`（见[控制协议](control-protocol.md)）
- 启动 **Web 观测面板**（默认 `127.0.0.1:8801`，见 `--web`）
- 启动时与每小时清扫过期日志（`retention_days`）
- `PAUSED` 文件 mtime 变化时热重载

flags：

| Flag | 含义 |
|---|---|
| `--config F` | 配置文件（解析顺序见上） |
| `--root DIR` | 日志根目录（覆盖配置） |
| `--baud N` | 波特率（覆盖配置） |
| `--exclude RE` | 忽略匹配 RE 的设备；可重复；**追加到**配置的 `exclude` 列表之后 |
| `--poll-ms N` | 设备轮询间隔毫秒（覆盖配置） |
| `--sock PATH` | 控制 socket 路径。默认：配置 `control_socket`，否则 `$XDG_RUNTIME_DIR/serialtap.sock`，再否则 `/tmp/serialtap-<uid>.sock` |
| `--web ADDR` | Web 观测面板监听地址（覆盖配置 `web_addr`；`off` 关闭） |
| `--no-tray` | 不进驻托盘/菜单栏（macOS 默认进驻；Linux/Windows 恒无嵌入托盘） |

若 socket 路径已被**活着的** serialtap 实例持有，启动会被拒绝（第二个守护
进程抢不走控制通道）。崩溃残留的死 socket 文件会被自动清理接管。

`SIGINT`/`SIGTERM` 停止全部采集器（关闭串口）后干净退出。

## `attach TTY` —— 单口采集

```
serialtap attach TTY [--name N] [--config F] [--root DIR] [--baud N]
```

前台采集指定一个口 —— 手动围观或测试用（指到 socat PTY 上可以无硬件测试）。
在 `<root>/<name>/` 下写同样的双通道日志。设备名默认取 tty 基名
（`ttyACM0`），`--name` 可指定。与守护进程一样遵守 `PAUSED` 文件。
`Ctrl-C` 停止。

## `list` —— 列出设备

```
serialtap list [--config F] [--root DIR] [--json]
```

枚举当前 USB 串口设备并打印：

```
TTY             NAME            VID:PID   BY-ID                                       BY-PATH(key)
/dev/ttyUSB0    ch340           1a86:7523 usb-1a86_USB_Serial-if00-port0             pci-0000:00:14.0-usb-0:2:1.0-port0
```

BY-PATH 列即设备稳定 key；写匹配模式时可用它（或设备名）。非 USB 串口
（如主板 `ttyS*`）不会列出 —— serialtap 只管理有 `/dev/serial/by-path`
条目的口。`--json` 输出
`{"devices":[{"tty","key","by_path","by_id","vid","pid","name"}]}`，供脚本与
AI agent 消费。

## `mesh status` / `mesh keygen` / `mesh forward` —— 多 PC mesh

```
serialtap mesh status [--json] [--sock S]      # 聚合：全部 peer + 各自板子
serialtap mesh keygen                          # 打印一个新口令，配进 mesh_key
serialtap mesh forward <peer> <RE> [--sock S]  # 本地 TCP 端点 → peer 的板子
serialtap mesh pair [--sock S]                 # 配对总览：待授权/已授权/已拒绝
serialtap mesh approve <id|名字> [--access ro|rw] [--sock S]     # 批准待授权配对
serialtap mesh revoke  <id|名字> [--sock S]     # 撤销已批 peer（立即断其连接）
serialtap mesh admin [--json] [--sock S]        # 配对/权限矩阵 + authority 状态
serialtap mesh code [--sock S]                  # 生成一次性配对码（5 分钟/单次）
serialtap mesh claim <配对码> [--sock S]        # 输入另一台的码：双向批准
serialtap mesh authority init [--key-file F]    # 生成 authority 密钥并打印配置片段
serialtap mesh authority status [--sock S]      # pin 指纹 / 是否 authority / epoch
serialtap mesh authority grant  <approver> <peer> [--access ro|rw] [--sock S]
serialtap mesh authority revoke <approver> <peer> [--sock S]
serialtap mesh authority push [--sock S]        # 重新广播当前策略
serialtap mesh authority export [--sock S]      # 打印当前签名策略（JSON）
serialtap mesh authority apply --file F [--sock S]
```

`status` 每 peer 一行（名字、id、地址、online/offline、延迟），板子缩进
列在下面；离线 peer 附错误原因。`--json` 输出 `{"peers":[...]}` 供脚本
消费。`keygen` 打印 32 字符口令——粘到每台机器的 config；它永不进日志与
beacon。`forward` 是 `at --peer` 的通用形态：开一个本地监听桥进 peer 的
代理端点——任意串口工具指过去即可。

节点对发现的 peer 自动拨链；同密钥 peer 来话即敲门，批准前操作被拒。
`pair` 列出敲门（附可复制的 `approve` 命令），`approve` 放行（一个敲门
周期 ≤30s 内生效），`revoke` 立即掐断已批 peer。`<id|名字>` 支持节点 id
前缀或名字。面板 mesh 区对敲门显示 ✓/✗ 按钮。

`admin` 打印最高权限节点状态与完整配对表（含每个 peer 的接入级别）。`code`/`claim` 是双向一次配对：一台生成 8 位码（5 分钟、单次、最多试 5 次），另一台输入即同时批准双方；码只证明操作者掌握两台机器，信道仍由 `mesh_key` 加密。

`authority` 是最高权限节点的策略面：私钥只在 authority 节点，其余节点用 `mesh_authority_pubkey` 单值 pin。`grant/revoke <approver> <peer>` 修改**任意节点之间**的授权（approver 的授权表对 peer 生效），策略带单调 `epoch` 并广播给所有在线 peer；`push` 重播、`export/apply` 可把策略带到离线节点。推送失败只列在输出里，节点重连时会补收。authority 不能绕过 `mesh_access`。

## `status` —— 守护状态

```
serialtap status [--sock PATH] [--peer NODE] [--json]
```

经控制 socket 向运行中的守护进程查询每设备实时状态：

```
NAME             TTY            STATE      KEY
board-a          /dev/ttyACM0   collecting usb-Espressif_USB_JTAG_...-if00
```

状态：`collecting` | `suspended`（release/PAUSED 让口中）| `flashing`
（代理刷写中）| `paused`（被 PAUSED 条目命中）。守护进程未运行时报连接错误。
`--json` 输出 `{"access","peer","devices":[...]}`（`access` 为本机 mesh 接入模式）。

## `pause [RE]` / `resume [RE]` —— 暂停清单

```
serialtap pause [RE] [--sock PATH] [--root DIR]
serialtap resume [RE] [--sock PATH] [--root DIR]
```

暂停会让匹配的采集器关掉串口并等待，直到模式移除（这是外部工具刷机前的
安全门）。清单即文件 `<root>/PAUSED`，每行一个正则（允许 `#` 注释），
守护进程按 mtime 变化热重载。

- `pause` 省略模式 → 暂停**全部**设备（写入 `.*`）
- `resume` 省略模式 → 清空整个清单（删除文件）
- `resume RE` 从清单中移除与 `RE` 相等的条目

守护进程在运行时，命令走控制 socket（立即生效，文件语义相同）；不在时
直接编辑 `PAUSED` 文件（守护进程之后启动会照常读取）。

## `proxy RE` —— 透明 USB 代理 / 网络串口桥

```
serialtap proxy RE [--stop] [--listen ADDR] [--token T] [--sock PATH]
```

为匹配设备各开一个 **TCP 端点透传串口**：业务程序把端点当串口用（telnet /
自有 TCP 客户端 / socat 转 PTY），对设备而言与直连无异，**期间采集照常**
（透传数据同时落全量日志）。`--stop` 停止匹配设备的透传。高频遥测可用配置
`proxy_tap_exclude`（行正则）剔除出全量日志。

网络串口桥（#93）：默认端点只听 `127.0.0.1:0`（本机业务程序）。加
`--listen`（如 `:7788`）即对局域网开放，远程主机可拨此端点读写串口；
`--token` 启用接入令牌——客户端连上后须**先发送一行令牌**（以换行结束，
5 秒内），验证通过后的余量字节原样入桥（业务首包不丢）。令牌以恒定时间
比较校验，且绝不写入日志。安全提示：该 TCP 流**不加密**，跨不可信网络请
改走 mesh 隧道（`--peer`，PSK 加密）；`--peer` 与 `--listen/--token` 互斥。

## `release RE` —— 临时让口

```
serialtap release RE [--for 5m] [--sock PATH]
```

请求守护进程挂起匹配的采集器，并**等到端口真正关闭**才返回 —— 此后外部
工具（idf.py monitor、minicom、自己的脚本…）可独占打开该口。需要守护进程。

- 默认：守护进程监视 `/proc/*/fd`，端口连续**空闲 3 秒**（外部工具已关掉）
  后自动回采
- `--for 5m`：改为限时回采（`90s`、`12h`… 任意 Go duration）
- `resume` 会立即撤销未到期的 release

release 不需要杀守护进程；采集器只是让口等待。

## `flash RE ...` —— 代理刷固件

```
serialtap flash RE <镜像>[@<偏移>]... [--args-file F] [--esptool CMD] [--baud N] [--chip C] [--sock PATH] [--config F]
```

一条命令走完全程 —— 守护进程对每台命中设备**逐台**执行：挂起采集器并等
端口关闭 → 运行 esptool（输出逐行流式回传）→ 恢复采集。任一时刻只有
esptool 一方持有端口，绝不与采集器抢口。失败自动重试（Windows 上 USB-CDC
设备复位后首次 open/SetCommState 常瞬时失败，esptool 自身不重试）。

**多台门禁**：RE 为正则，匹配多台时**默认拒绝**并列出设备名（防误刷在测
设备——多板同芯片时未锚定正则会把别的板拖进刷写序列）；确要逐台刷给
`--all`；精确刷一台用锚定（如 `^board$`）。`reopen`/`reset` 同门禁。

镜像指定（二选一）：

- 位置参数：`firmware.bin@0x10000 bootloader.bin@0x0` —— 省略 `@偏移` 时
  默认 `0x0`；偏移为十六进制
- `--args-file build/flasher_args.json`：ESP-IDF 生成的参数文件；刷写其中
  全部 `flash_files` 镜像（路径相对该文件目录解析，按偏移排序）。优先于
  位置参数镜像

**镜像与 args 文件路径由守护进程一侧解析** —— 远程刷写（SSH 隧道）时务必
用守护进程机器上的绝对路径。

flags：

| Flag | 含义 |
|---|---|
| `--esptool CMD` | esptool 可执行文件。解析顺序：flag → 配置 `esptool_cmd` → PATH 上的 `esptool` → `esptool.py` |
| `--baud N` | 刷写波特率。解析顺序：flag → 配置 `flash_baud` → esptool 默认 |
| `--chip C` | 芯片类型（如 `esp32s3`）；省略 → 取 `flasher_args.json` 中的值，再省略则 esptool 自动识别 |
| `--args-file F` | ESP-IDF `build/flasher_args.json`（与其余 bin 参数二选一，优先） |
| `--dry-run` | 只预演：显示每台匹配设备将执行的 esptool 命令，不动端口 |
| `--all` | 匹配多台时仍逐台执行（默认拒绝） |
| `--retries N` | 失败重试总次数（含首次），默认 3；1 = 不重试 |
| `--retry-wait D` | 重试间隔，默认 5s |
| `--sock PATH` | 控制 socket 路径 |

输出持续流式打印直到 `✓ 刷写完成`（或失败信息）；失败时采集器同样会恢复。
无终端场景可用 Web 面板的刷机窗（上传镜像 + SSE 进度），见 README。

远程刷写（板子接在工位机/树莓派上、从笔记本发起）见
[控制协议 · 远程使用（SSH 隧道）](control-protocol.md#远程使用ssh-隧道)。

## `reopen RE` —— 串口层软断开重连

```
serialtap reopen RE [--all] [--sock PATH]
```

立即关闭匹配设备的端口并**跳过退避**重开（自动重开路径是 5s 起步指数退避）。
端口疑似卡死（读空转、驱动状态怪异）时的快速自愈。不改变所有权与暂停语义
（与 `release` 不同）；会打断进行中的透传会话（客户端重连即可）。close/open
各带一拍复位脉冲（见 README 复位语义）。多台命中默认拒绝并列出设备名，
`--all` 显式确认后逐台执行。

## `reset RE` —— USB 层软拔插（仅 Windows）

```
serialtap reset RE [--all] [--sock PATH]
```

让口 → `pnputil /restart-device` 禁用+启用设备的**串口接口节点**（等效软件
拔插，JTAG 兄弟接口不受影响）→ 用自身枚举器确认重枚举 → 回采。适用于设备
在总线但驱动/端口僵死（打不开、僵尸句柄）。需要管理员：非提权守护进程自动
弹 UAC 提权重试（可取消）。设备整个消失在总线上时无解，只能物理重插。
多台门禁同 `reopen`。

## `tray` —— Windows 托盘常驻

```
serialtap tray [--config F] [--root DIR] [--sock PATH] [--poll-ms N]
```

独立常驻进程（与守护进程仅经 ctl socket 通信）：接入状态查看、按设备
暂停/恢复、打开日志、打开 Web 面板、启动守护进程。macOS 无此子命令
（`run` 自带菜单栏）。

## `analyze LOG...` —— 离线签名汇总

```
serialtap analyze LOG... [--lines]
```

用**内置**签名集（离线分析不应用配置 `signatures_extra`）扫描一个或多个
日志文件，按签名输出汇总：命中数、首末时间戳、一条样本行，按命中数降序。
`--lines` 额外打印每条命中行。首末时间跨文件取真正的 min/max，与参数顺序
无关。

## `decode-backtrace LOG` —— addr2line 解码

```
serialtap decode-backtrace LOG [--elf F] [--addr2line BIN] [--config F]
```

提取每行 `Backtrace:` 的地址帧（`pc:sp` 对加上 `|<-PC` 标记），经
`addr2line -pfiaC` 翻译为 `函数 / 文件:行号`。

- ELF 解析：`--elf` → 配置 `elf_map[<设备名>]`，设备名取日志的父目录
  （`logs/esp32s3-jtag/serial-….log` → `esp32s3-jtag`）。都没有则报错
- addr2line 解析：`--addr2line` → `$ESP_ADDR2LINE` → PATH 上的
  `xtensa-esp32{,s3}-elf-addr2line` / `riscv32-esp-elf-addr2line` →
  `~/.espressif/tools/` 下 glob（取最新匹配）

## `fleet ...` —— 全网共享的热配置

```
serialtap fleet status [--json] [--sock S]
serialtap fleet set --file F [--sock S]
serialtap fleet push [--file F] [--peer NODE] [--sock S]
serialtap fleet clear [--push] [--sock S]
```

一台配置，全网生效。fleet 文档只包含**运行期可改、无需重开串口**的配置：

| 键 | 作用 |
|---|---|
| `sinks` | 日志外发目标（重建 worker，旧队列先冲刷） |
| `signatures_extra` | 事件签名引擎（原地重建） |
| `proxy_tap_exclude` | 透传期间不落全量日志的行正则（在跑采集器同步更新） |
| `exclude` | 热插拔枚举使用的设备排除正则 |
| `names` | by-id → 设备目录命名规则 |

其余（`baud`、`dtr_hold`、`silent_reopen_s`、轮转/保留期、mesh 身份、
`web_addr` 等）需要重启守护，故意不纳入 fleet。

- `status` 打印当前生效文档、版本（`sha256` 前缀）与来源（覆盖文档或
  `config.json`）；`--json` 输出 `{"config","rev","by","at"}`
- `set` 应用并持久化到 `<root>/.fleet-config.json`（0600），启动时加载并
  **覆盖** `config.json` 的同名键
- `push` 把当前文档（或 `--file`，先在本机应用）推给所有在线 mesh 节点，
  `--peer` 可指定单个（名字/ID 前缀）。`mesh_access: ro` 的节点拒绝写入；
  旧版 serialtap 会明确报「不支持」，不会假装成功
- `clear` 删除覆盖文档、恢复 `config.json` 基线；`--push` 同时清除所有在线节点

文档是权威值：缺省键即空（`sinks` 为空 = 关闭外发），不做逐键合并。

## `logs [RE]` —— 读取归档日志

```
serialtap logs [RE] [--lines N] [--grep RE] [--kind serial|events] [--files] [--json]
               [--config F] [--root DIR]
```

只读访问 `<root>/<设备>/…` 下的归档：

- 默认：每个匹配设备**最新** `serial-*.log` 的尾部（`--lines` 行数，默认
  100；`--grep` 只保留匹配行）
- `--files`：改列日志文件（设备 / 通道 / 日期 / 轮转后缀 / 大小 / 路径），
  设备内新→旧
- `RE` 匹配设备目录名（与 `serialtap list` 的 NAME 一致）
- `--kind serial|events` 选择通道（默认：尾部读 `serial`，`--files` 列全部）
- `--json` 输出 `{"root","lines":[{device,file,text}]}` 或
  `{"root","files":[...]}`，供 agent/脚本消费

尾部读取从文件末尾按块回读（单文件最多 8 MB），几十 MB 的日志也很轻。

## `mcp` —— AI agent 的 MCP 服务

```
serialtap mcp [--config F] [--root DIR] [--sock F]
```

以 stdio 运行 [Model Context Protocol](https://modelcontextprotocol.io) 服务
（JSON-RPC 2.0，一行一条消息），把 serialtap 的**只读**调研面暴露为工具：

| 工具 | 返回 |
|---|---|
| `serialtap_list_devices` | 本机 USB 串口设备与稳定身份 |
| `serialtap_daemon_status` | 守护进程各设备状态（可选 `peer`） |
| `serialtap_mesh_status` | mesh 节点及其设备 |
| `serialtap_list_logs` | 各设备归档日志文件清单 |
| `serialtap_tail_logs` | 最新日志尾部（行数/正则过滤） |
| `serialtap_search_logs` | 全归档正则检索 |
| `serialtap_analyze_logs` | 错误签名汇总 |
| `serialtap_decode_backtrace` | `Backtrace:` 地址帧 → addr2line `文件:行号` |

不暴露任何写操作（flash/pause/reset…）。stdout 只走协议帧，诊断信息走
stderr。客户端配置示例：

```json
{"mcp": {"servers": {"serialtap": {"type": "local", "command": ["serialtap", "mcp"]}}}}
```

完整接入指南（MCP + skill）见 [ai-agents.md](ai-agents.md)。

## `version`

打印 `serialtap <版本号>`（当前 0.1.0）。
